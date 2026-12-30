package theme_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

// Which built-ins' tints tell a row in each of the colours a terminal may have. A
// terminal of fewer rounds a theme's to the nearest it has.
func TestWhereATintTellsTheHighlightedRow(t *testing.T) {
	tells := map[string]struct{ in256, in16 bool }{
		"catppuccin-latte": {true, false},
		"catppuccin-mocha": {true, true},
		"github-dark":      {false, true},
		"github-light":     {false, true},
		"gitlab-dark-grey": {true, false},
		"gitlab-light":     {true, true},
		"gruvbox-dark":     {true, false},
		"gruvbox-light":    {true, true},
		"horizon":          {true, false},
		"nord":             {false, true},
		"nord-light":       {false, true},
		"nord-wave":        {true, true},
		"rose-pine":        {true, true},
		"rose-pine-dawn":   {false, false},
		"tokyo-night":      {false, true},
		"tokyo-night-day":  {false, true},
	}
	if got, want := slices.Sorted(maps.Keys(tells)), slices.Sorted(slices.Values(theme.BuiltinSlugs())); !slices.Equal(got, want) {
		t.Fatalf("held are %q, want every built-in, %q", got, want)
	}
	for slug, want := range tells {
		th := themetest.Builtin(t, slug)
		for profile, want := range map[colorprofile.Profile]bool{
			colorprofile.Unknown: true, colorprofile.TrueColor: true,
			colorprofile.ANSI256: want.in256, colorprofile.ANSI: want.in16,
			colorprofile.ASCII: false, colorprofile.NoTTY: false,
		} {
			if got := th.TintTells(profile); got != want {
				t.Errorf("%s in %s: TintTells() = %v, want %v", slug, profile, got, want)
			}
		}
	}
}

func TestAFaintTintTellsNothingInFullColour(t *testing.T) {
	th := themetest.DefaultDark(t)
	th.BgSelection.Value = "#0D0E17" // 1.02 against the canvas.
	if th.TintTells(colorprofile.TrueColor) {
		t.Error("TintTells() = true, want false")
	}
}
