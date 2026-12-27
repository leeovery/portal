package saver

import (
	"context"
	"fmt"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// confirmBudget bounds, together, the backend calls one poll makes under the
// commit lock. Forget, in the same hold, waits up to 2 s on the hooks lock
// twice, so a poll waits at most 0.5 + 2 × 2 = 4.5 s holding the lock: inside
// the 5 s every other writer of the index waits for it, as a mint recording
// the directory it was opened in must.
var confirmBudget = 500 * time.Millisecond

// claim claims each answering session's entry by the one claim rule, with no
// dir, since the saver knows none Portal minted a session in, and records
// where the session works and what has its terminal. A claimed entry records the
// listed creation, so both are its own. What wasn't read stays as it was
// recorded. It returns how many entries the claims changed.
func (s *Saver) claim(ctx context.Context, idx *sessionindex.Index, l listing, rule sessionindex.Rule) int {
	ctx, cancel := context.WithTimeoutCause(ctx, confirmBudget, fmt.Errorf("the poll's %s to confirm claims ran out: %w", confirmBudget, backend.ErrTimeout))
	defer cancel()
	claimed, now := 0, s.now()
	defer s.looks.landed()
	for _, live := range l.answered {
		if !s.settleAsleep(ctx, idx, live, rule) || !s.claimable(ctx, idx, live) {
			continue
		}
		changed, err := idx.Claim(live.Name, "", live.Created, live.PID, rule)
		if err != nil {
			claimSkipped(live.Name, "the claim rule refuses it", err)
			continue
		}
		if changed {
			claimed++
		}
		if dir := l.found.Dirs[live.Name]; dir != "" {
			idx.RecordCwd(live.Name, dir)
		}
		if has, read := l.found.Foregrounds[live.Name]; read {
			e, _ := idx.Lookup(live.Name)
			last, settled := s.looks.settle(live.Name, e.Foreground.State, e.Foreground.Settled, has, l.found.OwnPrompts[live.Name], now)
			idx.RecordForeground(live.Name, last, settled)
		}
	}
	return claimed
}

// settleAsleep reports whether nothing that leaves a session asleep keeps the
// poll off the listed session's entry. A snooze under way does: its session is
// about to end, and what the snooze records of it is the later. With its flag
// down, an entry recorded as left asleep is of a session that has ended, the
// listing being stale, or of one that hasn't: its snooze was cut short, or the
// kill never landed, or a listing missed it. One that still answers as listed
// is such a one, so its mark goes, with the hydrating flag raised beside it, and
// it is any other session again.
func (s *Saver) settleAsleep(ctx context.Context, idx *sessionindex.Index, live backend.Session, rule sessionindex.Rule) bool {
	if state.Snoozing.Raised(s.dir, live.Name) {
		claimSkipped(live.Name, "it is being snoozed", nil)
		return false
	}
	e, held := idx.Lookup(live.Name)
	if !held || !e.LeftAsleep() || !e.SameCreation(live.Created, live.PID) {
		return true
	}
	if !s.confirmed(ctx, live) {
		return false
	}
	if e.Asleep.Flagged {
		if _, err := state.Hydrating.Clear(s.dir, live.Name); err != nil {
			claimSkipped(live.Name, "the hydrating flag its snooze raised can't be lowered", err)
			return false
		}
	}
	idx.Wake(live.Name, live.Created, live.PID, rule)
	return true
}

// claimable reports whether the listed session's entry is claimed. An entry
// recording the listed creation is, with no backend call, so a quiet poll
// makes none under the lock, but for one the claim would repay. A session
// reporting no creation is not, as a mint, a rename and a hook set refuse one:
// its entry stays as it is, and it gets none, since no drop could ever remove
// an entry recording no creation. Any other claim makes or replaces an entry,
// adopts one, or repays one, on the word of a listing taken outside the lock,
// so it waits on the session confirming that it still answers as listed: a
// kill ends the session before it removes the entry, and a claim made between
// the two would bring the session back.
func (s *Saver) claimable(ctx context.Context, idx *sessionindex.Index, live backend.Session) bool {
	e, held := idx.Lookup(live.Name)
	switch {
	case held && e.SameCreation(live.Created, live.PID) && !s.repays(e):
		return true
	case live.Created.IsZero():
		claimSkipped(live.Name, "it reports no creation", nil)
		return false
	}
	return s.confirmed(ctx, live)
}

// repays reports whether a claim of e's own session would repay the restore
// it is owed: one whose helper is still to finish its restore repays none.
func (s *Saver) repays(e sessionindex.Entry) bool {
	return e.Owed && !state.Hydrating.Raised(s.dir, e.Name)
}

// confirmed reports whether the session still answers with the creation the
// listing gave. One that can't be asked before the poll's budget runs out
// waits for the next poll.
func (s *Saver) confirmed(ctx context.Context, live backend.Session) bool {
	current, err := s.backend.Session(ctx, live.Name)
	switch {
	case err != nil && ctx.Err() != nil:
		claimSkipped(live.Name, "it was not confirmed in time", err)
		return false
	case err != nil:
		claimSkipped(live.Name, "it no longer answers as listed", err)
		return false
	case !current.Created.Equal(live.Created) || current.PID != live.PID:
		claimSkipped(live.Name, "it answers as another creation than listed", nil)
		return false
	}
	return true
}

func claimSkipped(session, detail string, err error) {
	attrs := []any{"op", "claim-skipped", "session", session, "detail", detail}
	if err != nil {
		attrs = append(attrs, "error", err)
	}
	logger.Debug("claim-skipped", append(attrs, "via", via)...)
}
