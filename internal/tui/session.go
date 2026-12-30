package tui

import (
	"cmp"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/sessionindex"
)

// KilledFor is how long a killed session is kept, for its user to open again.
const KilledFor = sessionindex.KilledFor

// Session is one picker row's session, in Portal's terms rather than any
// backend's. Name is the session's identity: selection, attach, kill and every
// set the picker keys rows by use it. Label is what the row shows.
type Session struct {
	Name string
	// Label is the user's text for the session; empty shows the name.
	Label string
	// Dir is the session's recorded directory, empty when none is recorded.
	Dir string
	// Project is the directory of the project the session belongs to, which
	// grouping goes by: Dir's repository, a worktree's being the one it was
	// made from. Empty when none is recorded, when Dir stands for it.
	Project string
	// Cwd is the session's working directory as its backend reports it, or last
	// did, empty when unknown. It stands in for a missing Dir — grouping derives its
	// project, list --long prints it — and is never searched.
	Cwd string
	// Created and PID, when it was made and the process it runs, tell the session
	// from another made since under its name: zero when unknown, as they are of
	// one asleep.
	Created time.Time
	PID     int
	// Attached is whether a terminal is on the session.
	Attached bool
	// Doing is what the session's agent is doing, or with none what has its
	// terminal, and since when the session has been in the state its row shows. A
	// snooze puts it in another, and a restart doesn't.
	Doing agents.Doing
	// Foreground is what was last found with the terminal of a session that runs,
	// not known where nothing has looked. Doing goes by it where no agent is heard.
	Foreground foreground.State
	// Asleep marks a saved session that isn't running, which is brought back
	// as it is opened.
	Asleep bool
	// Snoozed is whether a snooze put one asleep to sleep.
	Snoozed bool
	// Killed is when a kill ended it, zero when none did. One killed is neither running nor asleep:
	// it is kept for a week, for its user to open.
	Killed time.Time
	// NotAnswering marks a session that is listed but did not answer. It shows what
	// was last recorded under its name, and neither its Created nor its PID is known.
	NotAnswering bool
}

// same reports whether o shows as s does, and is the same session. A program
// there under the same name is the same, whatever its process: a script's or a
// loop's commands come and go, and a reader asks after either as well.
func (s Session) same(o Session) bool {
	if !s.Created.Equal(o.Created) || !s.Doing.Since.Equal(o.Doing.Since) {
		return false
	}
	if s.Foreground.Program != "" && s.Foreground.Program == o.Foreground.Program {
		o.Foreground = s.Foreground
	}
	o.Created, o.Doing.Since = s.Created, s.Doing.Since
	return s == o
}

// DisplayName is the text the session's row shows.
func (s Session) DisplayName() string {
	if s.Label != "" {
		return s.Label
	}
	return s.Name
}

// compareShown orders sessions by the text their rows show, then by name, so
// a labelled session sits where its text says and the order is stable. Case is told
// only between two that are otherwise the same.
func compareShown(a, b Session) int {
	return cmp.Or(
		cmp.Compare(strings.ToLower(a.DisplayName()), strings.ToLower(b.DisplayName())),
		cmp.Compare(a.DisplayName(), b.DisplayName()), cmp.Compare(a.Name, b.Name),
	)
}
