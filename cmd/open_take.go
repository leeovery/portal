package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/saverhost"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/snooze"
	"github.com/leeovery/portal/internal/tui"
)

// takeWait bounds the take's wait for no terminal to hold the session, and
// then the wait for the attach it took for to lead it. zmx makes a client
// the session's leader as it attaches only while none leads, and sizes the
// session and draws its first frame for the leader alone, so an attach that
// began beside another terminal would be drawn for that terminal until its
// first keystroke.
const takeWait = 2 * time.Second

// takeLockWait bounds the wait for another hold on a session's take lock: the
// longer of another take's and a snooze's, each wait at its bound and each
// backend call at its ceiling, zmx's pinned within saverhost's, with
// takeLockSlack over. A take's is its asks of the session's runners, all at
// once; its first read of what holds the session, which asks for the leader and
// then reads the process table; its detach; its wait for the session to be
// alone, whose asks and detaches that wait's bound cuts short; and its attach's
// wait to lead, whose reads it cuts short too. An unseen terminal's hold is
// within a take's: a read of what holds the session, one more of the session,
// and its attach's wait to hold it. The bound is each waiter's own, from its own
// start, and flock serves waiters in no order, so of three takes of a session at
// once the third may wait out two holds and go on without the lock beside the
// second, which is not stuck. A take that goes on without it is logged, and its
// attach is at worst drawn for the other terminal until its first keystroke.
func takeLockWait() time.Duration {
	take := runnerreg.AskBound() + saverhost.ReadCeiling + saverhost.DetachCeiling + 2*takeWait
	return max(take, snooze.Hold()) + takeLockSlack
}

// takeLockSlack covers what no bound does: the registry's scan, the process
// table's, for each read of what holds the session, the record's write and the
// attach's start.
const takeLockSlack = 5 * time.Second

// takePoll spaces the reads of the take's waits.
const takePoll = 20 * time.Millisecond

var (
	// errNotAlone is the take's wait running out with a terminal still on the
	// session.
	errNotAlone = errors.New("a terminal still holds the session")
	// errNotLeading is the wait for the attach to lead running out.
	errNotLeading = errors.New("the attach does not lead the session")
)

// take takes name from every other terminal holding it, before this one
// attaches it, so this one is its only terminal and leads it from its first
// frame, and returns the release of name's take lock, which the caller hands
// to awaitLead once the attach has begun. Under the lock, where it goes is
// recorded, for a terminal the backend detaches and a signpost up for it
// anywhere; every other Portal runner on the session is asked to let it go,
// saying where it went; then, while a terminal still holds it (a raw zmx
// client, a runner that didn't let go or whose client lingers, or a client zmx
// switched onto it from another session, which no runner's entry names), every
// client is detached through the backend, again on each read of the wait that
// finds one still there, until none holds it, within takeWait. It never kills and sends the session's program nothing. Portal's
// own sessions are never taken. A take that fails is logged and the attach
// goes ahead, drawn for another terminal at worst, but for one that finds the
// session gone, which fails with an error wrapping backend.ErrNoSuchSession,
// the lock released: the attach would make a new session of that name. Nor is a
// session taken for a window that has closed, which the caller attaches nothing
// in.
func (c attachConnector) take(ctx context.Context, name string) (release func(), err error) {
	if backend.IsPortalOwned(name) {
		return func() {}, nil
	}
	release = c.lockTake(ctx, name)
	if c.windowClosed() {
		return release, nil
	}
	by := tui.WhereFrom(os.LookupEnv)
	if err := c.runners.RecordTake(name, by); err != nil {
		attachLogger.Warn("take failed", "session", name, "detail", "record", "error", err)
	}
	// The registry logs each runner's answer; one that didn't let go is left
	// to the backend's detach.
	_, _ = c.runners.Take(ctx, name, by)
	if err := c.detachOthers(ctx, name); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// detachOthers detaches every client from the session while a terminal holds
// it, until none does. It logs what fails, and returns only the error that found
// the session gone.
func (c attachConnector) detachOthers(ctx context.Context, name string) error {
	held, err := backend.Held(ctx, c.backend, name)
	if err != nil {
		return takeFailed(name, "read", err)
	}
	if !held {
		return nil
	}
	if err := c.backend.Detach(ctx, name); err == nil {
		attachLogger.Info("clients detached", "session", name)
	} else if gone := takeFailed(name, "detach", err); gone != nil {
		return gone
	}
	if err := c.awaitAlone(ctx, name); err != nil {
		return takeFailed(name, "wait", err)
	}
	return nil
}

// takeFailed logs err, a failure of the take of name at step, and returns it
// when it is one no attach may follow: the session is gone.
func takeFailed(name, step string, err error) error {
	attachLogger.Warn("take failed", "session", name, "detail", step, "error", err)
	if errors.Is(err, backend.ErrNoSuchSession) {
		return err
	}
	return nil
}

// lockTake takes name's take lock, within takeLockWait. A lock that can't be
// had is logged, and the take goes ahead without it.
func (c attachConnector) lockTake(ctx context.Context, name string) (release func()) {
	release, err := c.runners.LockTake(ctx, name, takeLockWait())
	if err != nil {
		attachLogger.Warn("take failed", "session", name, "detail", "lock", "error", err)
		return func() {}
	}
	return release
}

// awaitAlone waits, within c.takeWait, for no terminal to hold the session,
// detaching every client again whenever a read finds one still holding it:
// one that connected since the last detach, or one still going.
func (c attachConnector) awaitAlone(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeoutCause(ctx, c.takeWait, fmt.Errorf("%w after %s", errNotAlone, c.takeWait))
	defer cancel()
	for {
		held, err := backend.Held(ctx, c.backend, name)
		switch {
		case err != nil:
			return err
		case !held:
			return nil
		}
		if err := c.backend.Detach(ctx, name); err != nil {
			return err
		}
		if err := backend.Pause(ctx, takePoll); err != nil {
			return err
		}
	}
}

// awaitLead releases the take lock once leads, the attach's Confirm, finds
// its client leading name, the attach ending first, or c.takeWait passing,
// which is logged. With nothing to confirm by it releases it at once.
func (c attachConnector) awaitLead(ctx context.Context, name string, leads func(context.Context) error, release func()) {
	defer release()
	if leads == nil {
		return
	}
	ctx, cancel := context.WithTimeoutCause(ctx, c.takeWait, fmt.Errorf("%w after %s", errNotLeading, c.takeWait))
	defer cancel()
	for leads(ctx) != nil {
		if err := backend.Pause(ctx, takePoll); err != nil {
			if errors.Is(err, errNotLeading) {
				attachLogger.Warn("take failed", "session", name, "detail", "lead", "error", err)
			}
			return
		}
	}
}

// attachEnd is how an attach ended.
type attachEnd struct {
	runner.Outcome
	// lost is its session, where that left this terminal with nobody here asking it
	// to: another terminal took it, or it was snoozed or killed from somewhere else. It
	// names none where none of those did.
	lost tui.Signpost
}

// Picker reports whether the picker follows the attach.
func (e attachEnd) Picker() bool { return e.Outcome.Picker() || e.lost.Session != "" }

// judged is out, the end of an attach that began at began, to the creation of its
// session attached reports, with where the session went where it was lost to this
// terminal. A drop is judged: zmx dropped the attach's client with nothing here
// asking for it. One that is neither another terminal's take nor a snooze's nor a kill's
// exits to the shell: the session ended, or a detach typed in it left no terminal on it. Each
// drop's judgement is logged, so a landing that surprises can be told.
func (c attachConnector) judged(attached backend.Session, out runner.Outcome, began time.Time) attachEnd {
	lost := tui.Signpost{Session: attached.Name, By: out.By, Since: began}
	switch {
	case out.Taken:
		return attachEnd{out, lost}
	case !out.Dropped:
		return attachEnd{Outcome: out}
	}
	by, why, err := c.judgeDrop(c.cmd.Context(), attached, began)
	result := "shell"
	switch why {
	case dropRecorded, dropHeld:
		result, lost.By = "taken", by
	case dropSnoozed:
		result, lost.Where = "snoozed", tui.Snoozed
	case dropKilled:
		result, lost.Where = "killed", tui.Killed
	default:
		lost = tui.Signpost{}
	}
	attrs := []any{"session", attached.Name, "result", result, "detail", string(why)}
	if err != nil {
		attrs = append(attrs, "error", err)
	}
	attachLogger.Info("drop judged", attrs...)
	return attachEnd{out, lost}
}

// dropWhy is what a drop's judgement found.
type dropWhy string

const (
	dropRecorded dropWhy = "a take since the attach began recorded where the session went"
	dropHeld     dropWhy = "another terminal holds the session"
	dropSnoozed  dropWhy = "a snooze since the attach began put the session to sleep"
	dropKilled   dropWhy = "a kill since the attach began ended the session"
	dropEnded    dropWhy = "the session ended"
	dropUnheld   dropWhy = "no terminal holds the session"
	dropUnjudged dropWhy = "the session could not be judged"
)

// judgeDrop judges the drop of the attach to attached that began at began: taken,
// with where it went when the take's record says, snoozed, killed, or why none of those.
func (c attachConnector) judgeDrop(ctx context.Context, attached backend.Session, began time.Time) (by string, why dropWhy, err error) {
	name := attached.Name
	live, err := c.backend.Exists(ctx, name)
	if !live {
		// One that ended a moment ago may give no answer yet.
		why, unread := c.endedBy(ctx, attached, began)
		if unread != nil || why == dropEnded && err != nil {
			return "", dropUnjudged, errors.Join(err, unread)
		}
		return "", why, nil
	}
	if by = c.runners.TakenBy(name, began); by != "" {
		return by, dropRecorded, nil
	}
	held, err := backend.Held(ctx, c.backend, name)
	switch {
	case err != nil:
		return "", dropUnjudged, err
	case !held:
		return "", dropUnheld, nil
	}
	return "", dropHeld, nil
}

// endedBy is what ended attached: a snooze since began, a kill since then, or anything
// else. With its creation unread, as by an attach that ended at once, the time alone
// tells: a client held it from then until it ended.
func (c attachConnector) endedBy(ctx context.Context, attached backend.Session, began time.Time) (dropWhy, error) {
	shown, err := settledIndex(ctx, c.runners, attached.Name)
	if err != nil {
		return "", err
	}
	since := func(e sessionindex.Entry, at time.Time) bool {
		same := attached.Created.IsZero() || e.SameCreation(attached.Created, attached.PID)
		return same && !at.Before(began)
	}
	if e, _ := shown.idx.Lookup(attached.Name); e.Snoozed() && since(e, e.Asleep.At) {
		return dropSnoozed, nil
	}
	if k, killed := shown.idx.LookupKilled(attached.Name); killed && since(k.Entry, k.At) {
		return dropKilled, nil
	}
	return dropEnded, nil
}
