package saver

import (
	"time"

	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/state"
)

// looks settles what each session ran from what the polls find with its
// terminal, one look at a time. A live row goes by the last look, and one asleep
// by what has settled, since the last look before a stop may be of anything: the
// shell a shutdown leaves as it ends the program first, or a helper that shell
// runs before it draws its prompt.
type looks struct {
	// after is dropAfter but in a test.
	after time.Duration
	// missing is since when the program settled in each session has been, as of the
	// last poll, and next as of the one under way. One a poll doesn't find starts
	// afresh.
	missing, next map[string]time.Time
}

func newLooks() *looks {
	return &looks{after: state.SandboxDuration(DropAfterEnv, dropAfter), next: map[string]time.Time{}}
}

// settle is what to record of the session name as found last and settled, where
// a look at now finds has at its terminal, and was and settled are recorded.
//
// A program settles once two looks running find it, and one settled gives way to
// whatever is there once it has been missing for as long as a drop waits. A
// program goes by its name, and one of the name found last is never recorded
// again: a loop's command is a new process each time, and written at each poll
// would have every open list read again for nothing new.
func (l *looks) settle(name string, was, settled, has foreground.State, now time.Time) (foreground.State, foreground.State) {
	if has.Program != "" && has.Program == was.Program {
		return was, was
	}
	if has.Program == settled.Program {
		if has.Program == "" {
			settled = has
		}
		return has, settled
	}
	since, missed := l.missing[name]
	if !missed {
		since = now
	}
	l.next[name] = since
	if now.Sub(since) >= l.after {
		settled = has
	}
	return has, settled
}

// landed ends the poll under way.
func (l *looks) landed() { l.missing, l.next = l.next, map[string]time.Time{} }
