package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/theme"
)

// This file is all there is of what the themes card does to the setting: what Return
// does and is called, how each theme set is marked, and what is saved.

// themeUse is what Return does with a theme.
type themeUse int

const (
	// pickTheme has it be the pair's for the mode it suits.
	pickTheme themeUse = iota
	// fixTheme has it be the one theme, whatever the terminal is, over the pair.
	fixTheme
	// unfixTheme has the pair in force again, it being the pair's for the mode it suits.
	unfixTheme
)

// useOf is what Return does with t under keys.
func useOf(keys theme.RawKeys, t theme.Row) themeUse {
	fixed := keys.Theme
	switch {
	case fixed != "" && fixed == t.Slug:
		return unfixTheme
	case fixed != "" || keys.For(t.Theme.Mode()) == t.Slug:
		return fixTheme
	}
	return pickTheme
}

// change is what u does to the setting with t. It leaves alone what it isn't of, since
// another Portal may have saved that meanwhile, and leaves no pair with a half to pick.
func (u themeUse) change(t theme.Row) func(theme.RawKeys) theme.RawKeys {
	return func(saved theme.RawKeys) theme.RawKeys {
		switch u {
		case fixTheme:
			return saved.Fixed(t.Slug)
		case unfixTheme:
			saved = saved.Unfixed()
		}
		return saved.With(t.Theme.Mode(), t.Slug).WithStarters()
	}
}

func (u themeUse) called(t theme.Row) string {
	mode := "dark"
	if t.Theme.Mode() == theme.MemberLight {
		mode = "light"
	}
	switch u {
	case fixTheme:
		return "make fixed"
	case unfixTheme:
		return mode + " only"
	}
	return "use for " + mode
}

// themesKeys is the bottom line: what Return does to the theme highlighted, then the
// arrows, the first to go as the card narrows.
func (m Model) themesKeys() []keymapEntry {
	keys := []keymapEntry{{Key: "↑↓", Action: "move"}, {Key: "esc", Action: "done"}}
	if t, on := m.themes.highlighted(); on {
		keys = append([]keymapEntry{{Key: "⏎", Action: useOf(m.themeState.keys, t).called(t)}}, keys...)
	}
	return keys
}

const pickedMark = "●"

func markOf(b theme.Badge) string {
	switch b {
	case theme.BadgeConstant:
		return pickedMark + " fixed"
	case theme.BadgeLight:
		return pickedMark + " light"
	case theme.BadgeDark:
		return pickedMark + " dark"
	case theme.BadgeBoth:
		return pickedMark + " both"
	}
	return ""
}

// setTheme is Return on t. The setting is then what the file holds, so that the marks
// are, and one that can't be saved moves none. Nor is what is set applied: the screen
// goes on previewing the one highlighted.
func (m *Model) setTheme(t theme.Row) {
	m.themes.pressed = true
	if m.themeState.persister == nil {
		return
	}
	if !m.saveThemes(t.Slug, useOf(m.themeState.keys, t).change(t)) {
		m.themes.note = cardNote{text: themeNotSaved, amiss: true}
		return
	}
	m.themeState.commitFailed = false
}

// saveThemes saves the setting as to makes it, slug being the theme that is for,
// reporting whether it landed. One that didn't is said again as the card closes.
func (m *Model) saveThemes(slug string, to func(theme.RawKeys) theme.RawKeys) bool {
	saved, err := m.themeState.persister.CommitThemes(slug, to)
	if err != nil {
		m.themeState.commitFailed = true
		return false
	}
	wasFixed := m.themeState.keys.Theme != ""
	m.themeState.keys = saved
	m.themes.union = m.themeState.source.Reassemble(m.themes.enumeration, saved)
	if resolution, err := m.themeState.source.Resolve(m.themes.enumeration, saved); err == nil {
		m.themeState.nomination = resolution.Nomination
	}
	if wasFixed && saved.Theme == "" {
		m.loadPair(slug)
	}
	return true
}

// loadPair has the terminal's answer, which one theme fixed had no use of, say which of
// the pair is in force, and the log say that the half of it that wasn't slug was loaded.
// That comes first, since which half is in force must not hang on whether the other's
// file loads.
func (m *Model) loadPair(slug string) {
	m.themeState.adoptRetainedReply()
	slot := theme.SlotLight
	if m.themeState.keys.Light == slug {
		slot = theme.SlotDark
	}
	_ = m.themeState.source.LoadSlot(m.themes.enumeration, slot, m.themeState.keys)
}

// keepStarters saves the starter of each mode with nothing saved, as a card that opened
// by itself closes with none picked on it, so that nobody is asked twice.
func (m *Model) keepStarters() {
	if m.themes.why == "" || m.themes.pressed {
		return
	}
	m.saveThemes("", func(saved theme.RawKeys) theme.RawKeys {
		if saved.Theme != "" {
			return saved
		}
		return saved.WithStarters()
	})
}

const (
	themeNotSaved = "couldn't save theme"
	// The band draws the ⚠ of a warning itself.
	themeNotSavedFlash  = "theme not saved — see portal.log"
	themesNoColourFlash = "theme picker needs colour — NO_COLOR is set"
)

// reportUnsaved says a theme wasn't saved as the card closes, if none has been since, as
// the screen goes back to what is set. The card's own word of it went with the next key.
func (m *Model) reportUnsaved() tea.Cmd {
	if !m.themeState.commitFailed {
		return nil
	}
	m.themeState.commitFailed = false
	return m.setFlash(themeNotSavedFlash)
}

const (
	firstThemesTitle = "Pick your theme"
	firstThemesWhy   = "One for dark and one for light."
	darkThemeWhy     = "Your terminal is dark now. Pick a theme for it."
	lightThemeWhy    = "Your terminal is light now. Pick a theme for it."
)

// askedThemes is the card come up by itself for want of a theme for mode in keys.
func askedThemes(keys theme.RawKeys, mode theme.Member) themesCard {
	switch {
	case !keys.Picked(mode.Opposite()):
		return themesCard{title: firstThemesTitle, why: firstThemesWhy}
	case mode == theme.MemberLight:
		return themesCard{why: lightThemeWhy}
	}
	return themesCard{why: darkThemeWhy}
}
