package saver

import (
	"context"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// Last is what a session last showed, taken as its snooze is about to end it:
// a poll's capture of the one session, by the same rules and into the same
// files, but for the session's snoozing flag, which its snooze raised.
type Last struct {
	scrollback *scrollback
	session    backend.Session
	// began is the session's entry as the capture began.
	began    map[string]sessionindex.Entry
	captures []capture
	written  naming
}

// CaptureLast takes the last capture of live, a session of b that answers,
// into the state directory dir. A capture that fails, or a session Portal is
// restoring, leaves it with none: the last one saved stands, and the failure
// is logged as a poll's is.
func CaptureLast(ctx context.Context, b historian, dir string, live backend.Session) *Last {
	l := &Last{session: live, scrollback: &scrollback{
		backend: b, dir: dir, now: time.Now, creations: map[string]creation{},
		withheld: func(session string) bool { return state.Hydrating.Raised(dir, session) },
	}}
	if idx, err := sessionindex.Read(dir); err == nil {
		l.began = bySession(idx.Entries())
	}
	if t, ok := l.scrollback.take(ctx, live, time.Now(), func(creation) bool { return true }); ok && t.landed {
		l.captures = []capture{t.capture}
	}
	return l
}

// Name names in idx, the index as read under the commit lock, what the capture
// saved, and any file of the session's own its entry doesn't name, a capture a
// poll took and the snooze kept it from naming among them.
func (l *Last) Name(idx *sessionindex.Index) {
	l.written = namingIn(idx, l.began)
	l.scrollback.nameAgain(l.written, []backend.Session{l.session})
	l.scrollback.name(idx, l.captures)
	l.scrollback.clearScreens(idx, l.captures)
}

// Landed removes the files the write Name named in left no entry naming, as a
// poll's does. It runs once that write has landed, before the commit lock goes.
func (l *Last) Landed() { l.scrollback.discard(l.written, l.captures) }
