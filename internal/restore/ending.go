package restore

import (
	"context"
	"errors"
	"time"

	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/state"
)

// ErrBeingEnded is a session whose snooze or kill is under way still. One being
// killed is marked asleep until it is known to have ended, and made again in that
// moment it would be the killed session, back.
var ErrBeingEnded = errors.New("it is being snoozed or killed already")

// AwaitEnding waits, up to wait, for a snooze or a kill of the session name to
// settle, where one is under way, ahead of a BringBack or a BringBackKilled of it:
// call it before taking the bootstrap.lock either runs under, where nothing waits
// for one. One that can't be waited out holds neither up: the session is judged as it
// stands.
func (r *Restorer) AwaitEnding(ctx context.Context, name string, wait time.Duration) {
	r.endingStuck = false
	if !state.Snoozing.Raised(r.dir, name) {
		return
	}
	release, err := r.lockTake(ctx, name, wait)
	if err != nil {
		r.endingStuck = true
		r.logger.Warn("ending not awaited", "session", name, "detail", "lock", "error", err)
		return
	}
	release()
}

// settleEnding is ErrBeingEnded while a snooze or a kill of the session name is under
// way, whoever is at one holding the session's take lock throughout. With none, a
// snoozing flag that is up is of one that died, or whose kill nothing confirmed, and is
// lowered: the caller has found the session gone, and a kill still on its way went to
// the daemon that has gone with it. Left up, it would pass for the next session's, and
// its user's close for a snooze's. It is lowered under that lock, so it is never one
// that another has just raised.
func (r *run) settleEnding(ctx context.Context, name string) error {
	if !state.Snoozing.Raised(r.dir, name) {
		return nil
	}
	release, err := r.lockTake(ctx, name, 0)
	switch {
	case errors.Is(err, fileutil.ErrLockTimedOut) && !r.endingStuck:
		return ErrBeingEnded
	case err != nil:
		r.warn("snoozing flag left up", name, "error", err)
		return nil
	}
	defer release()
	if _, err := state.Snoozing.Clear(r.dir, name); err != nil {
		r.warn("clear snoozing flag failed", name, "error", err)
	}
	return nil
}

func (r *Restorer) lockTake(ctx context.Context, name string, wait time.Duration) (release func(), err error) {
	return runnerreg.New(r.dir).LockTake(ctx, name, wait)
}
