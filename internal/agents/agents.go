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

// names is each mark as the states file spells it.
var names = [...]string{Shell: "shell", Idle: "idle", Working: "working", Finished: "finished", Asking: "asking"}

func (m Mark) String() string {
	if int(m) < len(names) {
		return names[m]
	}
	return fmt.Sprintf("Mark(%d)", uint8(m))
}

func (m Mark) MarshalText() ([]byte, error) { return []byte(m.String()), nil }

// UnmarshalText refuses a mark this Portal doesn't know.
func (m *Mark) UnmarshalText(text []byte) error {
	for known, name := range names {
		if string(text) == name {
			*m = Mark(known)
			return nil
		}
	}
	return fmt.Errorf("%q is no state of an agent", text)
}

// Doing is what a session's agent is doing, and since when, zero with no agent.
type Doing struct {
	Mark  Mark      `json:"state"`
	Since time.Time `json:"since"`
}

// Told is what a session's reports tell of its agent, in the two parts that end
// apart: what its program is doing, which goes with the program, and that it
// finished, which stays until somebody looks. The zero Told is no agent.
type Told struct {
	// Doing is Asking, Working or Idle, zero for none of them.
	Doing Doing
	// Finished is when the last of what it finished was done, zero with nothing.
	Finished time.Time
	// Root is set when the program has reported for itself, not its parts alone.
	Root bool
}

// marks is the mark each reported state gives, but for Done, which is no part of
// what a program is doing.
var marks = [...]Mark{
	programstatus.Idle: Idle, programstatus.Working: Working,
	programstatus.Blocked: Asking, programstatus.Error: Asking, programstatus.Clear: Shell,
}

// Tell is what a session's reports tell, whoever has reported in it: one blocked
// anywhere asks, since it waits on the user whatever goes on around it; then the
// root record, the program's own, speaks for it; and with none, the record that
// presses the most. Recalled is what was told of the same program before any of
// them, by reports that are lost, zero for nothing.
func Tell(recalled Told, reported *programstatus.Records) Told {
	told := recalled
	root, speaks := reported.Root()
	told.Root = recalled.Root || speaks
	for held := range reported.All() {
		if !told.Root || held == root || held.State == programstatus.Blocked {
			told = told.with(tell(held))
		}
	}
	return told
}

func tell(held programstatus.Held) Told {
	if held.State == programstatus.Done {
		return Told{Finished: held.Since}
	}
	return Told{Doing: Doing{Mark: marks[held.State], Since: held.Since}}
}

// with is t with what u tells of too: what presses the most, for as long as
// either has said it, and the last finish of the two.
func (t Told) with(u Told) Told {
	if u.Doing.Mark > t.Doing.Mark || u.Doing.Mark == t.Doing.Mark && u.Doing.Since.Before(t.Doing.Since) {
		t.Doing = u.Doing
	}
	if u.Finished.After(t.Finished) {
		t.Finished = u.Finished
	}
	return t
}

// Since is when what t tells of came to be in state, zero when it isn't in it.
func (t Told) Since(state programstatus.State) time.Time {
	switch {
	case state == programstatus.Done:
		return t.Finished
	case marks[state] == t.Doing.Mark:
		return t.Doing.Since
	}
	return time.Time{}
}
