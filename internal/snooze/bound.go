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

// Hold bounds how long a snooze holds its session's take lock, each backend
// call at its ceiling and each lock's wait at its bound: its read of the
// session, its capture, its reads of where the work runs and of the resume
// command; the mark's write, with a resume command to remove; the kill; the
// read after one that failed, or in its place the read of a session with no
// entry to mark; and the write that settles the mark. What Left
// takes is no part of it, reading only this machine's processes.
func Hold() time.Duration {
	reads := 3 * saverhost.ReadCeiling
	mark := commitlock.Bound() + hooks.LockBound()
	return reads + saverhost.HistoryCeiling + hooks.LockBound() + mark + saverhost.KillCeiling + commitlock.Bound()
}
