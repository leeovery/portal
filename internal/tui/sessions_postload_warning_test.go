package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

type postloadStubLister struct{ sessions []Session }

func (l postloadStubLister) ListSessions() ([]Session, error) { return l.sessions, nil }

func coldTUIModel(t *testing.T, sessions []Session) tea.Model {
	t.Helper()
	lister := postloadStubLister{sessions: sessions}
	receiver := func() tea.Msg { return nil }
	m := New(lister, WithBootstrapping(receiver))
	var model tea.Model = m
	model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return model
}

func transitionWithWarnings(model tea.Model, warnings []BootstrapWarning) (tea.Model, tea.Cmd) {
	model, _ = model.Update(LoadingMinElapsedMsg{})
	var cmd tea.Cmd
	model, cmd = model.Update(BootstrapCompleteMsg{Warnings: warnings})
	return model, cmd
}

func TestColdTUIWarnings_SurfaceAsPostLoadNoticeBand(t *testing.T) {
	warnings := []BootstrapWarning{
		{Lines: []string{"saver is down"}},
	}
	model, _ := transitionWithWarnings(coldTUIModel(t, nil), warnings)

	m := model.(Model)
	if m.ActivePage() != PageSessions {
		t.Fatalf("expected transition to PageSessions; got page %d", m.ActivePage())
	}

	role, message, ok := m.activeNoticeBand()
	if !ok {
		t.Fatal("expected a notice band to own the slot post-transition; got none")
	}
	if role != bandWarning {
		t.Errorf("post-load warning band role = %v, want bandWarning (orange/warning)", role)
	}
	if !strings.Contains(message, "saver is down") {
		t.Errorf("band message = %q, want it to carry the warning line", message)
	}
}

func TestColdTUIWarnings_SurfaceWhenMinElapsedArmTransitions(t *testing.T) {
	warnings := []BootstrapWarning{{Lines: []string{"saver is down"}}}

	model := coldTUIModel(t, nil)
	model, _ = model.Update(BootstrapCompleteMsg{Warnings: warnings})
	if model.(Model).ActivePage() != PageLoading {
		t.Fatal("expected still on PageLoading before min-elapsed")
	}
	model, _ = model.Update(LoadingMinElapsedMsg{})

	m := model.(Model)
	if m.ActivePage() != PageSessions {
		t.Fatalf("expected transition to PageSessions; got page %d", m.ActivePage())
	}
	role, _, ok := m.activeNoticeBand()
	if !ok || role != bandWarning {
		t.Errorf("min-elapsed-arm transition band role = %v ok = %v, want bandWarning true", role, ok)
	}
}

func TestColdTUIWarnings_RendersInSessionsViewChrome(t *testing.T) {
	const line = "the session saver is not running"
	warnings := []BootstrapWarning{{Lines: []string{line}}}
	model, _ := transitionWithWarnings(coldTUIModel(t, []Session{{Name: "dev"}}), warnings)

	content := model.(Model).View().Content
	if !strings.Contains(content, line) {
		t.Errorf("post-load warning line %q not found in Sessions view chrome:\n%s", line, content)
	}
	if !strings.Contains(content, noticeBarGlyph) {
		t.Errorf("rendered Sessions view missing the %q notice left-bar:\n%s", noticeBarGlyph, content)
	}
}

func TestColdTUIWarnings_NoticeAppearsOnlyAfterPicker(t *testing.T) {
	warnings := []BootstrapWarning{{Lines: []string{"saver is down"}}}

	model, _ := coldTUIModel(t, nil).Update(BootstrapCompleteMsg{Warnings: warnings})
	m := model.(Model)
	if m.ActivePage() != PageLoading {
		t.Fatalf("expected to still be on PageLoading; got page %d", m.ActivePage())
	}
	if _, _, ok := m.activeNoticeBand(); ok {
		t.Error("notice band must NOT own the slot while on the loading page")
	}
}

func TestColdTUIWarnings_ZeroWarningsNoNotice(t *testing.T) {
	model, _ := transitionWithWarnings(coldTUIModel(t, nil), nil)
	m := model.(Model)

	if m.ActivePage() != PageSessions {
		t.Fatalf("expected transition to PageSessions; got page %d", m.ActivePage())
	}
	if _, _, ok := m.activeNoticeBand(); ok {
		t.Error("zero warnings must produce NO notice band")
	}
}

func TestColdTUIWarnings_StayUntilEsc(t *testing.T) {
	warnings := []BootstrapWarning{{Lines: []string{"saver is down"}}}
	warned := func(t *testing.T) Model {
		t.Helper()
		model, _ := transitionWithWarnings(coldTUIModel(t, nil), warnings)
		m := ingestLanding(t, model.(Model), []Session{{Name: "alpha"}, {Name: "bravo"}}, nil)
		assertBand(t, m, "saver is down")
		return m
	}

	t.Run("no other key, and no clear, takes them down", func(t *testing.T) {
		m := warned(t)
		for _, key := range []tea.KeyPressMsg{{Code: tea.KeyDown}, keyRune('s'), keyRune('x'), keyRune('x')} {
			m, _ = pressKeys(m, key)
			assertBand(t, m, "saver is down")
		}
		m = deliver(t, m, flashTickMsg{Gen: m.flashGen})
		assertBand(t, m, "saver is down")
		if got := m.WarningsOwedAtTeardown(); len(got) != 1 {
			t.Errorf("owed at teardown %+v, want the warning no one dismissed", got)
		}
	})

	for _, page := range []string{"sessions", "projects"} {
		t.Run("Esc dismisses them and does nothing more, on the "+page+" page", func(t *testing.T) {
			m := warned(t)
			if page == "projects" {
				m, _ = pressKeys(m, keyRune('x'))
			}
			m, cmd := pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEscape})
			assertBand(t, m, "")
			if cmd != nil {
				t.Errorf("the Esc that dismissed them ran %T too", cmd())
			}
			if got := m.WarningsOwedAtTeardown(); len(got) != 0 {
				t.Errorf("owed at teardown %+v, want nothing once dismissed", got)
			}
			if _, cmd = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEscape}); !isQuitCmd(cmd) {
				t.Error("a second Esc must quit, as with no warning")
			}
		})
	}

	t.Run("a flash shows over them, and they show again once it goes", func(t *testing.T) {
		for name, clear := range map[string]tea.Msg{"its clear": nil, "Esc": tea.KeyPressMsg{Code: tea.KeyEscape}} {
			m := warned(t)
			m.setFlash("no such session")
			assertBand(t, m, "no such session")
			if clear == nil {
				clear = flashTickMsg{Gen: m.flashGen}
			}
			updated, cmd := m.Update(clear)
			assertBand(t, updated.(Model), "saver is down")
			if cmd != nil {
				t.Errorf("%s left the picker with %T", name, cmd())
			}
		}
	})
}

// assertBand checks what the page on show has in its notice band, "" for none.
func assertBand(t *testing.T, m Model, want string) {
	t.Helper()
	band := m.activeNoticeBand
	if m.activePage == PageProjects {
		band = m.activeProjectNoticeBand
	}
	if _, message, _ := band(); message != want {
		t.Errorf("the notice band says %q, want %q", message, want)
	}
}

func TestColdTUIWarnings_MultipleWarningsOrderPreserved(t *testing.T) {
	warnings := []BootstrapWarning{
		{Lines: []string{"saver is down", "restart to recover"}},
		{Lines: []string{"sessions.json corrupt"}},
	}
	model, _ := transitionWithWarnings(coldTUIModel(t, nil), warnings)

	_, message, ok := model.(Model).activeNoticeBand()
	if !ok {
		t.Fatal("expected a notice band with multiple warnings")
	}

	wantOrder := []string{"saver is down", "restart to recover", "sessions.json corrupt"}
	lastIdx := -1
	for _, line := range wantOrder {
		idx := strings.Index(message, line)
		if idx < 0 {
			t.Fatalf("band message missing line %q; message = %q", line, message)
		}
		if idx <= lastIdx {
			t.Errorf("line %q out of order in band message %q", line, message)
		}
		lastIdx = idx
	}
}

func TestColdTUIWarnings_BestEffortStepDoesNotAbortBoot(t *testing.T) {
	warnings := []BootstrapWarning{
		{Lines: []string{"the session saver is not running"}},
	}
	model, _ := transitionWithWarnings(coldTUIModel(t, nil), warnings)

	m := model.(Model)
	if m.ActivePage() != PageSessions {
		t.Fatalf("a soft warning must NOT abort the boot; expected PageSessions, got page %d", m.ActivePage())
	}
	if _, _, ok := m.activeNoticeBand(); !ok {
		t.Error("the soft warning must surface as a post-load notice band")
	}
}
