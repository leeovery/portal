package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/leeovery/portal/cmd/bootstrap"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

// stillAsleepError is a session, asleep or killed, that couldn't be brought back,
// worded for the user. It wraps why, which is no fault of a session that runs.
type stillAsleepError struct{ error }

func (e stillAsleepError) Unwrap() error { return e.error }

func isStillAsleep(err error) bool {
	_, ok := errors.AsType[stillAsleepError](err)
	return ok
}

// notBroughtBack words err, which kept the session shown as label from being
// brought back, on the command line and in the picker alike. Its entry stays
// kept, for another try.
func notBroughtBack(label string, err error) error {
	return stillAsleepError{fmt.Errorf("Couldn't bring back %s: %w. It's still asleep.", label, err)} //nolint:staticcheck // user-facing message per spec
}

// killedNotBroughtBack is notBroughtBack of the killed session s, which is killed
// still, or asleep where it couldn't be made again once it was back with the rest.
func killedNotBroughtBack(s tui.Session, err error) error {
	now := "It's asleep now."
	if shown, unread := readShownIndex(); unread != nil {
		now = "Portal couldn't tell what became of it."
	} else if _, killed := shown.idx.LookupKilled(s.Name); killed {
		now = "It's still under Killed."
	}
	return stillAsleepError{fmt.Errorf("Couldn't bring back %s: %w. %s", s.DisplayName(), err, now)} //nolint:staticcheck // user-facing message
}

var (
	bringBackFunc       = bringBack
	bringBackKilledFunc = bringBackKilled
)

// openOr opens result as openResolved does, but for a kept session, which is
// brought back first, or, judged again under bootstrap.lock and kept no
// longer, left for instead, which opens the target as if it had never been
// kept.
func openOr(cmd *cobra.Command, result resolver.QueryResult, command []string, instead func() error) error {
	if kept, ok := result.(*resolver.KeptResult); ok {
		return openKeptOr(cmd, kept.Name, command, instead)
	}
	return openResolved(cmd, result, command)
}

// openKept opens the kept session named name, as a pre-flight judged it:
// brought back, or, kept no longer under bootstrap.lock, the live session of
// that name the session pin finds, if any.
func openKept(cmd *cobra.Command, name string, command []string) error {
	return openKeptOr(cmd, name, command, func() error {
		qr, err := buildQueryResolver(cmd)
		if err != nil {
			return err
		}
		return openPinnedBy(cmd, qr.WithKept(nil), (*resolver.QueryResolver).ResolveSessionPin, name, command)
	})
}

// openKeptOr brings back the kept session named name and attaches it, or,
// when it is kept no longer, runs instead. A kept session is an attach
// target, so a command, which is mint-scoped, is refused before anything is
// brought back.
func openKeptOr(cmd *cobra.Command, name string, command []string, instead func() error) error {
	if len(command) > 0 {
		return NewUsageError(commandAttachOnlyMessage)
	}
	there, err := bringBackNamed(cmd, name)
	switch {
	case err != nil:
		return err
	case !there:
		return instead()
	}
	return openSessionFunc(cmd, name)
}

// bringBackNamed brings back the kept session named name, and reports whether
// it is there to attach: it isn't when it is kept no longer.
func bringBackNamed(cmd *cobra.Command, name string) (there bool, err error) {
	brought, err := broughtBack(noticingWaits(cmd), name, bringBackFunc)
	return err == nil && brought != restore.NoLongerKept, err
}

// broughtBack brings back the kept session named name through bring, and is what
// became of it, one that can't be worded by the label its entry shows.
func broughtBack(ctx context.Context, name string, bring func(context.Context, string) (restore.Brought, error)) (restore.Brought, error) {
	brought, err := bring(ctx, name)
	if err != nil {
		_, idx, _ := savedIndex()
		e, _ := idx.Lookup(name)
		return 0, notBroughtBack(cmp.Or(e.ShownLabel(), name), err)
	}
	return brought, nil
}

// noticingWaits is cmd's context, a long wait for bootstrap.lock told on its
// stderr.
func noticingWaits(cmd *cobra.Command) context.Context {
	return bootstrap.WithProgressEmitter(cmd.Context(), waitNotice(cmd.ErrOrStderr()))
}

// bringBackShown brings back the asleep session s as a surface lists it, or the
// killed one. One found running already is no failure, and one kept no longer is
// gone.
func bringBackShown(ctx context.Context, s tui.Session) error {
	killed, bring := !s.Killed.IsZero(), bringBackFunc
	if killed {
		bring = bringBackKilledFunc
	}
	brought, err := bring(ctx, s.Name)
	switch {
	case err != nil && killed:
		return killedNotBroughtBack(s, err)
	case err != nil:
		return notBroughtBack(s.DisplayName(), err)
	case brought == restore.NoLongerKept:
		gone, _ := sessionGoneError(s.DisplayName(), backend.ErrNoSuchSession)
		return gone
	}
	return nil
}

// pickerRestorer brings an asleep session back as the picker opens it, or a killed
// one: the one way any of those comes back.
type pickerRestorer struct{ ctx context.Context }

func (r pickerRestorer) BringBack(s tui.Session) error { return bringBackShown(r.ctx, s) }

// openPresence is what the picker's burst asks of each session marked: live's
// answer, but that one asleep is there to open, its window bringing it back.
func openPresence(ctx context.Context, live func(string) spawn.Presence) func(string) spawn.Presence {
	return func(name string) spawn.Presence {
		found := live(name)
		if found != spawn.Gone {
			return found
		}
		if asleep, err := (keptSessions{ctx: ctx}).IsKept(name); err == nil && asleep {
			return spawn.Present
		}
		return found
	}
}

// bringBack brings back the kept session named name through restore's own
// path, under bootstrap.lock, taken as a bootstrap takes it, within its bound
// and with its notice to ctx's progress emitter, so it never races a
// bootstrap's restore. It raises no restoring flag: the session's own
// hydrating flag keeps the saver from capturing it or repaying its entry, and
// a kept entry, owed or from before this boot, is one no saver drops. Raised
// by a run that died, restoring would stand the saver down until the next
// bootstrap, which a warm command never runs.
func bringBack(ctx context.Context, name string) (restore.Brought, error) {
	return bringBackFor(ctx, name, false)
}

// bringBackFor is bringBack for a session somebody is opening, or, unopened,
// for one nobody is.
func bringBackFor(ctx context.Context, name string, unopened bool) (restore.Brought, error) {
	return bringBackBy(ctx, name, unopened, (*restore.Restorer).BringBack)
}

// bringBackKilled is bringBack for a killed session, opened from among those.
func bringBackKilled(ctx context.Context, name string) (restore.Brought, error) {
	return bringBackBy(ctx, name, false, (*restore.Restorer).BringBackKilled)
}

// bringBackBy brings the session name back by by, under bootstrap.lock. Any snooze or
// kill of it is waited out and its folder looked at before the lock is taken, and once
// more where another has begun by then, or that look found nothing of it, its entry
// unread then or naming another folder since.
func bringBackBy(ctx context.Context, name string, unopened bool, by func(*restore.Restorer, context.Context, string) (restore.Brought, error)) (restore.Brought, error) {
	dir, err := state.Dir()
	if err != nil {
		return 0, err
	}
	restorer, err := keptRestorer(dir, unopened)
	if err != nil {
		return 0, err
	}
	bring := func() (restore.Brought, error) {
		settled := awaitEnded(ctx, dir, name)
		restorer.LookFor(ctx, name)
		release, err := holdBootstrapLock(ctx, dir)
		if err != nil {
			return 0, err
		}
		defer release()
		if settled && beingEnded(ctx, dir, name) {
			return 0, errBeingEnded
		}
		return by(restorer, ctx, name)
	}
	brought, err := bring()
	if errors.Is(err, restore.ErrUnlooked) || errors.Is(err, errBeingEnded) {
		return bring()
	}
	return brought, err
}

// awaitEnded waits for a snooze or a kill of the session name to settle, where one
// is under way, and reports whether none is: a session being killed is marked
// asleep until it is known to have ended, and brought back in that moment it would
// be the killed session, back. One that can't be waited out is judged as it stands.
func awaitEnded(ctx context.Context, dir, name string) (settled bool) {
	err := tryTake(ctx, dir, name, takeLockWait())
	if err != nil {
		attachLogger.Warn("ending not awaited", "session", name, "detail", "lock", "error", err)
	}
	return err == nil
}

// beingEnded reports whether a snooze or a kill of the session name is under way
// now, waiting for nothing: it is asked under bootstrap.lock, of one begun while
// that was waited for.
func beingEnded(ctx context.Context, dir, name string) bool {
	return errors.Is(tryTake(ctx, dir, name, 0), fileutil.ErrLockTimedOut)
}

// tryTake takes the take lock of the session name within wait, and lets it go,
// where the session's snoozing flag says a snooze or a kill may hold it. One that
// has died holds no lock, whatever its flag says.
func tryTake(ctx context.Context, dir, name string, wait time.Duration) error {
	if !state.Snoozing.Raised(dir, name) {
		return nil
	}
	release, err := runnerreg.New(dir).LockTake(ctx, name, wait)
	if err == nil {
		release()
	}
	return err
}

// keptRestorer is the restorer over the state directory dir that brings back
// a kept session in the backend that creates, running bootstrapExe as its
// helper, as the bootstrap's restore runs it.
func keptRestorer(dir string, unopened bool) (*restore.Restorer, error) {
	b, err := attachingBackend()
	if err != nil {
		return nil, err
	}
	exe, err := bootstrapExe()
	if err != nil {
		return nil, fmt.Errorf("find Portal's own executable: %w", err)
	}
	return restore.New(restore.Config{Backend: b, StateDir: dir, Exe: exe, Unopened: unopened, Logger: restoreLogger})
}
