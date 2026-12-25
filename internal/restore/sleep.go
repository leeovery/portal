package restore

import (
	"context"
	"errors"
	"fmt"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// errNoEntry is a session with no entry to bring it back by.
var errNoEntry = errors.New("it has no entry in sessions.json")

// Sleep ends the live session named name and leaves it asleep, its entry,
// transcript and resume command kept. It is marked before it is ended, so
// nothing cut short part way loses it, and one that can't be marked is not
// ended. One that can't be ended has its flag lowered again, and a poll that
// finds it live repays its mark.
func (r *Restorer) Sleep(ctx context.Context, name string) error {
	if err := MarkAsleep(r.dir, name); err != nil {
		return err
	}
	err := r.backend.Kill(ctx, name)
	if err == nil || errors.Is(err, backend.ErrNoSuchSession) {
		return nil
	}
	return errors.Join(err, lowerHydrating(r.dir, name))
}

// MarkAsleep marks the entry of the live session named name, in the state
// directory dir, owed a restore, as the session is about to end: no saver
// drops it then, and opening it brings it back. It fails, marking nothing, for
// a session with no entry.
//
// The session's hydrating flag goes up first and stays up once the session has
// gone, for the next bootstrap to lower: a saver still working from a listing
// that showed the session live would otherwise repay the mark, and drop the
// entry two minutes on.
func MarkAsleep(dir, name string) error {
	if err := state.Hydrating.Set(dir, name); err != nil {
		return fmt.Errorf("raise its hydrating flag: %w", err)
	}
	if _, err := sessionindex.Update(dir, via, func(idx *sessionindex.Index) error {
		if _, ok := idx.Lookup(name); !ok {
			return errNoEntry
		}
		idx.Owe(name)
		return nil
	}); err != nil {
		return errors.Join(fmt.Errorf("mark it owed a restore: %w", err), lowerHydrating(dir, name))
	}
	return nil
}

func lowerHydrating(dir, name string) error {
	if _, err := state.Hydrating.Clear(dir, name); err != nil {
		return fmt.Errorf("clear its hydrating flag: %w", err)
	}
	return nil
}
