package zmx

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/programstatus"
)

// listenBuffer is how much of what a session prints a listening reads at once.
const listenBuffer = 64 << 10

// listening is a connection that asked for the session's output, and asks
// nothing more.
type listening struct {
	*conn
	backend *Backend
	ctx     context.Context
	socket  socket
}

// Listen sends one Tail, which has zmx send the connection the session's output
// and changes nothing else: it isn't an Init, so zmx doesn't take the
// connection for a terminal. A zmx to 1.0.1 knows no Tail: it answers
// Unsupported, and sends every connection the output anyway. Nothing asks the
// daemon what protocol it speaks first, since that would cost a listener
// dropped one more answer to wait for before it hears again, and a conn's one
// frame is safe sent to any.
func (b *Backend) Listen(ctx context.Context, name string) (backend.Listening, error) {
	c, s, err := b.open(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("listen to session %q: %w", name, err)
	}
	if err := c.send(tagTail, nil); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("listen to session %q: %w", name, b.noAnswer(ctx, s, err))
	}
	c.r = bufio.NewReaderSize(c.nc, listenBuffer)
	return &listening{conn: c, backend: b, ctx: ctx, socket: s}, nil
}

// Hear reads the daemon's frames, passing over any but Output: the answer to
// the Tail, and what later zmxes may add.
func (l *listening) Hear(report func(programstatus.Report)) error {
	var reports programstatus.Scanner
	for {
		h, err := l.header()
		if err == nil && h.tag == tagOutput {
			err = l.scan(int(h.len), &reports, report)
		} else if err == nil {
			_, err = l.r.Discard(int(h.len))
		}
		if err != nil {
			return fmt.Errorf("listen to session %q: %w", l.socket.name, l.ended(err))
		}
	}
}

// ended is why the connection ended, given what failed its read: the context's
// cause, ErrNoSuchSession once the session has gone, and otherwise the session's
// dropping it.
func (l *listening) ended(err error) error {
	if err := failure(l.ctx, err); !errors.Is(err, io.EOF) || l.backend.stillHeld(l.socket) {
		return err
	}
	return backend.ErrNoSuchSession
}

// scan reads the next n bytes, an Output frame's payload, a buffer of them at a
// time.
func (l *listening) scan(n int, reports *programstatus.Scanner, report func(programstatus.Report)) error {
	for n > 0 {
		if _, err := l.r.Peek(1); err != nil {
			return err
		}
		printed, _ := l.r.Peek(min(n, l.r.Buffered()))
		reports.Scan(printed, report)
		n -= len(printed)
		_, _ = l.r.Discard(len(printed))
	}
	return nil
}
