package tui

import (
	"testing"

	"github.com/leeovery/portal/internal/prefs"
)

func multiSelectFixtureSessions() []Session {
	return []Session{
		{Name: "account-workflows-code-based", Attached: true},
		{Name: "account-workflows-codify"},
		{Name: "fen-flint-explore"},
		{Name: "echo webhooks and watchers"},
		{Name: "aster-proxy-qNyfEO"},
		{Name: "driftwood-web-r8suyU"},
		{Name: "echo-sync-engine"},
		{Name: "fen-aws-migration"},
		{Name: "fern-v1-api-XkkhTN"},
		{Name: "flint-7UKPZH"},
		{Name: "fennel-lk26UG"},
		{Name: "forge-Jiz4el"},
	}
}

func TestWithInitialMultiSelect(t *testing.T) {
	t.Run("seeds multi-select mode and the marked set at construction", func(t *testing.T) {
		names := []string{"account-workflows-codify", "fen-flint-explore", "driftwood-web-r8suyU"}
		m := New(fakeLister{}, WithInitialMultiSelect(names))

		if !m.multiSelectMode {
			t.Fatal("multiSelectMode = false, want true (WithInitialMultiSelect must enter the mode)")
		}
		if got, want := len(m.selectedSessions), len(names); got != want {
			t.Fatalf("SelectedSessionCount = %d, want %d", got, want)
		}
		for _, n := range names {
			if _, ok := m.selectedSessions[n]; !ok {
				t.Errorf("selectedSessions missing %q", n)
			}
		}
		d := m.sessionDelegate()
		if !d.MultiSelect {
			t.Error("sessionDelegate().MultiSelect = false, want true")
		}
		if !isSelected(d.Selected, "fen-flint-explore") {
			t.Error("sessionDelegate().Selected missing fen-flint-explore")
		}
	})

	t.Run("nil names leave the model in normal mode", func(t *testing.T) {
		m := New(fakeLister{}, WithInitialMultiSelect(nil))
		if m.multiSelectMode {
			t.Error("multiSelectMode = true for nil names, want false (no-op)")
		}
		if m.selectedSessions != nil {
			t.Errorf("selectedSessions = %v for nil names, want nil", m.selectedSessions)
		}
	})

	t.Run("empty names leave the model in normal mode", func(t *testing.T) {
		m := New(fakeLister{}, WithInitialMultiSelect([]string{}))
		if m.multiSelectMode {
			t.Error("multiSelectMode = true for empty names, want false (no-op)")
		}
	})
}

func TestWithInitialCursor(t *testing.T) {
	t.Run("positions the cursor on the named row after items load", func(t *testing.T) {
		m := New(fakeLister{}, WithInitialMode(prefs.ModeFlat), WithInitialCursor("fen-flint-explore"))
		m.applySessionListSize(80, 24)

		u, _ := m.Update(SessionsMsg{Sessions: multiSelectFixtureSessions()})
		mm := u.(Model)
		u2, _ := mm.Update(ProjectsLoadedMsg{Projects: nil})
		mm = u2.(Model)

		si, ok := mm.selectedSessionItem()
		if !ok {
			t.Fatal("no session selected after load")
		}
		if si.Session.Name != "fen-flint-explore" {
			t.Errorf("selected session = %q, want fen-flint-explore (cursor anchor)", si.Session.Name)
		}
	})

	t.Run("empty cursor name is a no-op (default index 0)", func(t *testing.T) {
		m := New(fakeLister{}, WithInitialMode(prefs.ModeFlat))
		m.applySessionListSize(80, 24)

		u, _ := m.Update(SessionsMsg{Sessions: multiSelectFixtureSessions()})
		mm := u.(Model)
		u2, _ := mm.Update(ProjectsLoadedMsg{Projects: nil})
		mm = u2.(Model)

		si, ok := mm.selectedSessionItem()
		if !ok || si.Session.Name != "account-workflows-code-based" {
			t.Errorf("default selection = (%v, %q), want index-0 account-workflows-code-based", ok, si.Session.Name)
		}
	})
}
