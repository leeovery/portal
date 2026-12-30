package capture

import (
	"fmt"

	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/tui"
)

// fakeThemeSource is a themes directory as enumeration has it, by the rules of a real
// one, but for the theme in force, which is always palette: opening the card applies
// that, and any other would repaint a frame off its --theme. No method performs I/O.
type fakeThemeSource struct {
	palette     theme.Theme
	enumeration theme.Enumeration
}

var _ tui.ThemeSource = fakeThemeSource{}

func (f fakeThemeSource) Open(keys theme.RawKeys) (theme.Enumeration, theme.Union) {
	return f.enumeration, f.Reassemble(f.enumeration, keys)
}

// Reassemble is the production assembler's, never its Open: no directory is read here,
// and nothing logged.
func (f fakeThemeSource) Reassemble(e theme.Enumeration, keys theme.RawKeys) theme.Union {
	return theme.Assembler{Loader: theme.NewSilentLoader()}.Reassemble(e, keys)
}

func (f fakeThemeSource) Resolve(e theme.Enumeration, keys theme.RawKeys) (theme.Resolution, error) {
	setting, _ := theme.ResolveSetting(keys)
	resolution, err := theme.NewSilentLoader().ResolveNominationFrom(e, setting)
	if err != nil {
		return theme.Resolution{}, err
	}
	for i := range resolution.Slots {
		resolution.Slots[i].Theme = f.palette
	}
	resolution.Nomination = theme.ConstantNomination(f.palette)
	return resolution, nil
}

// There is nowhere to record a load.
func (f fakeThemeSource) LoadSlot(theme.Enumeration, theme.Slot, theme.RawKeys) error {
	return nil
}

// refusingThemePersister has somewhere to save a theme, so that one is asked for, and
// saves none.
type refusingThemePersister struct{}

func (refusingThemePersister) CommitThemes(string, func(theme.RawKeys) theme.RawKeys) (theme.RawKeys, error) {
	return theme.RawKeys{}, errThemeRefused
}

var errThemeRefused = fmt.Errorf("open %s/.config/portal/config.json: read-only file system", fixtureHome)

// previewingThemes is the source of a scenario drawn in palette that goes through the
// built-ins, and the keys it opens on: the built-in palette is, fixed, so the card marks
// it and opens on it, and Esc goes back to it. A palette that is no built-in marks
// none.
func previewingThemes(palette theme.Theme) (tui.ThemeSource, theme.RawKeys) {
	return fakeThemeSource{palette: palette, enumeration: *themesDir()}, theme.RawKeys{Theme: builtinSlugOf(palette)}
}

// builtinSlugOf is the slug of the built-in whose palette palette is, or empty
// for one that is no built-in.
func builtinSlugOf(palette theme.Theme) string {
	for slug, th := range builtins() {
		if th == palette {
			return slug
		}
	}
	return ""
}
