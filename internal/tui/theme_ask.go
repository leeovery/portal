package tui

import (
	"charm.land/bubbles/v2/list"
	"github.com/leeovery/portal/internal/theme"
)

// WithThemesUnread is that the user's settings are there and can't be read, so nobody
// knows what was picked.
func WithThemesUnread(unread bool) Option {
	return func(m *Model) { m.themeState.unread = unread }
}

// WithThemesRefused is that an earlier picker of this run was ThemesRefused.
func WithThemesRefused(refused bool) Option {
	return func(m *Model) { m.themeState.refused = refused }
}

// ThemesRefused is whether a theme couldn't be saved in this run, so that the next picker
// asks for none: one that can't be saved would be asked for at every one.
func (m Model) ThemesRefused() bool { return m.themeState.refused }

// askAsOpened is askForTheme once, as the picker settles on what it opens with and knows
// the mode. Anything the user has done by then was meant for the list, so nothing comes
// between them and it.
func (m *Model) askAsOpened() {
	if m.themeState.askedAsOpened || !m.openingSettled || !m.modeResolved() {
		return
	}
	m.themeState.askedAsOpened = true
	if !m.begun {
		m.askForTheme()
	}
}

// askForTheme opens the themes if it is time to ask for one: nothing is saved for the
// mode in, a pick could be, and the list is up with nothing over it or under way. It is
// the card t opens, but for saying why it is up. Where another Portal has saved one since
// the setting was read, the screen is drawn in that instead.
func (m *Model) askForTheme() {
	mode := m.themeState.inForceMode()
	if !m.wantsTheme(mode) || !m.plainListUp() {
		return
	}
	if c := m.readThemes(); m.wantsTheme(mode) {
		c.title, c.why = askedThemes(m.themeState.keys, mode)
		m.openThemes(c)
	}
}

func (m Model) wantsTheme(mode theme.Member) bool {
	s := m.themeState
	saves := s.persister != nil && !s.unread && !s.refused
	return !m.colourless && s.source != nil && saves && !s.keys.Picked(mode)
}

// plainListUp is whether the list is up as the picker opens on it, with nothing the user
// asked for on it, over it or on its way.
func (m Model) plainListUp() bool {
	switch {
	case m.activePage != PageSessions || !m.openingSettled || m.leaving:
		return false
	case m.modal != modalNone || m.previewForm() == previewWhole || m.landingPending():
		return false
	case m.sessionList.FilterState() != list.Unfiltered || m.multiSelectMode || m.alone.on:
		return false
	}
	return m.opening.name == "" && len(m.starts) == 0 && !m.burstPending && m.failures.said() == ""
}
