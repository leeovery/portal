package zmx

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"syscall"

	"github.com/leeovery/portal/internal/backend"
)

// maxProbes caps the probes in flight, each holding a socket open, so a
// directory of many sessions cannot exhaust Portal's file descriptors.
const maxProbes = 64

// List probes every session at once, under one probe ceiling for the whole
// listing, so sessions that do not answer cost one ceiling between them, not
// one each, however many wait for a slot. A session not answered by then is
// listed with only its name. The listing fails with the caller's cause only
// when the caller's context ends before every probe is done, and every refusal
// judged. A stale socket is left out, and left in place: zmx replaces it, and
// Portal never deletes a socket. One scan of the process table judges every
// refusal it takes the table to judge, begun once the last socket is dialled,
// and not waiting for those that connected to answer.
func (b *Backend) List(ctx context.Context) ([]backend.Session, error) {
	sockets, err := b.sockets()
	if err != nil {
		return nil, fmt.Errorf("list zmx sessions: %w", err)
	}
	probeCtx, cancel := b.bound(ctx, b.limits.probe, "")
	defer cancel()
	// Without a hostname only a cwd with no host, or localhost, reads as
	// local; every other field is unaffected.
	hostname, _ := b.hostname()
	l := &listing{Backend: b, caller: ctx, ctx: probeCtx, hostname: hostname, slots: make(chan struct{}, maxProbes)}
	l.dials.Add(len(sockets))
	probes := make([]probed, len(sockets))
	var wg sync.WaitGroup
	for i, s := range sockets {
		wg.Go(func() { probes[i] = l.probe(s.name) })
	}
	held, unread := l.judgeRefusals()
	wg.Wait()
	if unread != nil && ctx.Err() != nil {
		return nil, fmt.Errorf("list zmx sessions: %w", context.Cause(ctx))
	}
	sessions := []backend.Session{}
	for _, p := range probes {
		if p.cut {
			return nil, fmt.Errorf("list zmx sessions: %w", context.Cause(ctx))
		}
		if !p.gone && (!p.refused || held[p.session.Name] != nil) {
			sessions = append(sessions, p.session)
		}
	}
	return sessions, nil
}

// Sockets is the directory's, a stale one included, since only its daemon or the
// process table can tell it from another. A socket is written to as it is made
// and never again, so the time it last was is when it was made.
func (b *Backend) Sockets() (map[string]backend.SocketFile, error) {
	sockets, err := b.sockets()
	if err != nil {
		return nil, fmt.Errorf("find zmx's sockets: %w", err)
	}
	files := make(map[string]backend.SocketFile, len(sockets))
	for _, s := range sockets {
		file := backend.SocketFile{Made: s.info.ModTime().UnixNano()}
		if st, ok := s.info.Sys().(*syscall.Stat_t); ok {
			file.Device, file.Inode = uint64(st.Dev), st.Ino
		}
		files[s.name] = file
	}
	return files, nil
}

// sockets finds the directory's sessions as zmx does: every entry whose stat,
// following symlinks, is a unix socket with a path short enough to connect to,
// in name order. zmx makes the directory with its first session, so a missing
// one holds none.
func (b *Backend) sockets() ([]socket, error) {
	entries, err := os.ReadDir(b.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var sockets []socket
	for _, e := range entries {
		name := e.Name()
		if len(name) > b.MaxNameLen() {
			continue
		}
		if info, err := os.Stat(b.path(name)); err == nil && info.Mode().Type() == fs.ModeSocket {
			sockets = append(sockets, socket{name: name, info: info})
		}
	}
	return sockets, nil
}

// listing is one List under way.
type listing struct {
	*Backend
	// ctx carries the listing's ceiling beneath the caller's context.
	caller, ctx context.Context
	hostname    string
	// slots holds one for each probe in flight.
	slots chan struct{}
	// dials is done once every socket has been dialled, or never got a slot.
	dials sync.WaitGroup
	// refused is the sockets whose refusals the process table is to judge,
	// complete once dials is done.
	mu      sync.Mutex
	refused []string
}

// probed is one socket's answer: its session; or gone when the socket is
// missing or stale; or refused, with its session's name, when the process table
// is to tell whether it is stale; or cut when the caller's context ended before
// the answer.
type probed struct {
	session            backend.Session
	gone, refused, cut bool
}

// probe asks the daemon behind name's socket for its Info record, keeping a
// session that fails to answer, for any reason but a missing or stale socket,
// with only its name known.
func (l *listing) probe(name string) probed {
	dialled := sync.OnceFunc(l.dials.Done)
	defer dialled()
	select {
	case l.slots <- struct{}{}:
		defer func() { <-l.slots }()
	case <-l.ctx.Done():
		return unanswered(l.caller, name, context.Cause(l.ctx))
	}
	c, err := dial(l.ctx, l.path(name))
	if err != nil {
		return l.undialled(name, err)
	}
	defer func() { _ = c.Close() }()
	dialled()
	i, err := c.askInfo()
	if err != nil {
		return unanswered(l.caller, name, failure(l.ctx, err))
	}
	return probed{session: sessionOf(name, i, l.hostname)}
}

// undialled is the probe of name, whose connect failed with err.
func (l *listing) undialled(name string, err error) probed {
	marked, judged := l.dialFailure(name, err)
	switch {
	case !judged:
		l.mu.Lock()
		defer l.mu.Unlock()
		l.refused = append(l.refused, name)
		return probed{session: backend.Session{Name: name}, refused: true}
	case gone(marked):
		return probed{gone: true}
	}
	return unanswered(l.caller, name, failure(l.ctx, marked))
}

// judgeRefusals waits for every socket to be dialled, and is what holders says
// of those whose refusals the process table is to judge.
func (l *listing) judgeRefusals() (held map[string]error, unread error) {
	l.dials.Wait()
	if len(l.refused) == 0 {
		return nil, nil
	}
	return l.holders(l.ctx, l.refused)
}

// sessionOf is the session that answered i, on the machine named hostname.
func sessionOf(name string, i info, hostname string) backend.Session {
	s := backend.Session{
		Name:     name,
		Answered: true,
		PID:      int(i.pid),
		Created:  i.createdAt(),
		Command:  i.cmd,
	}
	if !i.cwdTruncated() {
		s.Dir = localDir(i.cwd, hostname)
	}
	return s
}

// unanswered is a session that gave no answer, failing with err: cut short
// when err is the end of the caller's context.
func unanswered(caller context.Context, name string, err error) probed {
	return probed{session: backend.Session{Name: name}, cut: callerEnded(caller, err)}
}

// readInfo asks the daemon behind name's socket for its Info record.
func (b *Backend) readInfo(ctx context.Context, name string) (info, error) {
	c, err := b.connect(ctx, name)
	if err != nil {
		return info{}, failure(ctx, err)
	}
	defer func() { _ = c.Close() }()
	i, err := c.askInfo()
	if err != nil {
		return info{}, failure(ctx, err)
	}
	return i, nil
}
