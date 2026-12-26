// Package agents says what the agent in each session is doing, and since when,
// from the programs' own reports of it (programstatus): the mark each session
// has, the file the daemon keeps them in, and what of that file still holds.
// Every reader judges by it, so no two of them can show a session differently.
package agents

import (
	"fmt"
	"time"

	"github.com/leeovery/portal/internal/programstatus"
)

// Mark is what a session's agent is doing, in rising order of how much it
// presses for the user.
type Mark uint8

const (
	// Shell is no agent, as far as any has said.
	Shell Mark = iota
	// Idle is an agent at rest: with nothing to do, or done and looked at since.
	Idle
	// Working is an agent at work.
	Working
	// Finished is an agent done, its session not looked at since.
	Finished
	// Asking is an agent that can't go on without the user: blocked, whatever
	// for, or stopped by an error.
	Asking
)

// names is each mark as a reader is told it.
var names = [...]string{Shell: "shell", Idle: "idle", Working: "working", Finished: "finished", Asking: "asking"}

func (m Mark) String() string {
	if int(m) < len(names) {
		return names[m]
	}
	return fmt.Sprintf("Mark(%d)", uint8(m))
}

// marks is the mark each reported state gives, a done one until it is looked at.
var marks = [...]Mark{
	programstatus.Idle: Idle, programstatus.Working: Working, programstatus.Done: Finished,
	programstatus.Blocked: Asking, programstatus.Error: Asking, programstatus.Clear: Shell,
}

// Doing is what a session's agent is doing, and since when, zero with no agent.
type Doing struct {
	Mark  Mark
	Since time.Time
}

// or is what d and other come to: what presses the most, begun with the first of
// it while it goes on, and with the last once it is over.
func (d Doing) or(other Doing) Doing {
	over := d.Mark == Finished || d.Mark == Idle
	if other.Mark > d.Mark || other.Mark == d.Mark && other.Since.After(d.Since) == over {
		return other
	}
	return d
}

// Work is whether anything of a session's agent is at work, which ending the
// session would cut short. It is asked apart from Doing, whose one mark can hide
// it: an agent that asks may have a part still working.
type Work uint8

const (
	// WorkUntold is that nothing can say. A caller treats it as it would work.
	WorkUntold Work = iota
	// NotAtWork is an agent idle, done, or that can't go on without the user, or
	// none.
	NotAtWork
	// AtWork is a program still running that says it works, or that a part of it
	// does.
	AtWork
)
