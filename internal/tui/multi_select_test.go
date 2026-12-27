package tui

import (
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

var pressM = tea.KeyPressMsg{Code: 'm', Text: "m"}

func sessionRowIndices(items []list.Item) []int {
	var idxs []int
	for i, it := range items {
		if _, ok := it.(SessionItem); ok {
			idxs = append(idxs, i)
		}
	}
	return idxs
}

func TestMultiSelectEnterMode(t *testing.T) {
	m := NewModelWithSessions([]Session{
		{Name: "alpha"},
		{Name: "bravo"},
	})

	if m.MultiSelectActive() {
		t.Fatalf("precondition: a fresh model must not be in multi-select mode")
	}

	m = pressSession(t, m, pressM)

	if !m.MultiSelectActive() {
		t.Errorf("m from the normal list must enter multi-select mode")
	}
	if got := m.SelectedSessionCount(); got != 1 {
		t.Errorf("entering multi-select must mark the highlighted row; count = %d, want 1", got)
	}
	if !m.IsSessionSelected("alpha") {
		t.Errorf("entering multi-select must mark the highlighted session alpha")
	}
}

func TestMultiSelectToggleIdempotent(t *testing.T) {
	m := NewModelWithSessions([]Session{
		{Name: "alpha"},
		{Name: "bravo"},
	})

	m = pressSession(t, m, pressM)
	if !m.IsSessionSelected("alpha") || m.SelectedSessionCount() != 1 {
		t.Errorf("entering must mark the highlighted alpha; count = %d, want 1", m.SelectedSessionCount())
	}

	m = pressSession(t, m, pressM)
	if m.IsSessionSelected("alpha") {
		t.Errorf("second m must unmark alpha (double-m returns to zero selected)")
	}
	if got := m.SelectedSessionCount(); got != 0 {
		t.Errorf("count after unmarking = %d, want 0", got)
	}

	m = pressSession(t, m, pressM)
	if !m.IsSessionSelected("alpha") {
		t.Errorf("third m must re-mark alpha (idempotent toggle pair)")
	}
	if got := m.SelectedSessionCount(); got != 1 {
		t.Errorf("count after re-marking = %d, want 1", got)
	}
}

func TestMultiSelectInAGroupedListTogglesTheSession(t *testing.T) {
	dir := t.TempDir()
	projects := []project.Project{{Path: dir, Name: "Portal", Group: "work"}}
	m := newRebuildTestModel(t, prefs.ModeByGroup, []Session{{Name: "portal-abc", Dir: dir}}, projects)
	m.rebuildSessionList()

	rows := sessionRowIndices(m.sessionList.Items())
	if len(rows) != 1 {
		t.Fatalf("a session has %d rows by group, want 1", len(rows))
	}
	m.sessionList.Select(rows[0])
	if m = pressSession(t, m, pressM); !m.IsSessionSelected("portal-abc") {
		t.Error("m on a session's row must mark it")
	}
	if m = pressSession(t, m, pressM); m.SelectedSessionCount() != 0 {
		t.Errorf("%d marked after a second m, want none", m.SelectedSessionCount())
	}
}

func TestMultiSelectHeaderRowNoop(t *testing.T) {
	dir := t.TempDir()
	projects := []project.Project{{Path: dir, Name: "Portal", Group: "work"}}
	sessions := []Session{{Name: "portal-abc", Dir: dir}}

	m := newRebuildTestModel(t, prefs.ModeByGroup, sessions, projects)
	m.rebuildSessionList()

	m.sessionList.Select(0)
	if _, isHeader := m.sessionList.SelectedItem().(HeadingItem); !isHeader {
		t.Fatalf("precondition: index 0 must be a HeadingItem")
	}

	m = pressSession(t, m, pressM)

	if !m.MultiSelectActive() {
		t.Errorf("m on a HeadingItem must still enter multi-select mode")
	}
	if got := m.SelectedSessionCount(); got != 0 {
		t.Errorf("entering on a HeadingItem must mark nothing; count = %d, want 0", got)
	}

	m = pressSession(t, m, pressM)

	if got := m.SelectedSessionCount(); got != 0 {
		t.Errorf("m on a HeadingItem must be a no-op; count = %d, want 0", got)
	}
	if !m.MultiSelectActive() {
		t.Errorf("m on a HeadingItem must not leave multi-select mode")
	}
}

func TestMultiSelectEscExitsAndClears(t *testing.T) {
	m := NewModelWithSessions([]Session{
		{Name: "alpha"},
		{Name: "bravo"},
	})

	m = pressSession(t, m, pressM)
	if m.SelectedSessionCount() != 1 {
		t.Fatalf("precondition: expected one marked session before Esc")
	}

	updated, _ := m.updateSessionList(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = updated.(Model)

	if m.MultiSelectActive() {
		t.Errorf("Esc must exit multi-select mode")
	}
	if got := m.SelectedSessionCount(); got != 0 {
		t.Errorf("Esc must clear the whole selection set; count = %d, want 0", got)
	}
}

func TestMultiSelectUppercaseMNoop(t *testing.T) {
	pressUpperM := tea.KeyPressMsg{Code: 'M', Text: "M"}

	t.Run("M does not enter the mode from the normal list", func(t *testing.T) {
		m := NewModelWithSessions([]Session{{Name: "alpha"}})
		m = pressSession(t, m, pressUpperM)
		if m.MultiSelectActive() {
			t.Errorf("uppercase M must NOT enter multi-select mode")
		}
	})

	t.Run("M does not toggle a mark while in the mode", func(t *testing.T) {
		m := NewModelWithSessions([]Session{{Name: "alpha"}})
		m = pressSession(t, m, pressM)
		before := m.SelectedSessionCount()
		m = pressSession(t, m, pressUpperM)
		if got := m.SelectedSessionCount(); got != before {
			t.Errorf("uppercase M must NOT toggle a mark; count = %d, want %d (unchanged)", got, before)
		}
	})
}
