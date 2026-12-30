package theme_test

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/leeovery/portal/internal/theme"
)

// isLight reports whether a theme is a light one, which is what its canvas is: one that
// black stands out from more than white does.
func isLight(t *testing.T, th theme.Theme) bool {
	t.Helper()
	return contrastRatio(t, "#000000", th.Canvas.Value) > contrastRatio(t, "#FFFFFF", th.Canvas.Value)
}

var pinnedTokenNames = []string{
	"bg.selection",
	"bg.attention",
	"bg.subtle",
	"border",
}

// lightPins are the tints of the light built-ins that palettePorts doesn't pin whole.
var lightPins = map[string]map[string]string{
	"tokyo-night-day": {
		"bg.selection": "#D0C6F0",
		"bg.attention": "#E8D6A8",
		"bg.subtle":    "#D2D4DE",
		"border":       "#C9CDDB",
	},
}

// docs/theming.md is where a reader looks for a light theme, so its table has each
// built-in, by the canvas it has.
func TestTheDocsListEveryBuiltinByItsCanvas(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "theming.md"))
	if err != nil {
		t.Fatal(err)
	}
	for slug, th := range embeddedThemes(t) {
		canvas := "dark"
		if isLight(t, th) {
			canvas = "light"
		}
		if row := regexp.MustCompile("(?m)^\\| `" + slug + "` \\|.*\\| " + canvas + " \\|$"); !row.Match(doc) {
			t.Errorf("no row of the table gives %s with a %s canvas", slug, canvas)
		}
	}
}

func TestLightSurfaceTintsPinned(t *testing.T) {
	themes := embeddedThemes(t)

	for _, slug := range lightThemeSlugs(t) {
		pins, ok := lightPins[slug]
		if ported := isPalettePort(slug); ported || !ok {
			if ported == ok {
				t.Errorf("light built-in %q: pinned by palettePorts = %t, by lightPins = %t, want its tints pinned once", slug, ported, ok)
			}
			continue
		}

		th := themes[slug]
		for _, token := range pinnedTokenNames {
			t.Run(slug+"/"+token, func(t *testing.T) {
				want, pinned := pins[token]
				if !pinned {
					t.Fatalf("lightPins[%q] carries no pin for %q — all four eyeball-pinned tints are required", slug, token)
				}
				if got := tokenValue(t, th, token); got != want {
					t.Errorf("%s %s = %q, want the eyeball-pinned %q", slug, token, got, want)
				}
			})
		}
	}
}

func TestLightTintFillsArePerceptible(t *testing.T) {
	themes := embeddedThemes(t)

	for _, slug := range lightThemeSlugs(t) {
		th := themes[slug]
		for _, token := range pinnedTokenNames {
			t.Run(slug+"/"+token, func(t *testing.T) {
				assertAtLeast(t, slug+" "+token+" fill vs own canvas",
					tokenValue(t, th, token), th.Canvas.Value, floorFillPerceptible)
			})
		}
	}
}

func TestLightPins_AreExactlyFourTokens(t *testing.T) {
	const want = 4

	wantSet := slices.Sorted(slices.Values(pinnedTokenNames))

	if got := len(pinnedTokenNames); got != want {
		t.Errorf("the eyeball-pinned set is %d tokens %v, want exactly %d", got, pinnedTokenNames, want)
	}
	if got := len(slices.Compact(slices.Clone(wantSet))); got != len(pinnedTokenNames) {
		t.Errorf("the eyeball-pinned set %v repeats a token — the count is of DISTINCT tokens", pinnedTokenNames)
	}

	vocabulary := theme.TokenNames()
	for _, token := range pinnedTokenNames {
		if !slices.Contains(vocabulary, token) {
			t.Errorf("pinned token %q is not in the closed vocabulary %v", token, vocabulary)
		}
	}

	for _, slug := range slices.Sorted(maps.Keys(lightPins)) {
		if pinned := slices.Sorted(maps.Keys(lightPins[slug])); !slices.Equal(pinned, wantSet) {
			t.Errorf("lightPins[%q] pins %v, want exactly the four eyeball-pinned tokens %v", slug, pinned, wantSet)
		}
	}
}

func TestLightPins_SkipDarkThemes(t *testing.T) {
	dark := darkThemeSlugs(t)
	if len(dark) == 0 {
		t.Fatal("no embedded theme is dark — this test would pass vacuously")
	}

	light := lightThemeSlugs(t)
	for _, slug := range dark {
		if slices.Contains(light, slug) {
			t.Errorf("%q is dark yet appears in the light run set %v", slug, light)
		}
		if _, pinned := lightPins[slug]; pinned {
			t.Errorf("dark built-in %q carries a light pin row — the eyeball pins are light-only", slug)
		}
	}

	// Without this a row for a deleted theme survives silently, which is the
	// staleness the enrolment table exists to prevent.
	for slug := range lightPins {
		if !slices.Contains(light, slug) {
			t.Errorf("lightPins carries a row for %q, which is enrolled in no light theme %v", slug, light)
		}
	}
}

func lightThemeSlugs(t *testing.T) []string {
	t.Helper()
	return slugsWhere(t, func(th theme.Theme) bool { return isLight(t, th) })
}

func darkThemeSlugs(t *testing.T) []string {
	t.Helper()
	return slugsWhere(t, func(th theme.Theme) bool { return !isLight(t, th) })
}

func slugsWhere(t *testing.T, is func(theme.Theme) bool) []string {
	t.Helper()

	var slugs []string
	for slug, th := range embeddedThemes(t) {
		if is(th) {
			slugs = append(slugs, slug)
		}
	}
	slices.Sort(slugs)
	return slugs
}

func tokenValue(t *testing.T, th theme.Theme, name string) string {
	t.Helper()

	for _, token := range th.All() {
		if token.Name == name {
			return token.Value
		}
	}
	t.Fatalf("token %q is not in the theme's vocabulary %v", name, theme.TokenNames())
	return ""
}
