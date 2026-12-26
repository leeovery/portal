package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

const removalConfirmKey = "y"

// removal is what a prompt asks to remove, and how.
type removal struct {
	title, name, consequence, label string
	// of is what names it to the store, and is said under its name: a project's
	// folder.
	of string
	// remove takes it away, and its error is the user's to read.
	remove func() error
	// ownCard is that the card asked from is its own, which goes with it.
	ownCard bool
}

func (r removal) spec(th theme.Theme, colourless bool) destructiveConfirmSpec {
	return destructiveConfirmSpec{
		title:         r.title,
		targetName:    r.name,
		extraBodyRows: []string{removalOfRow(r.of, th, colourless)},
		consequence:   r.consequence,
		confirmKey:    removalConfirmKey,
		confirmLabel:  r.label,
	}
}

func removalOfRow(of string, th theme.Theme, colourless bool) string {
	return headerStyle(th.TextMuted, th, colourless).Render(ansi.Truncate(of, destructiveBodyWidth, "…"))
}

// askRemoval asks before what r names goes, over whatever is open, which Esc goes
// back to.
func (m Model) askRemoval(r removal) (tea.Model, tea.Cmd) {
	m.removing = r
	m.openCard(modalRemove)
	return m, nil
}

func (m Model) viewRemoval() string {
	th := m.themeState.active
	return placeModal(destructiveConfirmLayout(m.removing.spec(th, m.colourless), th, m.colourless), 0, m.contentWidth(), m.contentHeight(), th, m.colourless)
}

func (m Model) updateRemoval(msg tea.Msg) (tea.Model, tea.Cmd) {
	pressed, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	asked := m.removing
	switch {
	case isRuneKey(pressed, removalConfirmKey):
		m.removing = removal{}
		cmd := m.closeCard()
		if asked.ownCard {
			cmd = tea.Batch(cmd, m.closeCard())
		}
		return m, tea.Batch(cmd, m.removeThenRead(asked))
	case keyIsCode(pressed, tea.KeyEscape):
		m.removing = removal{}
		return m, m.closeCard()
	}
	return m, nil
}

// removeThenRead removes what was asked, then reads the projects again whatever
// its outcome.
func (m Model) removeThenRead(asked removal) tea.Cmd {
	return func() tea.Msg { return m.readProjects(asked.remove()) }
}
