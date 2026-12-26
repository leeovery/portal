package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/devversion"
	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/restore"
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
	// errBeingSnoozed is one another snooze was still ending then.
	errBeingSnoozed = errors.New("it is being snoozed already")
)

// snoozeSession snoozes the session of b named name, for the surface via, unless
// refuse, when given, says why it is to be left running.
func snoozeSession(ctx context.Context, b backend.Backend, name, via string, refuse func(live backend.Session) error) error {
	dir, err := state.EnsureDir()
	if err != nil {
		return err
	}
	cfg, err := snoozeConfig(b, dir)
	if err != nil {
		return err
	}
	cfg.By, cfg.Via, cfg.Refuse = sessionindex.AsleepBySnooze, via, refuse
	cfg.Save = func(ctx context.Context, live backend.Session) snooze.Capture {
		return saver.CaptureLast(ctx, b, dir, live)
	}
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

// stopPanel ends a session an older build's resume panel holds, in the state
// directory dir, and leaves it asleep as the restart that stopped its work did:
// nobody snoozed it, so an eager resume command brings it back. It saves
// nothing of its screen, which is the panel's, nor of the directory it is in: it
// has done no work since a restore sent it there, for want of its own it may be.
func stopPanel(ctx context.Context, b backend.Backend, dir, name string) error {
	cfg, err := snoozeConfig(b, dir)
	if err != nil {
		return err
	}
	cfg.By, cfg.Marked, cfg.Via, cfg.WorkDir = sessionindex.AsleepByStop, restore.LeftOnPanel, "internal", nil
	return snooze.New(cfg).Snooze(ctx, name)
}

// snoozeConfig is what every snooze of b's sessions works on, over the state
// directory dir.
func snoozeConfig(b backend.Backend, dir string) (snooze.Config, error) {
	store, err := loadHookStore()
	if err != nil {
		return snooze.Config{}, err
	}
	takes, owners := runnerreg.New(dir), commandOwner()
	return snooze.Config{
		Backend: b, StateDir: dir, Index: sessionindex.In(dir), Hooks: store,
		Left: owners.LeftIn(b, store), WorkDir: owners.WorkDirIn(b, store),
		OtherSaver: func() bool { return otherSaver(dir) },
		Lock: func(ctx context.Context, session string) (func(), error) {
			release, err := takes.LockTake(ctx, session, snooze.LockWait)
			switch {
			case !errors.Is(err, fileutil.ErrLockTimedOut):
				return release, err
			case state.Snoozing.Raised(dir, session):
				return nil, fmt.Errorf("%w: %w", errBeingSnoozed, err)
			}
			return nil, fmt.Errorf("%w: %w", errBeingOpened, err)
		},
	}, nil
}

// otherSaver reports whether the saver in charge of the state directory dir may
// be another build's, as one an upgrade has yet to replace is, by the version it
// recorded as it started. No poll of that saver's is under way once another has
// recorded its own, since it holds the daemon's lock until it exits.
func otherSaver(dir string) bool {
	recorded, err := state.ReadVersionFile(dir)
	return err != nil || recorded != Version() || recorded == devversion.Unidentified
}

// keepsSaverOff reports whether the hydrating flag of the session name, in the
// state directory dir, was raised as it was left asleep and keeps another
// build's saver off its entry still. Unread, the entry may say so.
func keepsSaverOff(dir, name string) bool {
	if !otherSaver(dir) {
		return false
	}
	idx, err := sessionindex.Read(dir)
	e, _ := idx.Lookup(name)
	return err != nil || e.Asleep.Flagged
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
	case errors.Is(err, snooze.ErrUnmarked):
		return fmt.Errorf("%s has ended, but %w.", label, err) //nolint:staticcheck // user-facing message
	case errors.Is(err, errBeingSnoozed):
		return fmt.Errorf("%s is being snoozed already.", label) //nolint:staticcheck // user-facing message
	case errors.Is(err, snooze.ErrUntold):
		return fmt.Errorf("Couldn't snooze %s: %w. Portal couldn't tell whether it's still running.", label, whyNotSnoozed(err)) //nolint:staticcheck // user-facing message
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
	ctx context.Context
	b   backend.Backend
	// begun is the last snooze of each session, in the order they began. The
	// picker begins no second one of a session before the first has ended.
	begun []*begunSnooze
}

// begunSnooze is a snooze under way, or, once ended is closed, over, with why
// it failed.
type begunSnooze struct {
	session tui.Session
	ended   chan struct{}
	err     error
}

func (s *begunSnooze) wait() error {
	<-s.ended
	return s.err
}

func (s *begunSnooze) over() bool {
	select {
	case <-s.ended:
		return true
	default:
		return false
	}
}

// Work is whether anything in s is at work, told of the row the picker shows.
// One that isn't answering gives no creation, so nothing can tell of it.
func (*pickerSnoozer) Work(s tui.Session) agents.Work {
	work, _ := agentWork(s.Name, s.Created, s.PID)
	return work
}

// agentWork is whether the agent in the session name, created at created and
// running pid, is at work. An error is why nothing can tell.
func agentWork(name string, created time.Time, pid int) (agents.Work, error) {
	dir, err := state.Dir()
	if err != nil {
		return agents.WorkUntold, err
	}
	sessions, err := agents.In(dir).Read()
	return sessions.Work(name, created, pid), err
}

func (p *pickerSnoozer) Snooze(s tui.Session) (result func() error) {
	begun := &begunSnooze{session: s, ended: make(chan struct{})}
	p.begun = append(slices.DeleteFunc(p.begun, func(b *begunSnooze) bool { return b.session.Name == s.Name }), begun)
	go func() {
		defer close(begun.ended)
		begun.err = snoozeShown(p.ctx, p.b, s, "tui", nil)
	}()
	return begun.wait
}

// snoozeNotice is how long a picker that has closed waits for its snoozes
// before it says so: one ends in a fraction of a second, unless its session
// isn't answering or a lock is held.
const snoozeNotice = time.Second

// finish waits for every snooze begun to end, the picker having closed, and
// returns why each of the sessions named untold wasn't snoozed, which the
// picker closed too soon to say. Each ends within the snooze's own bounds. One
// that takes a while is named on w, the terminal showing nothing meanwhile.
func (p *pickerSnoozer) finish(untold []string, w io.Writer) []error {
	late := make(chan struct{})
	notice := time.AfterFunc(snoozeNotice, func() { close(late) })
	defer notice.Stop()
	var failed []error
	for _, s := range p.begun {
		select {
		case <-s.ended:
		case <-late:
		}
		if !s.over() {
			_, _ = fmt.Fprintf(w, "Waiting for %s to go to sleep…\n", s.session.DisplayName())
		}
		if err := s.wait(); err != nil && slices.Contains(untold, s.session.Name) {
			failed = append(failed, err)
		}
	}
	return failed
}
