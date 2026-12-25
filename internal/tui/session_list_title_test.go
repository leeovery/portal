package tui

import (
	"testing"

	"github.com/leeovery/portal/internal/prefs"
)

func TestSessionListTitleForMode(t *testing.T) {
	cases := []struct {
		name           string
		mode           prefs.SessionListMode
		currentSession string
		want           string
	}{
		{
			name: "Flat outside a session",
			mode: prefs.ModeFlat,
			want: "Sessions",
		},
		{
			name: "By Project outside a session",
			mode: prefs.ModeByProject,
			want: "Sessions — by project",
		},
		{
			name: "By Group outside a session",
			mode: prefs.ModeByGroup,
			want: "Sessions — by group",
		},
		{
			name:           "Flat inside a session preserves current decoration",
			mode:           prefs.ModeFlat,
			currentSession: "foo",
			want:           "Sessions (current: foo)",
		},
		{
			name:           "By Group inside a session composes mode suffix and current decoration",
			mode:           prefs.ModeByGroup,
			currentSession: "foo",
			want:           "Sessions — by group (current: foo)",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := sessionListTitleForMode(c.mode, c.currentSession, 0)
			if got != c.want {
				t.Errorf("sessionListTitleForMode(%v, %q, 0) = %q, want %q",
					c.mode, c.currentSession, got, c.want)
			}
		})
	}
}

func TestSessionListTitleModeAware(t *testing.T) {
	t.Run("shows Sessions for Flat mode", func(t *testing.T) {
		m := newRebuildTestModel(t, prefs.ModeFlat, nil, nil)
		m.rebuildSessionList()
		if got := m.SessionListTitle(); got != "Sessions" {
			t.Errorf("SessionListTitle() = %q, want %q", got, "Sessions")
		}
	})

	t.Run("shows by project title for By Project mode", func(t *testing.T) {
		m := newRebuildTestModel(t, prefs.ModeByProject, nil, nil)
		m.rebuildSessionList()
		if got := m.SessionListTitle(); got != "Sessions — by project" {
			t.Errorf("SessionListTitle() = %q, want %q", got, "Sessions — by project")
		}
	})

	t.Run("shows by group title for By Group mode", func(t *testing.T) {
		m := newRebuildTestModel(t, prefs.ModeByGroup, nil, nil)
		m.rebuildSessionList()
		if got := m.SessionListTitle(); got != "Sessions — by group" {
			t.Errorf("SessionListTitle() = %q, want %q", got, "Sessions — by group")
		}
	})

	t.Run("updates the title on a mode change", func(t *testing.T) {
		persister := &fakeModePersister{}
		m := newSwitchViewTestModel(t, prefs.ModeFlat, persister, nil, nil)
		if got := m.SessionListTitle(); got != "Sessions" {
			t.Fatalf("pre-toggle SessionListTitle() = %q, want %q", got, "Sessions")
		}

		updated, _ := m.Update(keyS)
		if got := updated.(Model).SessionListTitle(); got != "Sessions — by project" {
			t.Errorf("post-toggle SessionListTitle() = %q, want %q", got, "Sessions — by project")
		}
	})

	t.Run("updates the title on a SessionsMsg refresh", func(t *testing.T) {
		m := newRebuildTestModel(t, prefs.ModeByGroup, nil, nil)
		m.rebuildSessionList()

		updated, _ := m.Update(SessionsMsg{Sessions: []Session{{Name: "alpha"}}})
		if got := updated.(Model).SessionListTitle(); got != "Sessions — by group" {
			t.Errorf("post-refresh SessionListTitle() = %q, want %q", got, "Sessions — by group")
		}
	})

	t.Run("preserves the current-session decoration alongside the mode suffix inside a session", func(t *testing.T) {
		m := newRebuildTestModel(t, prefs.ModeByGroup, nil, nil)
		m.currentSession = "foo"
		m.rebuildSessionList()
		if got := m.SessionListTitle(); got != "Sessions — by group (current: foo)" {
			t.Errorf("SessionListTitle() = %q, want %q", got, "Sessions — by group (current: foo)")
		}

		updated, _ := m.Update(SessionsMsg{Sessions: []Session{{Name: "alpha"}}})
		if got := updated.(Model).SessionListTitle(); got != "Sessions — by group (current: foo)" {
			t.Errorf("post-refresh SessionListTitle() = %q, want %q", got, "Sessions — by group (current: foo)")
		}
	})
}
