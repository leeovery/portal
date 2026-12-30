package snooze

import (
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/commitlock"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/saverhost"
)

// LockWait is how long a snooze waits for its session's take lock. An open
// holds it for a moment, until its attach leads the session; past this the open
// is stuck, or another snooze is, and the session is best left alone.
const LockWait = 5 * time.Second

// AnswerWait is how long a snooze asks again of a session that doesn't answer,
// which may be on its way out, and answerPoll spaces the asks. The last begins
// within the wait and may run to its own ceiling past it.
const (
	AnswerWait = 2 * time.Second
	answerPoll = 50 * time.Millisecond
)

// RefuseWait bounds a Refuse, which looks at what the session runs.
const RefuseWait = time.Second

// Hold bounds how long a snooze or a kill holds its session's take lock, each
// backend call at its ceiling and each lock's wait at its bound: its read of the
// session, and a kill's second; what Refuse looks at; its capture; the resume command read, judged by
// another read of it and of the session, and removed; the directory to reopen in,
// found by the same two reads and one of the processes; the mark's write, with
// what a kill's drops forgotten under it, two waits on the resume commands; the
// kill; the reads after one that failed, or in their place those of a session with
// no entry to mark; the write that settles the mark, or moves the entry; and a
// kill's reads and second write where that entry was claimed since the mark.
func Hold() time.Duration {
	left := 3*hooks.LockBound() + saverhost.ReadCeiling
	workDir := hooks.LockBound() + 2*saverhost.ReadCeiling
	mark := commitlock.Bound() + 2*hooks.LockBound()
	settled := AnswerWait + saverhost.ReadCeiling + commitlock.Bound()
	return 2*saverhost.ReadCeiling + backend.RecheckAfter + RefuseWait + saverhost.HistoryCeiling + left + workDir + mark +
		saverhost.KillCeiling + 2*settled
}
