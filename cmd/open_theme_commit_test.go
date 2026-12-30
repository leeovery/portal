package cmd

import (
	"image/color"
	"maps"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
	"github.com/leeovery/portal/internal/tui"
)

// Every observation is through the rendered frame or the file: internal/tui
// holds the card's highlight unexported, so the fixtures locate it the way the
// user does, by the canvas the previewed row paints.

const (
	// Drop-ins rather than built-ins: a built-in resolves out of the embedded set
	// without the themes directory being read at all.
	roundTripStandingSlug = "aurora"
	roundTripChosenSlug   = "sunset"

	// The canvas is the one token saying which file was parsed, and the cursor
	// tracking reads it off the frame — so these must differ from each other
	// and from every built-in's.
	roundTripStandingCanvas = "#101010"
	roundTripChosenCanvas   = "#202020"

	roundTripDropIns = 2

	roundTripTermWidth  = 100
	roundTripTermHeight = 40 // Every theme on the card at once.
)

var (
	themesOpenKey       = tea.KeyPressMsg{Code: 't', Text: "t"}
	themesReturnKey     = tea.KeyPressMsg{Code: tea.KeyEnter}
	themesCursorDownKey = tea.KeyPressMsg{Code: tea.KeyDown}

	// Restated because internal/tui keeps these strings unexported.
	roundTripBadgeCopy = map[theme.Badge]string{
		theme.BadgeConstant: "● fixed",
		theme.BadgeLight:    "● light",
		theme.BadgeDark:     "● dark",
		theme.BadgeBoth:     "● both",
	}
)

func seedRoundTripThemes(t *testing.T) {
	t.Helper()

	dir := useThemesDir(t)
	writeThemeFile(t, dir, roundTripStandingSlug, roundTripStandingCanvas)
	writeThemeFile(t, dir, roundTripChosenSlug, roundTripChosenCanvas)
}

func themeRoundTripDeps(t *testing.T) tui.Deps {
	t.Helper()

	logtest.Install(t)

	store := configStoreForTest(t)
	saved, err := store.LoadThemeKeys()
	if err != nil {
		t.Fatalf("read the theme keys: %v", err)
	}
	loader := newThemeLoader()
	resolution, keys, err := themeResolution(saved, loader)
	if err != nil {
		t.Fatalf("resolve the persisted theme setting: %v", err)
	}

	deps := testPickerDeps()
	deps.Theme = resolution.Nomination
	deps.ThemeKeys = keys
	deps.ThemeSource = newThemeSource(loader)
	deps.ThemePersister = newThemePersister(store)
	return deps
}

// An adaptive nomination paints nothing until the gate resolves, so the reply is
// delivered before anything is read off the frame; under a constant the gate is
// skipped and the reply is inert.
func startRoundTripPicker(t *testing.T, deps tui.Deps) tui.Model {
	t.Helper()

	m := buildTUIModel(deps, pickerLanding{}, nil)
	m = update(t, m, tea.WindowSizeMsg{Width: roundTripTermWidth, Height: roundTripTermHeight})
	return update(t, m, darkBackgroundReply)
}

func openRoundTripThemes(t *testing.T, m tui.Model) tui.Model {
	t.Helper()

	m = update(t, m, themesOpenKey)
	if view := m.View().Content; !strings.Contains(view, themesTitle) {
		t.Fatalf("the frame after `t` carries no %q header, so the commit keys would land on no card:\n%s", themesTitle, view)
	}
	return m
}

// The painted canvas is the cursor's position as seen from outside
// internal/tui. `↓` wraps, so a walk from wherever the card opened reaches every row.
func arrowToPreviewedCanvas(t *testing.T, m tui.Model, canvas string) tui.Model {
	t.Helper()

	want := canvasColour(canvas)
	rows := len(theme.BuiltinSlugs()) + roundTripDropIns
	for range rows {
		if m.View().BackgroundColor == want {
			return m
		}
		m = update(t, m, themesCursorDownKey)
	}
	t.Fatalf("arrowing never previewed the theme whose canvas is %s, so the commit below would be about a row the cursor never reached", canvas)
	return m
}

func canvasColour(canvas string) color.Color {
	return theme.Token{Value: canvas}.Color()
}

func assertBadgesMatchPersistedKeys(t *testing.T, m tui.Model) {
	t.Helper()

	want := badgesForPersistedKeys(t)
	got := badgesOnFrame(t, m)
	if !maps.Equal(got, want) {
		t.Errorf("the card marks %v, want %v — the badges and config.json disagree about what is set\n%s",
			got, want, ansi.Strip(m.View().Content))
	}
}

func badgesForPersistedKeys(t *testing.T) map[string]string {
	t.Helper()

	keys, err := configStoreForTest(t).LoadThemeKeys()
	if err != nil {
		t.Fatalf("read the theme keys back off disk: %v", err)
	}
	badges := make(map[string]string)
	for slug, badge := range theme.Badges(themeRawKeys(keys)) {
		marker, ok := roundTripBadgeCopy[badge]
		if !ok {
			t.Fatalf("config.json's keys derive badge %d for %q, which the card has no copy for", badge, slug)
		}
		badges[slug] = marker
	}
	return badges
}

// badgesOnFrame is what follows each theme's name on its row, each having to have one,
// so that a mark out of view fails rather than reads as none.
func badgesOnFrame(t *testing.T, m tui.Model) map[string]string {
	t.Helper()

	frame := ansi.Strip(m.View().Content)
	badges := make(map[string]string)
	for _, slug := range roundTripUnionSlugs() {
		row := regexp.MustCompile(`│ [▌ ] ` + regexp.QuoteMeta(slug) + ` +(●? ?[a-z]*) +│`).FindStringSubmatch(frame)
		if row == nil {
			t.Fatalf("the frame carries no %q row, so a badge on it could not be seen:\n%s", slug, frame)
		}
		if row[1] != "" {
			badges[slug] = row[1]
		}
	}
	return badges
}

func roundTripUnionSlugs() []string {
	return append(theme.BuiltinSlugs(), roundTripStandingSlug, roundTripChosenSlug)
}

// Return once picks the theme highlighted, again fixes it, and again goes back to the pair,
// config.json holding what is marked after each, and a picker opened next drawing in it.
func TestThemesReturn_RoundTripsToConfig(t *testing.T) {
	seedRoundTripThemes(t)
	path := setConfigFile(t, `{"resume_mode":"eager","theme_dark":"`+roundTripStandingSlug+`"}`)

	m := startRoundTripPicker(t, themeRoundTripDeps(t))
	m = openRoundTripThemes(t, m)
	assertPaintedCanvas(t, m, canvasColour(roundTripStandingCanvas))
	m = arrowToPreviewedCanvas(t, m, roundTripChosenCanvas)

	pair := configOnDisk{ResumeMode: "eager", ThemeLight: theme.StarterLightSlug, ThemeDark: roundTripChosenSlug}
	fixed := pair
	fixed.Theme = roundTripChosenSlug
	for i, want := range []configOnDisk{pair, fixed, pair} {
		m = update(t, m, themesReturnKey)
		assertConfigOnDisk(t, path, want)
		assertBadgesMatchPersistedKeys(t, m)

		nomination := themeNominationForTest(t)
		if nomination.IsConstant() != (want.Theme != "") {
			t.Fatalf("after %d, the relaunch resolved one theme %v", i+1, nomination.IsConstant())
		}
		assertCanvasValue(t, nomination.Select(theme.MemberDark), roundTripChosenCanvas)
	}
	assertCanvasValue(t, themeNominationForTest(t).Select(theme.MemberLight), themetest.Builtin(t, theme.StarterLightSlug).Canvas.Value)
}

func TestThemesReturn_NoConfigStoreWritesNothing(t *testing.T) {
	seedRoundTripThemes(t)
	const seeded = `{"resume_mode":"eager","theme_dark":"` + roundTripStandingSlug + `"}`
	path := setConfigFile(t, seeded)

	deps := themeRoundTripDeps(t)
	deps.ThemePersister = nil

	m := startRoundTripPicker(t, deps)
	m = openRoundTripThemes(t, m)
	assertPaintedCanvas(t, m, canvasColour(roundTripStandingCanvas))
	m = arrowToPreviewedCanvas(t, m, roundTripChosenCanvas)

	m = update(t, m, themesReturnKey)

	assertConfigUnchanged(t, path, []byte(seeded))
	if view := m.View().Content; !strings.Contains(view, themesTitle) {
		t.Errorf("a commit over the unwired seam closed the card:\n%s", view)
	}
}
