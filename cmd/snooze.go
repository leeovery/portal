package cmd

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/snooze"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

var (
	// errBeingOpened is a session another terminal was still opening when a
	// snooze stopped waiting for it.
	errBeingOpened = errors.New("another terminal is opening it")
	// errBeingEnded is one another snooze, or a kill, was still ending then.
	errBeingEnded = errors.New("it is being snoozed or killed already")
)

// snoozeSession snoozes the session of b named name, for the surface via, unless
// refuse, when given, says why it is to be left running.
func snoozeSession(ctx context.Context, b backend.Backend, name, via string, refuse func(live backend.Session) error) error {
	dir, err := state.EnsureDir()
	if err != nil {
		return err
	}
	cfg, err := snoozeConfig(b, dir, via)
	if err != nil {
		return err
	}
	cfg.Refuse = refuse
	return snooze.New(cfg).Snooze(ctx, name)
}

// leftRunningError is why a snooze left a session running, worded for the user:
// no failure of the snooze's.
type leftRunningError struct{ error }

func (e leftRunningError) Unwrap() error { return e.error }

// snoozeShown is snoozeSession for the session s as shown, one that fails logged
// and worded for the user.
func snoozeShown(ctx context.Context, b backend.Backend, s tui.Session, via string, refuse func(live backend.Session) error) error {
	err := snoozeSession(ctx, b, s.Name, via, refuse)
	if err == nil {
		return nil
	}
	if left, ok := errors.AsType[leftRunningError](err); ok {
		return left
	}
	indexLogger.Warn("snooze failed", "op", "snooze", "session", s.Name, "error", err, "via", via)
	return notSnoozed(s, err)
}

// snoozeConfig is what every snooze and every kill of b's sessions works on, over
// the state directory dir, for the surface via.
func snoozeConfig(b backend.Backend, dir, via string) (snooze.Config, error) {
	store, err := loadHookStore()
	if err != nil {
		return snooze.Config{}, err
	}
	takes, owners := runnerreg.New(dir), commandOwner()
	return snooze.Config{
		Backend: b, StateDir: dir, Index: sessionindex.In(dir), Hooks: store, Via: via,
		Save: func(ctx context.Context, live backend.Session) snooze.Capture {
			return saver.CaptureLast(ctx, b, dir, live)
		},
		Left: owners.LeftIn(b, store), WorkDir: owners.WorkDirIn(b, store),
		Forget: func(dropped ...sessionindex.Entry) { forgetEntries(dir, dropped, via) },
		Lock: func(ctx context.Context, session string) (func(), error) {
			release, err := takes.LockTake(ctx, session, snooze.LockWait)
			switch {
			case !errors.Is(err, fileutil.ErrLockTimedOut):
				return release, err
			case state.Snoozing.Raised(dir, session):
				return nil, fmt.Errorf("%w: %w", errBeingEnded, err)
			}
			return nil, fmt.Errorf("%w: %w", errBeingOpened, err)
		},
	}, nil
}

// notSnoozed words err, which kept the session s from being snoozed, for the
// user.
func notSnoozed(s tui.Session, err error) error {
	label := s.DisplayName()
	if gone, ok := sessionGoneError(label, err); ok {
		return gone
	}
	switch {
	case errors.Is(err, snooze.ErrKilled):
		return fmt.Errorf("Couldn't snooze %s: %w.", label, snooze.ErrKilled) //nolint:staticcheck // user-facing message
	case errors.Is(err, snooze.ErrUnconfirmed):
		return fmt.Errorf("%s hasn't ended yet, and may still go to sleep.", label) //nolint:staticcheck // user-facing message
	case errors.Is(err, snooze.ErrUnmarked):
		return tui.EndedError{Err: fmt.Errorf("%s has ended, but %w.", label, err)} //nolint:staticcheck // user-facing message
	case errors.Is(err, errBeingEnded):
		return fmt.Errorf("%s is being snoozed or killed already.", label) //nolint:staticcheck // user-facing message
	case errors.Is(err, snooze.ErrUntold):
		return fmt.Errorf("Couldn't snooze %s: %w. Portal couldn't tell whether it's still running.", label, whyNotEnded(err)) //nolint:staticcheck // user-facing message
	default:
		return fmt.Errorf("Couldn't snooze %s: %w. It's still running.", label, whyNotEnded(err)) //nolint:staticcheck // user-facing message
	}
}

// whyNotEnded is err's reason, for a session a snooze or a kill left running, in
// the user's terms, where there is one.
func whyNotEnded(err error) error {
	switch {
	case errors.Is(err, errBeingOpened):
		return errBeingOpened
	case errors.Is(err, backend.ErrTimeout):
		return errNotAnswering
	}
	return err
}

var errNotAnswering = errors.New("it isn't answering")

// pickerSnoozer snoozes from the picker.
type pickerSnoozer struct {
	ctx context.Context
	b   backend.Backend
}

// Work is what a snooze of each of sessions would cut short now, told of the rows the
// picker shows. One that isn't answering gives no creation, so nothing can tell of it.
func (p pickerSnoozer) Work(sessions ...tui.Session) []agents.Work {
	read := make([]backend.Session, len(sessions))
	for i, s := range sessions {
		read[i] = backend.Session{Name: s.Name, Created: s.Created, PID: s.PID}
	}
	work, _ := workIn(p.ctx, p.b, read...)
	return work
}

// errSlowLook is a look at what a session runs that was given up on.
var errSlowLook = errors.New("looking took too long")

// workIn is what ending each of sessions, those of b as last read, would cut short, by
// what it runs now and what its agents last said, all of it one look and over within
// snooze.RefuseWait. An error is why nothing can tell, of one no more than another.
func workIn(ctx context.Context, b backend.Backend, sessions ...backend.Session) ([]agents.Work, error) {
	ctx, cancel := context.WithTimeout(ctx, snooze.RefuseWait)
	defer cancel()
	work, err := fileutil.Within(ctx, func() ([]agents.Work, error) { return lookForWork(ctx, b, sessions) })
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return slices.Repeat([]agents.Work{agents.RunsUntold}, len(sessions)), errSlowLook
	case work == nil: // The caller's own context ended first.
		return slices.Repeat([]agents.Work{agents.WorkUntold}, len(sessions)), err
	}
	return work, err
}

func lookForWork(ctx context.Context, b backend.Backend, sessions []backend.Session) ([]agents.Work, error) {
	untold := slices.Repeat([]agents.Work{agents.WorkUntold}, len(sessions))
	dir, err := state.Dir()
	if err != nil {
		return untold, err
	}
	heard, err := agents.In(dir).Read()
	if err != nil {
		return untold, err
	}
	runs, err := b.Jobs(ctx, sessions...)
	if err != nil {
		runs = slices.Repeat([]foreground.Jobs{{Untold: true}}, len(sessions))
	}
	work := make([]agents.Work, len(sessions))
	for i, s := range sessions {
		work[i] = heard.Work(s.Name, s.Created, s.PID, runs[i])
	}
	return work, err
}

func (p pickerSnoozer) Snooze(s tui.Session, asked bool) error {
	refuse := func(live backend.Session) error {
		return leftAtWork(p.ctx, p.b, live, func(why, _ string) error {
			return fmt.Errorf("%s was left running: %s.", s.DisplayName(), why) //nolint:staticcheck // user-facing message
		})
	}
	if asked {
		refuse = nil
	}
	return snoozeShown(p.ctx, p.b, s, "tui", refuse)
}
