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
	// last is what the last poll left of each session it found, and next what the
	// one under way does. One a poll doesn't find starts afresh.
	last, next map[string]look
}

// look is what one poll leaves for the next.
type look struct {
	// ended is when the first of the polls running to find the session without
	// what had settled did, zero for none.
	ended time.Time
	// has is what was found, and another reports whether the poll before found a
	// different process, or none.
	has     foreground.State
	another bool
}

func newLooks() *looks {
	return &looks{after: state.SandboxDuration(DropAfterEnv, dropAfter), next: map[string]look{}}
}

// settle is what to record of the session name, found at now with has at its
// terminal, where last and settled are recorded.
//
// What has begun there settles once two looks running find it, under one name: a
// loop's command is a new process each time. What has ended, leaving a prompt or
// a script without the agent it ran, does once every look has found it so for as
// long as a drop waits.
//
// The prompt of the session's own shell isn't recorded over a program until then:
// whoever reads the row of a program that has gone asks that shell itself, and a
// look that falls between two of a loop's commands finds it at one. own says it
// is that one, and not of a shell started in the session.
func (l *looks) settle(name string, last, settled, has foreground.State, own bool, now time.Time) (foreground.State, foreground.State) {
	before, looked := l.last[name]
	found := look{has: has, another: has.Process() != before.has.Process()}
	if !before.ended.IsZero() && has.Prompt || endedIn(last, has) || endedIn(settled, has) {
		if found.ended = before.ended; found.ended.IsZero() {
			found.ended = now
		}
	}
	l.next[name] = found
	switch {
	case !found.ended.IsZero() && now.Sub(found.ended) < l.after:
		if own && last.Program != "" {
			return last, settled
		}
		return has, settled
	case loops(last, settled, has) && before.another && found.another:
		return last, settled
	case has.Prompt || looked && has.Program == before.has.Program && !before.has.Prompt:
		return has, has
	}
	return has, settled
}

// endedIn reports whether has is what is left of was: a prompt where a program
// was, or that program without the one that reported there.
func endedIn(was, has foreground.State) bool {
	if has.Prompt {
		return was.Program != ""
	}
	return has.Program != "" && has.Process() == was.Process() && was.Reporter != foreground.Process{} && has.Reporter == foreground.Process{}
}

// loops reports whether has is another process of the program recorded, which
// nothing asks after: written at each poll, a loop's commands would have every
// open list read again for nothing new. A reader that finds the one recorded gone
// asks the session's own shell, as it does of any between two polls.
func loops(last, settled, has foreground.State) bool {
	none := foreground.Process{}
	silent := has.Reporter == none && last.Reporter == none && settled.Reporter == none
	return silent && has.Program != "" && has.Program == last.Program && has.Program == settled.Program
}

// landed ends the poll under way.
func (l *looks) landed() { l.last, l.next = l.next, map[string]look{} }
