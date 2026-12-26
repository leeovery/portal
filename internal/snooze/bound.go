package snooze

import (
	"time"

	"github.com/leeovery/portal/internal/commitlock"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/saverhost"
)

// LockWait is how long a snooze waits for its session's take lock. An open
// holds it for a moment, until its attach leads the session; past this the open
// is stuck, or another snooze is, and the session is best left alone.
const LockWait = 5 * time.Second

// Hold bounds how long a snooze holds its session's take lock, its capture
// among what it does.
func Hold() time.Duration { return saverhost.HistoryCeiling + HoldUnsaved() }

// HoldUnsaved is Hold for a snooze that saves nothing, each backend call at its
// ceiling and each lock's wait at its bound: its read of the session; the
// resume command read, judged by another read of it and of the session, and
// removed; the directory to reopen in, found by the same two reads and one of
// the processes; the mark's write; the kill; the read after one that failed, or
// in its place the read of a session with no entry to mark; and the write that
// settles the mark.
func HoldUnsaved() time.Duration {
	left := 3*hooks.LockBound() + saverhost.ReadCeiling
	workDir := hooks.LockBound() + 2*saverhost.ReadCeiling
	return saverhost.ReadCeiling + left + workDir + commitlock.Bound() +
		saverhost.KillCeiling + saverhost.ReadCeiling + commitlock.Bound()
}
