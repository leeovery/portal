package cmd

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/snooze"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

// errBeingOpened is a session another terminal was still opening when a snooze
// stopped waiting for it.
var errBeingOpened = errors.New("another terminal is opening it")

// snoozeSession snoozes the session of b named name, for the surface via.
func snoozeSession(ctx context.Context, b backend.Backend, name, via string) error {
	dir, err := state.EnsureDir()
	if err != nil {
		return err
	}
	snoozer, err := newSnoozer(b, dir, via, func(ctx context.Context, live backend.Session) snooze.Capture {
		return saver.CaptureLast(ctx, b, dir, live)
	})
	if err != nil {
		return err
	}
	return snoozer.Snooze(ctx, name)
}

// snoozePanel snoozes a session an older build's resume panel holds, in the
// state directory dir, saving nothing of its screen, which is the panel's.
func snoozePanel(ctx context.Context, b backend.Backend, dir, name string) error {
	snoozer, err := newSnoozer(b, dir, "internal", nil)
	if err != nil {
		return err
	}
	return snoozer.Snooze(ctx, name)
}

// newSnoozer is the snooze over the state directory dir and the sessions of b,
// each session's last capture taken by save.
func newSnoozer(b backend.Backend, dir, via string, save func(context.Context, backend.Session) snooze.Capture) (snooze.Snoozer, error) {
	store, err := loadHookStore()
	if err != nil {
		return snooze.Snoozer{}, err
	}
	takes := runnerreg.New(dir)
	return snooze.New(snooze.Config{
		Backend: b, StateDir: dir, Index: sessionindex.In(dir), Hooks: store, Save: save, Via: via,
		Lock: func(ctx context.Context, session string) (func(), error) {
			release, err := takes.LockTake(ctx, session, snooze.LockWait)
			if errors.Is(err, fileutil.ErrLockTimedOut) {
				err = fmt.Errorf("%w: %w", errBeingOpened, err)
			}
			return release, err
		},
	}), nil
}

// notSnoozed words err, which kept the session s from being snoozed, for the
// user.
func notSnoozed(s tui.Session, err error) error {
	if gone, ok := sessionGoneError(s.Name, err); ok {
		return gone
	}
	switch label := s.DisplayName(); {
	case errors.Is(err, snooze.ErrKilled):
		return fmt.Errorf("Couldn't snooze %s: %w.", label, snooze.ErrKilled) //nolint:staticcheck // user-facing message
	case errors.Is(err, snooze.ErrUnconfirmed):
		return fmt.Errorf("%s hasn't ended yet, and may still go to sleep.", label) //nolint:staticcheck // user-facing message
	default:
		return fmt.Errorf("Couldn't snooze %s: %w. It's still running.", label, whyNotSnoozed(err)) //nolint:staticcheck // user-facing message
	}
}

// whyNotSnoozed is err's reason in the user's terms, where there is one.
func whyNotSnoozed(err error) error {
	switch {
	case errors.Is(err, errBeingOpened):
		return errBeingOpened
	case errors.Is(err, backend.ErrTimeout):
		return errNotAnswering
	}
	return err
}

var errNotAnswering = errors.New("it isn't answering")

// pickerSnoozer snoozes from the picker, each snooze begun at once and seen
// through though the picker is quit or attaches another session meanwhile.
type pickerSnoozer struct {
	ctx   context.Context
	b     backend.Backend
	under sync.WaitGroup
}

// Working reports whether the session's agent is working, which a snooze would
// cut short. Nothing hears a session's agent yet, so none is.
func (*pickerSnoozer) Working(tui.Session) bool { return false }

func (p *pickerSnoozer) Snooze(s tui.Session) (result func() error) {
	done := make(chan error, 1)
	p.under.Go(func() { done <- p.snooze(s) })
	return func() error { return <-done }
}

func (p *pickerSnoozer) snooze(s tui.Session) error {
	err := snoozeSession(p.ctx, p.b, s.Name, "tui")
	if err == nil {
		return nil
	}
	indexLogger.Warn("snooze failed", "op", "snooze", "session", s.Name, "error", err, "via", "tui")
	return notSnoozed(s, err)
}

// wait waits for every snooze begun to end. Each ends within the snooze's own
// bounds.
func (p *pickerSnoozer) wait() { p.under.Wait() }
