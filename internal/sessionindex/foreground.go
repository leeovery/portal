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
	// Settled is what the session ran, once enough looks have found it. A live
	// session shows State, and one that has ended Settled.
	Settled foreground.State `json:"settled,omitzero"`
	// CreatedAt and SessionPID are the creation it was found in, the entry's own
	// then. The index sets them.
	CreatedAt  time.Time `json:"created_at,omitzero"`
	SessionPID int       `json:"session_pid,omitempty"`

	kept kept
}

// Having is the entry with has recorded as found with its session's terminal, and
// settled.
func (e Entry) Having(has foreground.State) Entry { return e.having(has, has) }

// having is the entry recording last and settled, unchanged where it does.
func (e Entry) having(last, settled foreground.State) Entry {
	none := foreground.State{}
	switch {
	case last == e.Foreground.State && settled == e.Foreground.Settled:
	case last == none && settled == none:
		e.Foreground = Foreground{}
	default:
		e.Foreground = Foreground{State: last, Settled: settled, CreatedAt: e.CreatedAt, SessionPID: e.PID}
	}
	return e
}

// RecordForeground records last as found with the session's terminal, and settled
// as what has settled there. It changes only an entry the session has, and logs
// at DEBUG. The program's name isn't logged: a program may write what it likes
// there.
func (idx *Index) RecordForeground(name string, last, settled foreground.State) {
	i := idx.indexOf(name)
	if i < 0 || idx.sessions[i].having(last, settled) == idx.sessions[i] {
		return
	}
	idx.sessions[i] = idx.sessions[i].having(last, settled)
	detail := "nothing tells what has its terminal"
	switch {
	case last.Prompt:
		detail = "it is at its prompt"
	case last.Program != "":
		detail = "a program has its terminal"
	}
	if last != settled {
		detail += ", yet to settle"
	}
	idx.changes = append(idx.changes, change{op: "record-foreground", session: name, detail: detail, level: slog.LevelDebug})
}

// forgetForeground is forgetRemade for what had a session's terminal, which an
// older Portal carries along too.
func (idx *Index) forgetForeground() {
	for i, e := range idx.sessions {
		found, none := e.Foreground, foreground.State{}
		if (found.State != none || found.Settled != none) && !e.RecordsCreationOf(Entry{CreatedAt: found.CreatedAt, PID: found.SessionPID}) {
			idx.sessions[i].Foreground = Foreground{}
		}
	}
}
