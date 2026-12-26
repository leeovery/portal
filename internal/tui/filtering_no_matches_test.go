package tui

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

func enterNoMatches(t *testing.T, th theme.Theme, query string) Model {
	t.Helper()
	m := filteringTestModel(t, th)
	m = pressSlash(t, m)
	m = typeKeys(t, m, query)
	if m.sessionList.FilterState() != list.Filtering {
		t.Fatalf("precondition: filter state = %v, want Filtering (input-active)", m.sessionList.FilterState())
	}
	if got := len(m.sessionList.VisibleItems()); got != 0 {
		t.Fatalf("precondition: %d visible items for query %q, want 0 (no matches)", got, query)
	}
	return m
}

func TestNoMatches_RendersGlyphMessageHint(t *testing.T) {
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		m := enterNoMatches(t, th, "zzqx")
		vis := ansi.Strip(m.View().Content)

		for _, want := range []string{
			noMatchesGlyph,
			`No sessions match "zzqx"`,
			"to widen the search",
			"to clear the filter",
		} {
			if !strings.Contains(vis, want) {
				t.Errorf("[%v] no-matches body missing %q:\n%s", themeLabel(th), want, vis)
			}
		}
		if strings.Contains(vis, "backspace to widen") {
			t.Errorf("[%v] widen hint must use the ⌫ glyph, not the word 'backspace':\n%s", themeLabel(th), vis)
		}
	}
}

func TestNoMatches_InterpolatesQueryVerbatimWithLiteralQuotes(t *testing.T) {
	m := enterNoMatches(t, testDarkTheme(t), "qz - x")
	vis := ansi.Strip(m.View().Content)

	want := `No sessions match "qz - x"`
	if !strings.Contains(vis, want) {
		t.Errorf("no-matches message did not interpolate the query verbatim with literal quotes; want %q:\n%s", want, vis)
	}

	embed := formatNoMatchesMessage(`say "hi"`)
	if w := `No sessions match "say "hi""`; embed != w {
		t.Errorf("embedded-quote query not interpolated verbatim; got %q, want %q (literal quotes, not %%q)", embed, w)
	}
	if strings.Contains(embed, `\"`) {
		t.Errorf("embedded-quote message appears to use %%q escaping (found \\\"); want literal straight quotes: %q", embed)
	}
}

func TestNoMatches_FooterStaysInputActiveForm(t *testing.T) {
	m := enterNoMatches(t, testDarkTheme(t), "zzqx")
	vis := ansi.Strip(m.View().Content)

	for _, want := range []string{"esc clear", "? help"} {
		if !strings.Contains(vis, want) {
			t.Errorf("no-matches footer missing input-active entry %q:\n%s", want, vis)
		}
	}
	if strings.Contains(vis, "browse") {
		t.Errorf("no-matches footer names no key to browse with (no results to browse):\n%s", vis)
	}
	if strings.Contains(vis, "move") || strings.Contains(vis, "open") {
		t.Errorf("no-matches footer must NOT be the list-active footer:\n%s", vis)
	}
	if strings.Contains(vis, "order") {
		t.Errorf("no-matches footer must replace the standard footer (found 'order'):\n%s", vis)
	}
}

func TestNoMatches_DoesNotRenderWhenResultsExist(t *testing.T) {
	m := filteringTestModel(t, testDarkTheme(t))
	m = pressSlash(t, m)
	m = typeKeys(t, m, "fen")
	if got := len(m.sessionList.VisibleItems()); got == 0 {
		t.Fatalf("precondition: query %q matched zero sessions, want >0", "fen")
	}
	vis := ansi.Strip(m.View().Content)

	if strings.Contains(vis, noMatchesGlyph) || strings.Contains(vis, "No sessions match") {
		t.Errorf("no-matches state rendered while results exist:\n%s", vis)
	}
	if !strings.Contains(vis, "fen") {
		t.Errorf("expected matching session rows in the body:\n%s", vis)
	}
}

func TestNoMatches_NotRenderedWithoutActiveQuery(t *testing.T) {
	m := filteringTestModel(t, testDarkTheme(t))
	m.applySessions(nil)
	if m.sessionList.FilterState() != list.Unfiltered {
		t.Fatalf("precondition: filter state = %v, want Unfiltered", m.sessionList.FilterState())
	}
	vis := ansi.Strip(m.View().Content)

	if strings.Contains(vis, noMatchesGlyph) || strings.Contains(vis, "No sessions match") {
		t.Errorf("no-matches state must NOT render without an active query (empty-sessions is a distinct state):\n%s", vis)
	}
}

func TestNoMatches_OnlyRendersWithActiveNonEmptyQueryAndZeroItems(t *testing.T) {
	m := enterNoMatches(t, testDarkTheme(t), "zzqx")
	if !m.sessionListNoMatches() {
		t.Errorf("expected sessionListNoMatches()=true for active non-empty query with zero items")
	}

	withResults := filteringTestModel(t, testDarkTheme(t))
	withResults = pressSlash(t, withResults)
	withResults = typeKeys(t, withResults, "fen")
	if withResults.sessionListNoMatches() {
		t.Errorf("expected sessionListNoMatches()=false when the query matches results")
	}

	empty := filteringTestModel(t, testDarkTheme(t))
	empty.applySessions(nil)
	if empty.sessionListNoMatches() {
		t.Errorf("expected sessionListNoMatches()=false without an active query (empty-sessions, not no-matches)")
	}
}

func TestNoMatches_ColourRoles(t *testing.T) {
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		body := renderNoMatchesBody("zzqx", filteringReskinWidth, 20, th, false)

		if seq := tokenFgSeq(t, th.TextFaint); !strings.Contains(body, seq) {
			t.Errorf("[%v] no-matches glyph missing text.faint SGR %q:\n%s", themeLabel(th), seq, escSeq(body))
		}
		if seq := tokenFgSeq(t, th.TextPrimary); !strings.Contains(body, seq) {
			t.Errorf("[%v] no-matches message missing text.primary SGR %q:\n%s", themeLabel(th), seq, escSeq(body))
		}
		if seq := tokenFgSeq(t, th.TextMuted); !strings.Contains(body, seq) {
			t.Errorf("[%v] no-matches hint missing text.muted SGR %q:\n%s", themeLabel(th), seq, escSeq(body))
		}
	}
}

func TestNoMatches_QueryWhittledToEmptyExitsState(t *testing.T) {
	m := enterNoMatches(t, testDarkTheme(t), "z")
	if !m.sessionListNoMatches() {
		t.Fatalf("precondition: expected no-matches state for query %q", "z")
	}
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	out := drainFilterCmd(updated, cmd).(Model)
	if out.sessionListNoMatches() {
		t.Errorf("query whittled to empty must exit the no-matches state; filter value = %q", out.sessionList.FilterValue())
	}
}
