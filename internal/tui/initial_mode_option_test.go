package tui

import (
	"testing"

	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

type fakeLister struct{}

func (fakeLister) ListSessions() ([]Session, error) { return nil, nil }

func TestWithInitialMode(t *testing.T) {
	t.Run("sets the mode field on construction", func(t *testing.T) {
		m := New(fakeLister{}, WithInitialMode(prefs.ModeByGroup))
		if m.sessionListMode != prefs.ModeByGroup {
			t.Errorf("sessionListMode = %v, want ModeByGroup", m.sessionListMode)
		}
	})

	t.Run("is by state when the option is omitted", func(t *testing.T) {
		m := New(fakeLister{})
		if m.sessionListMode != prefs.ModeByState {
			t.Errorf("sessionListMode = %v, want ModeByState", m.sessionListMode)
		}
	})

	t.Run("groups the first SessionsMsg ingestion by the injected mode", func(t *testing.T) {
		dir := t.TempDir()
		projects := []project.Project{{Path: dir, Name: "Portal", Group: "work"}}
		sessions := []Session{{Name: "portal-abc", Dir: dir}}

		m := New(fakeLister{}, WithInitialMode(prefs.ModeByGroup))
		m.setProjects(projects)
		m.applySessionListSize()

		updated, _ := m.Update(SessionsMsg{Sessions: sessions})
		mm := updated.(Model)
		rows := sessionsAmong(mm.sessionList.Items())
		if len(rows) != 1 {
			t.Fatalf("len(rows) = %d, want 1", len(rows))
		}
		if got := rows[0].Place.Group; got != "work" {
			t.Errorf("the row is in %q, want %q", got, "work")
		}
	})
}
