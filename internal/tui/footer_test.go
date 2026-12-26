package tui

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
)

const referenceFooterWidth = 120

func footerVisible(s string) string {
	return ansi.Strip(s)
}

func TestSessionsFooter_TokenColours(t *testing.T) {
	forEachBuiltinTheme(t, func(t *testing.T, th theme.Theme) {
		footer := renderSessionsFooter(sessionsFooterKeys(), referenceFooterWidth, th, false)
		for _, tok := range []theme.Token{th.AccentKey, th.TextMuted, th.Border} {
			if seq := tokenFgSeq(t, tok); !strings.Contains(footer, seq) {
				t.Errorf("footer missing %s %q", tok.Name, seq)
			}
		}
	})
}

func TestSessionsFooter_ColourlessDropsHueAndCanvas(t *testing.T) {
	footer := renderSessionsFooter(sessionsFooterKeys(), referenceFooterWidth, testDarkTheme(t), true)
	if !strings.Contains(footerVisible(footer), wantSessionsFooterCluster) {
		t.Errorf("colourless footer reads %q, want the same keys", footerVisible(footer))
	}
	if frameHasAnyForegroundSGR(t, footer) || frameHasAnyBackgroundSGR(t, footer) {
		t.Errorf("colourless footer carries colour: %q", escSeq(footer))
	}
}

// What the footer names of each view of the page.
func TestSessionsFooter_NamesTheKeysOfWhatIsShown(t *testing.T) {
	at := func(t *testing.T, change func(m *Model)) string {
		t.Helper()
		m := listModel(t, prefs.ModeByState, 160, 30, pointerSessions("alpha", "bravo"), project.Catalog{})
		change(&m)
		cluster, _ := splitFooterRow(footerRowVisible(t, sessionsFooterOf(m)))
		return cluster
	}
	hideOne := func(m *Model) { m.setCatalog(orderedCatalog("Lumen")) }
	for name, tt := range map[string]struct {
		change func(m *Model)
		want   string
	}{
		"by state":       {func(*Model) {}, wantSessionsFooterCluster},
		"by group":       {func(m *Model) { m.sessionListMode = prefs.ModeByGroup }, "⏎ open   ␣ preview   s order   → fold   h hide   e edit project   n new   / find"},
		"a group hidden": {func(m *Model) { hideOne(m) }, "⏎ open   ␣ preview   s order   g show hidden   n new   z snooze   / find   m pick several"},
		"a group hidden, by group": {
			func(m *Model) { hideOne(m); m.sessionListMode = prefs.ModeByGroup },
			"⏎ open   ␣ preview   s order   → fold   g show hidden   h hide   e edit project   n new   / find",
		},
		"nothing":              {func(m *Model) { m.applySessions(nil) }, "n new   t theme   q quit"},
		"a filter open":        {func(m *Model) { m.sessionList.filterTo("a", list.Filtering) }, "⏎ open   ↑↓ move   esc clear"},
		"a pick's filter open": {func(m *Model) { m.multiSelectMode = true; m.sessionList.filterTo("a", list.Filtering) }, "⏎ browse   ↑↓ move   esc clear"},
		"no match":             {func(m *Model) { m.sessionList.filterTo("zz", list.Filtering) }, "esc clear"},
		"a filter kept":        {func(m *Model) { m.sessionList.filterTo("a", list.FilterApplied) }, "⏎ open   ↑↓ move   esc clear"},
		"picking":              {func(m *Model) { m.multiSelectMode = true }, "⏎ open   m pick   ␣ preview   ↑↓ move   esc cancel"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := at(t, tt.change); got != tt.want {
				t.Errorf("the footer names %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSessionsFooter_PaintsCanvasNoEdgeBleed(t *testing.T) {
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		footer := renderSessionsFooter(sessionsKeymap(), referenceFooterWidth, th, false)
		if seq := canvasSeq(t, th); !strings.Contains(footer, seq) {
			t.Errorf("footer does not paint the canvas background sequence %q:\n%s", seq, footer)
		}
	}
}

func TestSessionsFooterHeight_SubtractedFromListBudget(t *testing.T) {
	const w, h = 120, 24
	var sessions []Session
	for i := range 60 {
		sessions = append(sessions, Session{Name: nameN(i)})
	}

	m := New(fakeLister{}, WithCanvasMode(theme.MemberDark))
	m.termWidth = w
	m.termHeight = h
	m.applySessions(sessions)

	if got := lipgloss.Height(renderSessionsFooter(nil, w, testDarkTheme(t), false)); footerRows != 2 || got != footerRows {
		t.Errorf("the footer is %d rows and %d are reserved, want 2 (its rule and one row of keys)", got, footerRows)
	}

	if got := lipgloss.Height(m.viewSessionList()); got > h {
		t.Errorf("composed Sessions view height = %d, want <= %d (footer folded into budget)", got, h)
	}
	if got := lipgloss.Height(m.View().Content); got != h {
		t.Errorf("filled frame height = %d, want exactly %d", got, h)
	}
}

func TestSessionsFooterHeight_CountedAtEverySizeApplySite(t *testing.T) {
	const w, h = 120, 20
	var sessions []Session
	for i := range 60 {
		sessions = append(sessions, Session{Name: nameN(i)})
	}

	m := New(fakeLister{}, WithCanvasMode(theme.MemberDark))
	updated, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m = updated.(Model)
	m.applySessions(sessions)

	if got := lipgloss.Height(m.viewSessionList()); got > h {
		t.Errorf("after resize+rebuild composed view height = %d, want <= %d", got, h)
	}
	if got := lipgloss.Height(m.View().Content); got != h {
		t.Errorf("after resize+rebuild filled frame height = %d, want exactly %d", got, h)
	}
}

func TestSessionsFooter_OmittedKeysStillDispatchable(t *testing.T) {
	t.Run("k still opens the kill confirm modal", func(t *testing.T) {
		m := NewModelWithSessions([]Session{{Name: "alpha"}})
		m.sessionKiller = keymapParityKiller{}
		updated, _ := m.updateSessionList(tea.KeyPressMsg{Code: 'k', Text: "k"})
		if updated.(Model).modal != modalKillConfirm {
			t.Errorf("k must still open the kill modal after the footer swap")
		}
	})
	t.Run("r still opens the rename modal", func(t *testing.T) {
		m := NewModelWithSessions([]Session{{Name: "alpha"}})
		m.sessionLabeller = keymapParityLabeller{}
		updated, _ := m.updateSessionList(tea.KeyPressMsg{Code: 'r', Text: "r"})
		if updated.(Model).modal != modalRename {
			t.Errorf("r must still open the rename modal after the footer swap")
		}
	})
	t.Run("q still quits", func(t *testing.T) {
		m := NewModelWithSessions([]Session{{Name: "alpha"}})
		_, cmd := m.updateSessionList(tea.KeyPressMsg{Code: 'q', Text: "q"})
		if cmd == nil {
			t.Fatalf("q must still produce a quit cmd after the footer swap")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Errorf("q must still quit after the footer swap")
		}
	})
}
