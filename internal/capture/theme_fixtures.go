package capture

import (
	"fmt"
	"maps"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/theme"
)

// Never resolved, opened or stat'ed; shared so no fixture invents a second one.
const themesDirPath = fixtureHome + "/.config/portal/themes"

// The user's own themes, beside the built-ins, and named as none of them is.
const (
	ownLightTheme = "paper-lantern"
	brokenTheme   = "midnight-harbour"
)

func themesDir(entries ...theme.Entry) *theme.Enumeration {
	return &theme.Enumeration{Entries: entries, DirPath: themesDirPath}
}

func themeEntry(slug string) theme.Entry {
	filename := slug + theme.FileExtension
	return theme.Entry{Path: themesDirPath + "/" + filename, Filename: filename, Slug: slug}
}

// usableTheme is a file of the user's own that holds the palette of the built-in like.
func usableTheme(slug, like string) theme.Entry {
	entry := themeEntry(slug)
	entry.Theme = maps.Collect(builtins())[like]
	return entry
}

func unusableTheme(slug string, why theme.Rejection) theme.Entry {
	entry := themeEntry(slug)
	entry.Rejection = &why
	return entry
}

// themesFixture is the themes card over the list, with keys picked, on the theme of the
// frames, which stands for the one in force.
func themesFixture(name string, keys theme.RawKeys, dir *theme.Enumeration) *Fixture {
	fx := sessionsFewFixture()
	fx.name, fx.themeKeys, fx.themes = name, keys, dir
	fx.captureKeys = []tea.KeyPressMsg{keyRune('t')}
	return fx
}

func at(fx *Fixture, size string, terminal Size) *Fixture {
	fx.name, fx.frame = fx.name+"-"+size, terminal
	return fx
}

func atPhone(fx *Fixture) *Fixture  { return at(fx, "phone", phoneSize) }
func atNarrow(fx *Fixture) *Fixture { return at(fx, "narrow", Size{Width: 50, Height: 30}) }

func themesPairFixture() *Fixture {
	keys := theme.RawKeys{Light: ownLightTheme, Dark: FramesThemeSlug}
	return themesFixture("themes-pair", keys, themesDir(usableTheme(ownLightTheme, theme.StarterLightSlug)))
}

func themesPairPhoneFixture() *Fixture  { return atPhone(themesPairFixture()) }
func themesPairNarrowFixture() *Fixture { return atNarrow(themesPairFixture()) }

// The built-ins alone, one of them fixed over a pair.
func themesFixedFixture() *Fixture {
	return themesFixture("themes-fixed", theme.RawKeys{Theme: FramesThemeSlug, Light: theme.StarterLightSlug, Dark: "nord"}, themesDir())
}

func themesFixedPhoneFixture() *Fixture  { return atPhone(themesFixedFixture()) }
func themesFixedNarrowFixture() *Fixture { return atNarrow(themesFixedFixture()) }

// Files that can't be used, one of them picked for dark, whose starter stands in for it.
func themesUnusableFixture() *Fixture {
	badName := theme.Entry{
		Path: themesDirPath + "/My Gorgeous Midnight Palette.theme", Filename: "My Gorgeous Midnight Palette.theme",
		Rejection: &theme.Rejection{Reason: theme.ReasonBadName, BadNameCause: theme.BadNameSlug},
	}
	keys := theme.RawKeys{Light: theme.StarterLightSlug, Dark: brokenTheme}
	return themesFixture("themes-unusable", keys, themesDir(
		unusableTheme("aurora-glow", theme.Rejection{Reason: theme.ReasonBadSyntax, Line: 12, Detail: "quoted value"}),
		badName,
		unusableTheme(brokenTheme, theme.Rejection{Reason: theme.ReasonBadColour, Line: 7, Detail: "text.primary = #12345"}),
	))
}

func themesUnusablePhoneFixture() *Fixture  { return atPhone(themesUnusableFixture()) }
func themesUnusableNarrowFixture() *Fixture { return atNarrow(themesUnusableFixture()) }

// The user's own themes can't be read, so those picked from among them can't be used.
func themesUnreadableFixture() *Fixture {
	keys := theme.RawKeys{Light: ownLightTheme, Dark: brokenTheme}
	return themesFixture("themes-unreadable", keys, &theme.Enumeration{DirUnusable: true, DirPath: themesDirPath})
}

// More themes than the screen has rows for, the highlight on the last of the dark ones.
func themesLongFixture() *Fixture {
	var own []theme.Entry
	for i := range 30 {
		own = append(own, usableTheme(fmt.Sprintf("harbour-%02d", i+1), theme.StarterDarkSlug))
	}
	return themesFixture("themes-long", theme.RawKeys{Theme: FramesThemeSlug}, themesDir(own...))
}

// themesAskedFixture is the card come up by itself as the picker opens, keys being
// what is picked, in a dark terminal with somewhere to save a theme.
func themesAskedFixture(name string, keys theme.RawKeys) *Fixture {
	fx := themesFixture(name, keys, themesDir(usableTheme(ownLightTheme, theme.StarterLightSlug)))
	dark := theme.MemberDark
	fx.terminal, fx.captureKeys = &dark, nil
	return fx
}

// The first time of all, nothing being picked.
func themesFirstFixture() *Fixture { return themesAskedFixture("themes-first", theme.RawKeys{}) }

func themesFirstPhoneFixture() *Fixture  { return atPhone(themesFirstFixture()) }
func themesFirstNarrowFixture() *Fixture { return atNarrow(themesFirstFixture()) }

// A theme picked for light alone.
func themesMissingFixture() *Fixture {
	return themesAskedFixture("themes-missing", theme.RawKeys{Light: ownLightTheme})
}

func themesMissingPhoneFixture() *Fixture  { return atPhone(themesMissingFixture()) }
func themesMissingNarrowFixture() *Fixture { return atNarrow(themesMissingFixture()) }

// A theme that couldn't be saved.
func themesRefusedFixture() *Fixture {
	keys := theme.RawKeys{Light: ownLightTheme, Dark: FramesThemeSlug}
	fx := themesAskedFixture("themes-refused", keys)
	fx.captureKeys = []tea.KeyPressMsg{keyRune('t'), keyEnter()}
	return fx
}
