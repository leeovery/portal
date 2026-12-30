package tui

import (
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

// quit is the one way out of the picker.
func (m Model) quit() (Model, tea.Cmd) {
	m.leaving = true
	return m, tea.Quit
}

// passes reports whether msg comes too late: with the picker on its way out, what is
// pressed is meant for whatever follows it, and an open or a start that ends would
// change where it goes. What is under way is told of once it has closed. The terminal's
// answers are still wanted, for its background to be put back, and so is a bootstrap's
// fatal, which is what Portal then ends with.
func (m Model) passes(msg tea.Msg) bool {
	switch msg.(type) {
	case tea.BackgroundColorMsg, uv.DarkColorSchemeEvent, uv.LightColorSchemeEvent, BootstrapFatalMsg:
		return false
	}
	return m.leaving
}
