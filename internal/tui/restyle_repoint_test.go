package tui

import (
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

const (
	probeRedBefore = 0xAA
	probeRedAfter  = 0xBB
)

func probeThemeBefore(t *testing.T) theme.Theme {
	t.Helper()
	before, _ := themetest.SyntheticPair(t, probeRedBefore, probeRedAfter)
	return before
}

func probeThemeAfter(t *testing.T) theme.Theme {
	t.Helper()
	_, after := themetest.SyntheticPair(t, probeRedBefore, probeRedAfter)
	return after
}

func newRestyleProbeModel(t *testing.T, before theme.Theme) Model {
	t.Helper()
	return populateRestyleProbe(t, Build(Deps{Lister: fakeLister{}, Theme: theme.ConstantNomination(before)}))
}

func populateRestyleProbe(t *testing.T, m Model) Model {
	t.Helper()
	const w, h = 120, 24

	sessions := make([]Session, 0, 60)
	for i := range 60 {
		sessions = append(sessions, Session{Name: nameN(i)})
	}
	m.termWidth = w
	m.termHeight = h
	m.applySessions(sessions)
	// Rendered: the caches under test are assigned at construction, and a model
	// rendered only after the swap would pass trivially.
	_ = m.viewSessionList()

	return m
}

func restyleTo(m *Model, after theme.Theme) {
	m.ApplyTheme(after)
}

func assertRepointed(t *testing.T, what, rendered, want, stale string) {
	t.Helper()
	if !strings.Contains(rendered, want) {
		t.Errorf("%s does not carry the post-swap SGR %q — the restyle path did not re-point it: %q", what, want, escSeq(rendered))
	}
	if strings.Contains(rendered, stale) {
		t.Errorf("%s still carries the pre-swap SGR %q — the previous theme's colour survived the restyle: %q", what, stale, escSeq(rendered))
	}
}

func TestRestylePath_RepointsTheSessionRows(t *testing.T) {
	before, after := probeThemeBefore(t), probeThemeAfter(t)
	m := newRestyleProbeModel(t, before)
	restyleTo(&m, after)

	wantSeq := tokenFgSeq(t, after.TextOnSelection)
	staleSeq := tokenFgSeq(t, before.TextOnSelection)

	assertRepointed(t, "the highlighted session's name", m.viewSessionList(), wantSeq, staleSeq)
}

func TestRestylePath_RepointsPreviewChrome(t *testing.T) {
	before, after := probeThemeBefore(t), probeThemeAfter(t)
	m := newRestyleProbeModel(t, before)

	m.preview.open(true)
	restyleTo(&m, after)

	assertRepointed(t, "the preview's border", m.previewBox(40, 10)[1],
		tokenFgSeq(t, after.AccentMode), tokenFgSeq(t, before.AccentMode))
}

type restyledSurface struct {
	name     string
	rendered string
}

func restyledSurfaces(t *testing.T, m *Model) []restyledSurface {
	t.Helper()

	return []restyledSurface{
		{"sessions", m.viewSessionList()},
		{"themes card", strings.Join(m.themesView().rows, "\n")},
	}
}

func TestRestylePath_NoStaleColourSurvives(t *testing.T) {
	before, after := probeThemeBefore(t), probeThemeAfter(t)
	m := newRestyleProbeModel(t, before)
	m.themeState.source = themesIn(t, t.TempDir())
	m.openThemes(themesCard{})
	m.ApplyTheme(before)

	for _, surface := range restyledSurfaces(t, &m) {
		if !strings.Contains(surface.rendered, tokenBgSeq(t, before.Canvas)) {
			t.Fatalf("probe setup: the %s surface carries no pre-swap canvas, so a clean scan after the swap would prove nothing about it", surface.name)
		}
	}

	restyleTo(&m, after)

	for _, surface := range restyledSurfaces(t, &m) {
		t.Run(surface.name, func(t *testing.T) {
			if stale := staleRuns(t, surface.rendered, before); len(stale) > 0 {
				t.Errorf("the %s surface still renders %v from the pre-swap palette — a cached style on that list was never re-pointed: %q", surface.name, stale, escSeq(surface.rendered))
			}
			if !strings.Contains(surface.rendered, tokenBgSeq(t, after.Canvas)) {
				t.Errorf("the %s surface carries no post-swap canvas, so the clean scan above is an unpainted surface rather than a re-pointed one: %q", surface.name, escSeq(surface.rendered))
			}
		})
	}
}

func staleRuns(t *testing.T, rendered string, palette theme.Theme) []string {
	t.Helper()
	var found []string
	for _, tok := range palette.All() {
		if strings.Contains(rendered, tokenFgSeq(t, tok)) {
			found = append(found, tok.Name+" (foreground)")
		}
		if strings.Contains(rendered, tokenBgSeq(t, tok)) {
			found = append(found, tok.Name+" (background)")
		}
	}
	return found
}
