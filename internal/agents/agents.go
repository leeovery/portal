// Package agents says what the agent in each session is doing, and since when,
// from the programs' own reports of it (programstatus): the mark each session
// has, the file the daemon keeps them in, and what of that file still holds.
// Every reader judges by it, so no two of them can show a session differently.
package agents

import (
	"fmt"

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

// MarkOf is the mark a session's reports give it, whoever else has reported in
// it: one blocked anywhere asks, since it waits on the user whatever goes on
// around it; then the root record, the program's own, speaks for it; and with
// none, the record that presses the most.
func MarkOf(reported *programstatus.Records) Mark {
	if reported.Holds(programstatus.Blocked) {
		return Asking
	}
	if root, ok := reported.Root(); ok {
		return marks[root]
	}
	most := Shell
	for state, mark := range marks {
		if reported.Holds(programstatus.State(state)) {
			most = max(most, mark)
		}
	}
	return most
}

// marks is the mark each reported state gives.
var marks = [...]Mark{
	programstatus.Idle: Idle, programstatus.Working: Working, programstatus.Done: Finished,
	programstatus.Blocked: Asking, programstatus.Error: Asking,
}
