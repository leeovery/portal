package capture

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/sourceguardtest"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
	"github.com/leeovery/portal/internal/tui"
)

func themesFixtureNames(t *testing.T) []string {
	t.Helper()
	names := slices.DeleteFunc(FixtureNames(), func(name string) bool { return !strings.HasPrefix(name, "themes-") })
	if len(names) == 0 {
		t.Fatal("no fixture draws the themes")
	}
	return names
}

func fixtureNamed(t *testing.T, name string) *Fixture {
	t.Helper()
	fx, err := FixtureByName(name)
	if err != nil {
		t.Fatal(err)
	}
	return fx
}

// The card is drawn in the --theme given and no other, whatever it marks, and the same
// under each, and reads and writes no config.
func TestTheThemesFixturesAreDrawnInTheThemeGiven(t *testing.T) {
	const decoy = "decoy-drop-in"
	first, second := themetest.Builtin(t, "nord"), themetest.StarterLight(t)
	for _, name := range themesFixtureNames(t) {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, decoy+theme.FileExtension), themetest.Body(), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PORTAL_THEMES_DIR", dir)
			t.Setenv("PORTAL_CONFIG_FILE", filepath.Join(dir, "config.json"))
			size := drawingNamed(t, name).Size()
			draw := func(th, other theme.Theme) string {
				frame := drawingNamed(t, name).Frame(th, false, size)
				if !strings.Contains(frame, canvasSGR(th)) || strings.Contains(frame, canvasSGR(other)) {
					t.Errorf("it isn't drawn in the theme given alone:\n%s", ansi.Strip(frame))
				}
				return themetest.HighlightText(frame, th)
			}
			got, want := draw(first, second), draw(second, first)
			if got != want {
				t.Errorf("under one theme it reads\n%s\nand under the other\n%s", got, want)
			}
			if !strings.Contains(got, "╭") || strings.Contains(got, decoy) {
				t.Errorf("want the card, with nothing of the themes directory in it:\n%s", got)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
				t.Errorf("the directory holds %v (%v), want the decoy alone", entries, err)
			}
		})
	}
}

// canvasSGR is what sets th's canvas as a background.
func canvasSGR(th theme.Theme) string { return sgr(48, th.Canvas) }

// The fake goes by the rules of the real source but for what it resolves to, which is
// always the palette given: opening the card applies that.
func TestFakeThemeSourceResolvesToThePaletteGiven(t *testing.T) {
	palette := themetest.Builtin(t, "nord")
	fx := fixtureNamed(t, "themes-pair")
	source := fx.Deps(palette).ThemeSource
	enumeration, union := source.Open(fx.themeKeys)
	resolution, err := source.Resolve(enumeration, fx.themeKeys)
	if err != nil || resolution.Nomination.Constant() != palette || len(resolution.Slots) != 2 {
		t.Fatalf("it resolves to %+v (%v), want the palette given for both slots", resolution.Slots, err)
	}
	for _, slot := range resolution.Slots {
		if slot.Theme != palette {
			t.Errorf("slot %v reports canvas %s, want the palette given", slot.Slot, slot.Theme.Canvas.Value)
		}
	}
	palettes := map[string]theme.Theme{ownLightTheme: themetest.StarterLight(t)}
	maps.Insert(palettes, builtins())
	for _, row := range union.Rows {
		if row.Theme != palettes[row.Slug] {
			t.Errorf("the row of %s carries another palette than its own", row.Slug)
		}
	}
	if len(union.Rows) != len(palettes) {
		t.Errorf("it lists %d themes, want %d", len(union.Rows), len(palettes))
	}
}

// Saving a theme there writes nowhere, and says so.
func TestTheThemesFixturesSaveNothing(t *testing.T) {
	persister := fixtureNamed(t, "themes-refused").Deps(framesTheme(t)).ThemePersister
	if saved, err := persister.CommitThemes("nord", func(theme.RawKeys) theme.RawKeys {
		t.Error("it is asked for a change to save")
		return theme.RawKeys{}
	}); err == nil || saved != (theme.RawKeys{}) {
		t.Errorf("CommitThemes = %+v, %v, want it refused", saved, err)
	}
}

// What the card says is internal/tui's, so no fixture keeps words of its own.
func TestNoFixtureDeclaresWhatTheThemesSay(t *testing.T) {
	paths, err := sourceguardtest.PackageGoFiles(".", false)
	if err != nil || len(paths) == 0 {
		t.Fatalf("the package's sources: %v (%v)", paths, err)
	}
	words := regexp.MustCompile(`couldn't save theme|Pick your theme|One for dark|Your terminal is`)
	for _, path := range paths {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if found := words.Find(body); found != nil {
			t.Errorf("%s says %q", path, found)
		}
	}
	if frame := ansi.Strip(drawingNamed(t, "themes-refused").Frame(framesTheme(t), false, harnessSize)); !words.MatchString(frame) {
		t.Errorf("the words aren't on the screen either:\n%s", frame)
	}
}

// Moving the highlight previews each theme in its own palette.
func TestTheThemesFixturesPreviewEachTheme(t *testing.T) {
	var m tea.Model = fixtureNamed(t, "themes-pair").ModelAt(framesTheme(t), harnessSize.Width, harnessSize.Height)
	before := m.(tui.Model).View().BackgroundColor
	m, _ = m.Update(keyUp)
	if after := m.(tui.Model).View().BackgroundColor; sameColour(before, after) {
		t.Errorf("↑ leaves it on %v", after)
	}
}
