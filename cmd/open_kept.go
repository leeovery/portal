package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/leeovery/portal/cmd/bootstrap"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/restore"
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
	bringBackWokenFunc  = bringBackWoken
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

// bringBackShown brings back, to be opened, the asleep session s as a surface lists it,
// or the killed one.
func bringBackShown(ctx context.Context, s tui.Session) (restore.Brought, error) {
	bring := bringBackFunc
	if !s.Killed.IsZero() {
		bring = bringBackKilledFunc
	}
	return broughtBackShown(ctx, s, bring)
}

// broughtBackShown brings back s, as a surface lists it, through bring, and is what
// became of it, or why it couldn't be, worded for the user. One found running already is
// no failure, and one kept no longer is gone.
func broughtBackShown(ctx context.Context, s tui.Session, bring func(context.Context, string) (restore.Brought, error)) (restore.Brought, error) {
	brought, err := bring(ctx, s.Name)
	switch {
	case err != nil && !s.Killed.IsZero():
		return 0, killedNotBroughtBack(s, err)
	case err != nil:
		return 0, notBroughtBack(s.DisplayName(), err)
	case brought == restore.NoLongerKept:
		gone, _ := sessionGoneError(s.DisplayName(), backend.ErrNoSuchSession)
		return 0, gone
	}
	return brought, nil
}

// pickerRestorer brings an asleep session back as the picker opens or wakes it, or a
// killed one it opens: the one way any of those comes back.
type pickerRestorer struct {
	ctx context.Context
	// unseen stands in for a terminal in each session made that nobody is opening.
	unseen *unseenTerminals
}

func (r pickerRestorer) BringBack(s tui.Session) (made bool, err error) {
	brought, err := bringBackShown(r.ctx, s)
	return brought == restore.BroughtBack, err
}

// Unopened has an unseen terminal attach to s, just made, for the program it starts.
// That goes on once Unopened returns, whatever the picker does.
func (r pickerRestorer) Unopened(s tui.Session) {
	r.unseen.attachResuming(r.ctx, s.Name, s.DisplayName())
}

// Wake is BringBack of a session known from the start to be Unopened.
func (r pickerRestorer) Wake(s tui.Session) error {
	brought, err := broughtBackShown(r.ctx, s, bringBackWokenFunc)
	if brought == restore.BroughtBack {
		r.Unopened(s)
	}
	return err
}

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
	return bringBackBy(ctx, name, forItsUser, (*restore.Restorer).BringBack)
}

// bringBackKilled is bringBack for a killed session, opened from among those.
func bringBackKilled(ctx context.Context, name string) (restore.Brought, error) {
	return bringBackBy(ctx, name, forItsUser, (*restore.Restorer).BringBackKilled)
}

// bringBackWoken is bringBack for a session its user wakes and doesn't open.
func bringBackWoken(ctx context.Context, name string) (restore.Brought, error) {
	return bringBackBy(ctx, name, forItsUserLater, (*restore.Restorer).BringBack)
}

// broughtFor is who a session is brought back for, which says what of its caller it is
// made with.
type broughtFor int

const (
	// forItsUser is one about to be opened: with all of it.
	forItsUser broughtFor = iota
	// forItsUserLater is one woken: without its terminal, which has no part in it and may
	// close meanwhile.
	forItsUserLater
	// forNobody is one an agent may have asked for: without its environment, but for the
	// resume command.
	forNobody
)

// bringBackBy brings the session name back by by, under bootstrap.lock. Any snooze or
// kill of it is waited out and its folder looked at before the lock is taken, and once
// more where another has begun by then, or that look found nothing of it, its entry
// unread then or naming another folder since.
func bringBackBy(ctx context.Context, name string, whom broughtFor, by func(*restore.Restorer, context.Context, string) (restore.Brought, error)) (restore.Brought, error) {
	dir, err := state.Dir()
	if err != nil {
		return 0, err
	}
	restorer, err := keptRestorer(ctx, dir, whom)
	if err != nil {
		return 0, err
	}
	bring := func() (restore.Brought, error) {
		restorer.AwaitEnding(ctx, name, takeLockWait())
		restorer.LookFor(ctx, name)
		release, err := holdBootstrapLock(ctx, dir)
		if err != nil {
			return 0, err
		}
		defer release()
		return by(restorer, ctx, name)
	}
	brought, err := bring()
	if errors.Is(err, restore.ErrUnlooked) || errors.Is(err, restore.ErrBeingEnded) {
		return bring()
	}
	return brought, err
}

// keptRestorer is the restorer over the state directory dir that brings back
// a kept session in the backend that creates, running bootstrapExe as its
// helper, as the bootstrap's restore runs it.
func keptRestorer(ctx context.Context, dir string, whom broughtFor) (*restore.Restorer, error) {
	b, err := attachingBackend()
	if err != nil {
		return nil, err
	}
	if whom == forItsUserLater {
		b = b.AwayFromTerminal()
	} else if run, ok := ctx.Value(openRunKey).(*openRun); ok {
		b = inWindow{b, run.window}
	}
	exe, err := bootstrapExe()
	if err != nil {
		return nil, fmt.Errorf("find Portal's own executable: %w", err)
	}
	return restore.New(restore.Config{Backend: b, StateDir: dir, Exe: exe, Unopened: whom == forNobody, Logger: restoreLogger})
}
