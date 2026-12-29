// Package agents says what the agent in each session is doing, and since when,
// from the programs' own reports of it (programstatus): the mark each session
// has, the file the daemon keeps them in, and what of that file still holds.
// With no agent heard, it says what the session shows as from what has its
// terminal (foreground). Every reader judges by it, so no two of them can show a
// session differently.
package agents

import (
	"fmt"
	"time"

	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/programstatus"
)

// Mark is what a session shows as: what its agent is doing, or with none heard
// what has its terminal. Of an agent known by its parts alone, the highest mark
// among them is what it shows: an agent with anything still running is at work.
type Mark uint8

const (
	// Shell is no agent, as far as any has said.
	Shell Mark = iota
	// Unheard is a program that reports nothing, or that nothing has been heard
	// from.
	Unheard
	// Idle is an agent at rest: it has done nothing since it started, or was
	// interrupted.
	Idle
	// Waiting is an agent that has ended its turn: it waits for the user's reply,
	// read or not.
	Waiting
	// Working is an agent at work.
	Working
	// Asking is an agent that can't go on without the user: blocked, whatever
	// for, or stopped by an error.
	Asking
)

// names is each mark as a reader is told it.
var names = [...]string{Shell: "shell", Unheard: "running", Idle: "idle", Working: "working", Waiting: "waiting", Asking: "asking"}

func (m Mark) String() string {
	if int(m) < len(names) {
		return names[m]
	}
	return fmt.Sprintf("Mark(%d)", uint8(m))
}

// marks is the mark each reported state gives.
var marks = [...]Mark{
	programstatus.Idle: Idle, programstatus.Working: Working, programstatus.Done: Waiting,
	programstatus.Blocked: Asking, programstatus.Error: Asking, programstatus.Clear: Shell,
}

// Doing is what a session's agent is doing, and since when, zero with no agent.
// Of Shows, it is what the session shows as.
type Doing struct {
	Mark  Mark
	Since time.Time
	// Program is the name of an Unheard program.
	Program string
}

// or is what d and other come to: the higher mark, begun with the first of
// it while it goes on, and with the last once it is over.
func (d Doing) or(other Doing) Doing {
	if other.Mark > d.Mark || other.Mark == d.Mark && other.Since.After(d.Since) == d.atRest() {
		return other
	}
	return d
}

func (d Doing) atRest() bool { return d.Mark == Waiting || d.Mark == Idle }

// Work is what ending a session would cut short, as far as can be told: the one
// rule of whether a snooze asks first, for every caller. It is asked apart from
// Doing, whose one mark can hide it: an agent that asks may have a part still
// working. Its == tells any two apart.
type Work struct {
	kind workKind
	// Program is the name of the program a Runs is of, and Suspended that it is
	// stopped at a prompt.
	Program   string
	Suspended bool
}

type workKind uint8

const (
	untoldWork workKind = iota
	noWork
	atWork
	runsProgram
	runsUntold
)

var (
	// WorkUntold, the zero Work, is that nothing can say whether an agent works. A
	// caller treats it as it would work.
	WorkUntold = Work{}
	// NotAtWork is nothing to cut short: a shell at its prompt, or an agent that
	// has said it is at rest, with nothing else there. No other Work is to be ended
	// unasked.
	NotAtWork = Work{kind: noWork}
	// AtWork is an agent still running that says it works, or that a part of it
	// does.
	AtWork = Work{kind: atWork}
	// RunsUntold is that nothing can say what runs there.
	RunsUntold = Work{kind: runsUntold}
)

// Runs is the program job there, of which no agent has said that it is at rest.
func Runs(job foreground.Job) Work {
	if job.Name == "" {
		return RunsUntold
	}
	return Work{kind: runsProgram, Program: job.Name, Suspended: job.Suspended}
}
