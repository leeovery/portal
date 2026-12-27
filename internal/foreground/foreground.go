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

// Running is the program called name, the process pid started at started: not
// known for one with no name. Started is kept in UTC, so a State read back from
// a file is == to the one written.
func Running(name string, pid int, started time.Time) State {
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

// Program is the name of the program exec'd from the file at execPath with
// argv, by argv[0] alone, empty for one that can't be shown.
//
// A program may write its whole command over argv[0], and what follows the name
// may hold a secret, so it is only the last part of the first word, less the
// colon a daemon puts between its name and what it is doing. A path may have a
// space in it too, so argv[0] is taken whole where the file has the name it ends
// in, and a path that doesn't agree with the file so gives way to the file's
// name: only the disk could tell it from a title, and one that has gone away
// holds up whoever asks.
func Program(execPath string, argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	argv0, file := strings.TrimPrefix(argv[0], "-"), path.Base(execPath)
	words := strings.Fields(argv0)
	switch {
	case len(words) == 0:
		return ""
	case path.Base(argv0) == file, len(words) > 1 && strings.Contains(words[0], "/"):
		return shown(file)
	}
	return shown(strings.TrimSuffix(path.Base(words[0]), ":"))
}

// Own reports whether argv is of a command of Portal's own that a session waits or is
// brought back under, which has nothing of the user's in it. Portal itself, its picker
// say, is a program like any other.
func Own(argv []string) bool {
	return len(argv) > 1 && path.Base(argv[0]) == ownName && argv[1] == "state"
}

// shown is name where it can be shown as a program's: empty for one that can't,
// and for Portal's own.
func shown(name string) string {
	switch {
	case name == ".", name == "/", name == ownName, len(name) > longestName, !printable.Text(name):
		return ""
	}
	return name
}
