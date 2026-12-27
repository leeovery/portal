// Package foreground says what has a session's terminal: a program, by its own
// name, or the session's shell at its prompt. The backend reads it, the session
// index keeps it and every surface shows it, none of which may import another
// for it.
package foreground

import (
	"path"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/printable"
)

// State is what has a session's terminal. The zero State is not known, and no
// State has both a Program and a Prompt.
type State struct {
	// Program is the name of the program there, and PID and Started its process,
	// which tell whether it runs still.
	Program string    `json:"program,omitempty"`
	PID     int       `json:"pid,omitempty"`
	Started time.Time `json:"started,omitzero"`
	// Prompt is a shell there, running nothing.
	Prompt bool `json:"prompt,omitempty"`
}

// AtPrompt is a shell at its prompt.
func AtPrompt() State { return State{Prompt: true} }

// Running is the program exec'd with argv, the process pid started at started:
// not known for one that names nothing. Started is kept in UTC, so a State read
// back from a file is == to the one written.
func Running(argv []string, pid int, started time.Time) State {
	if len(argv) == 0 {
		return State{}
	}
	name := nameIn(argv[0])
	if name == "" {
		return State{}
	}
	return State{Program: name, PID: pid, Started: started.UTC().Round(0)}
}

const (
	// longestName is the most bytes a file's name has on macOS, so nothing longer
	// is a program's, whatever it wrote there.
	longestName = 255
	// ownName is Portal's own program, which a session runs only to wait for its
	// terminal, to be brought back, or for the picker.
	ownName = "portal"
)

// nameIn is the program argv0 names, by the last part of its first word: a
// program may write its whole command over argv[0], and what follows the name
// may hold a secret. The dash of a login shell isn't the name's, nor the colon a
// daemon puts between its name and what it is doing. It is empty for one that
// can't be shown, and for Portal's own.
func nameIn(argv0 string) string {
	words := strings.Fields(argv0)
	if len(words) == 0 {
		return ""
	}
	name := path.Base(strings.TrimSuffix(strings.TrimPrefix(words[0], "-"), ":"))
	switch {
	case name == ".", name == "/", name == ownName, len(name) > longestName, !printable.Text(name):
		return ""
	}
	return name
}
