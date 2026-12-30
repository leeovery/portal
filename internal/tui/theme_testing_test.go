package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

// Returns the bare parameter run, not the whole `ESC[…m`: a style carrying
// foreground, background and attributes emits them as one sequence, so only the
// `38;2;…` / `48;2;…` core lands in composed output.
func sgrParams(t *testing.T, style lipgloss.Style) string {
	t.Helper()
	probe := style.Render("x")
	start := strings.IndexByte(probe, '[')
	end := strings.IndexByte(probe, 'm')
	if start < 0 || end <= start {
		t.Fatalf("could not derive an SGR parameter run from %q", probe)
	}
	return probe[start+1 : end]
}

func tokenFgSeq(t *testing.T, tok theme.Token) string {
	t.Helper()
	return sgrParams(t, lipgloss.NewStyle().Foreground(tok.Color()))
}

func tokenBgSeq(t *testing.T, tok theme.Token) string {
	t.Helper()
	return sgrParams(t, lipgloss.NewStyle().Background(tok.Color()))
}

// Functions, not package-level vars: the test side must not grow the shape the
// production guard against package-level theme state exists to prevent.
func testDarkTheme(t *testing.T) theme.Theme {
	t.Helper()
	return themetest.StarterDark(t)
}

func testLightTheme(t *testing.T) theme.Theme {
	t.Helper()
	return themetest.StarterLight(t)
}

type builtinThemeCase struct {
	name string
	th   theme.Theme
}

func builtinThemeCases(t *testing.T) []builtinThemeCase {
	t.Helper()
	return []builtinThemeCase{
		{"dark", testDarkTheme(t)},
		{"light", testLightTheme(t)},
	}
}

func forEachBuiltinTheme(t *testing.T, fn func(t *testing.T, th theme.Theme)) {
	t.Helper()
	for _, tc := range builtinThemeCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			fn(t, tc.th)
		})
	}
}

func forEachCanvasMode(t *testing.T, fn func(t *testing.T, m theme.Member)) {
	t.Helper()
	for _, tc := range []struct {
		name string
		mode theme.Member
	}{
		{"dark", theme.MemberDark},
		{"light", theme.MemberLight},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fn(t, tc.mode)
		})
	}
}

// Identifies a theme by canvas — the token the built-ins can never share —
// without printing its whole palette into a failure message.
func themeLabel(th theme.Theme) string {
	switch v := th.Canvas.Value; v {
	case "":
		return "zero-theme"
	case builtinCanvasValue(theme.StarterDarkSlug):
		return "dark"
	case builtinCanvasValue(theme.StarterLightSlug):
		return "light"
	default:
		return v
	}
}

// Takes no *testing.T: themeLabel is evaluated inside an argument list, so a
// broken embedded file degrades to "", which themeLabel rules out before asking.
func builtinCanvasValue(slug string) string {
	loaded, rejection, found := theme.NewSilentLoader().LoadBuiltin(slug)
	if !found || rejection != nil {
		return ""
	}
	return loaded.Theme.Canvas.Value
}

func runAfter(t *testing.T, out, params string) string {
	t.Helper()
	at := strings.Index(out, params)
	if at < 0 {
		t.Fatalf("the text carries no run with SGR params %q: %q", params, escSeq(out))
	}
	rest := out[at:]
	end := strings.IndexByte(rest, 'm')
	if end < 0 {
		t.Fatalf("SGR params %q are unterminated: %q", params, escSeq(out))
	}
	run := rest[end+1:]
	if next := strings.IndexByte(run, '\x1b'); next >= 0 {
		run = run[:next]
	}
	return run
}
