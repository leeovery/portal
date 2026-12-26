package hearing

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/programstatus"
)

const (
	// firstRetry and lastRetry bound the wait before a try that follows a failed
	// one, which doubles from the one to the other.
	firstRetry = 10 * time.Millisecond
	lastRetry  = 5 * time.Second
	// steady is how long a connection lasts to count as one that worked, so the
	// next try after it is made at once.
	steady = time.Second
)

// ear is one listener at one socket file.
type ear struct {
	file backend.SocketFile
	stop context.CancelFunc
	// ended is set once it has found no session at the file. It stays, so that
	// none listens there again: telling a socket whose daemon died from one whose
	// session is only busy takes a read of every process's arguments.
	ended atomic.Bool
}

// listens reports whether there is a session e listens to, or yet may.
func (e *ear) listens() bool { return e != nil && !e.ended.Load() }

// hear listens to the session until ctx ends or there is no such session,
// connecting again whenever the session drops it: at once the first time, since
// each open of the session drops every client and what is reported meanwhile is
// lost, and then waiting longer each time that fails.
func (k *keeper) hear(ctx context.Context, name string) {
	var wait retry
	for ctx.Err() == nil {
		lasted, err := k.hearOnce(ctx, name)
		if ctx.Err() == nil {
			k.cfg.Logger.Debug("the session isn't heard", "session", name, "error", err)
		}
		if errors.Is(err, backend.ErrNoSuchSession) {
			return
		}
		if lasted >= steady {
			wait = retry{}
		}
		wait.pause(ctx)
	}
}

// hearOnce hears the session until its connection ends, and returns how long
// that lasted and why it ended.
func (k *keeper) hearOnce(ctx context.Context, name string) (lasted time.Duration, err error) {
	l, err := k.cfg.Backend.Listen(ctx, name)
	if err != nil {
		return 0, err
	}
	defer func() { _ = l.Close() }()
	c, err := k.connected(ctx, name)
	if err != nil {
		return 0, err
	}
	ctx, stop := context.WithCancel(ctx)
	asked := make(chan struct{})
	go func() {
		defer close(asked)
		k.identify(ctx, c)
	}()
	defer func() {
		stop()
		<-asked
	}()
	err = l.Hear(func(r programstatus.Report) { k.reported(c, r) })
	return time.Since(c.opened), err
}

// identify asks the session which creation of its name it is, until it answers
// or ctx ends. The connection is to that one, whatever comes after it.
func (k *keeper) identify(ctx context.Context, c *connection) {
	var wait retry
	for ctx.Err() == nil {
		if s, err := k.cfg.Backend.Session(ctx, c.name); err == nil {
			k.identified(c, s)
			return
		}
		wait.pause(ctx)
	}
}

// retry is the waits between tries of one thing: none, then firstRetry, doubling
// to lastRetry.
type retry struct{ next time.Duration }

// pause waits the next of them, or until ctx ends.
func (r *retry) pause(ctx context.Context) {
	wait := r.next
	r.next = min(max(2*wait, firstRetry), lastRetry)
	if wait > 0 {
		_ = backend.Pause(ctx, wait)
	}
}
