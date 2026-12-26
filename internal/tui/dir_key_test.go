package tui

import (
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/project"
)

// Deps.DirKey reduces both sides of a session-to-project match: the paths the
// projects are stored at and the directories the sessions record. Paths no
// disk resolution could join group together under a key that joins them, so
// nothing reached CanonicalDirKey.
func TestBuild_MatchesSessionsToProjectsByDirKey(t *testing.T) {
	m := placedBy(t, filepath.Base)
	next, cmd := m.Update(SessionsMsg{Sessions: []Session{{Name: "kiln-a", Dir: "/nowhere/recorded/kiln"}}})
	m = listedAs(t, next.(Model), cmd())
	next, cmd = m.Update(ProjectsLoadedMsg{Projects: []project.Project{{Path: "/nowhere/stored/kiln", Name: "kiln", Group: "works"}}})
	m = listedAs(t, next.(Model), cmd())

	rows := sessionsAmong(m.sessionList.Items())
	if len(rows) != 1 {
		t.Fatalf("len(rows) = %d, want 1", len(rows))
	}
	if got := rows[0].Place; got != (Place{Group: "works", Project: "kiln"}) {
		t.Errorf("the row is in %q, want works/kiln, matched through DirKey", got)
	}
}
