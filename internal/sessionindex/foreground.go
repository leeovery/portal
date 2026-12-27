package sessionindex

import (
	"log/slog"
	"time"

	"github.com/leeovery/portal/internal/foreground"
)

// Foreground is what the saver last found with the terminal of an entry's
// session, the zero State where that isn't known. A program there may have gone
// since, and the session's own shell be at its prompt.
type Foreground struct {
	foreground.State
	// CreatedAt and SessionPID are the creation it was found in, the entry's own
	// then. The index sets them.
	CreatedAt  time.Time `json:"created_at,omitzero"`
	SessionPID int       `json:"session_pid,omitempty"`

	kept kept
}

// Having is the entry with has recorded as found with its session's terminal,
// unchanged where it does already.
func (e Entry) Having(has foreground.State) Entry {
	switch has {
	case e.Foreground.State:
	case foreground.State{}:
		e.Foreground = Foreground{}
	default:
		e.Foreground = Foreground{State: has, CreatedAt: e.CreatedAt, SessionPID: e.PID}
	}
	return e
}

// RecordForeground records has as found with the session's terminal. It changes
// only an entry the session has, and none for another process of the program
// recorded: a loop's command is a new one each time, and written at each poll
// would have every open list read again for nothing new. It logs at DEBUG, less
// the program's name: a program may write what it likes there.
func (idx *Index) RecordForeground(name string, has foreground.State) {
	i := idx.indexOf(name)
	if i < 0 || has.Program != "" && has.Program == idx.sessions[i].Foreground.Program || idx.sessions[i].Having(has) == idx.sessions[i] {
		return
	}
	idx.sessions[i] = idx.sessions[i].Having(has)
	detail := "nothing tells what has its terminal"
	switch {
	case has.Prompt:
		detail = "it is at its prompt"
	case has.Program != "":
		detail = "a program has its terminal"
	}
	idx.changes = append(idx.changes, change{op: "record-foreground", session: name, detail: detail, level: slog.LevelDebug})
}

// forgetForeground forgets what is recorded of another creation than its entry's. A
// Portal of 2.0 or 2.1, still running in a terminal, makes a session again and
// carries that along as a member it doesn't know.
func (idx *Index) forgetForeground() {
	for i, e := range idx.sessions {
		found := e.Foreground
		if found.State != (foreground.State{}) && !e.RecordsCreationOf(Entry{CreatedAt: found.CreatedAt, PID: found.SessionPID}) {
			idx.sessions[i].Foreground = Foreground{}
		}
	}
}
