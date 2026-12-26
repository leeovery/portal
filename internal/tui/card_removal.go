package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
)

const removalConfirmKey = "y"

// removal is what a prompt asks to remove, and how. Its name is one line's text.
type removal struct {
	title, name, consequence, label string
	// of is said under its name, telling it from another of that name: a project's
	// folder. Empty, it has no row.
	of string
	// show takes it off a catalog, and remove away, its error the user's to read.
	show   func(c project.Catalog, key func(string) string) project.Catalog
	remove func() error
	// ownCard is that the card asked from is its own, which goes with it.
	ownCard bool
}

func (r removal) spec(th theme.Theme, colourless bool) destructiveConfirmSpec {
	spec := destructiveConfirmSpec{
		title:        r.title,
		targetName:   r.name,
		consequence:  r.consequence,
		confirmKey:   removalConfirmKey,
		confirmLabel: r.label,
	}
	if r.of != "" {
		spec.extraBodyRows = []string{removalOfRow(r.of, th, colourless)}
	}
	return spec
}

func removalOfRow(of string, th theme.Theme, colourless bool) string {
	return headerStyle(th.TextMuted, th, colourless).Render(ansi.Truncate(oneLine(of), destructiveBodyWidth, "…"))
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
		cmd := m.closeCard()
		if asked.ownCard {
			cmd = tea.Batch(cmd, m.closeCard())
		}
		saved := m.saveProjects(act{asked.name, "removing", "removed"}, asked.show, asked.remove)
		return m, tea.Batch(cmd, saved)
	case keyIsCode(pressed, tea.KeyEscape):
		cmd := m.closeCard()
		return m, cmd
	}
	return m, nil
}
