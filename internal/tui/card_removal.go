package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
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
	// group is the group it is, empty for anything else.
	group string
	// ownCard is that the card asked from is its own, which goes with it.
	ownCard bool
}

func (r removal) spec() destructiveConfirmSpec {
	return destructiveConfirmSpec{
		title:        r.title,
		targetName:   r.name,
		under:        oneLine(r.of),
		consequence:  r.consequence,
		confirmKey:   removalConfirmKey,
		confirmLabel: r.label,
	}
}

// askRemoval asks before what r names goes, over whatever is open, which Esc goes
// back to.
func (m Model) askRemoval(r removal) (tea.Model, tea.Cmd) {
	m.removing = r
	m.openCard(modalRemove)
	return m, nil
}

// renameRemoval has the prompt ask of its group by the name it has now, or close
// where that has none.
func (m *Model) renameRemoval(n naming) {
	switch {
	case !project.SameGroup(m.removing.group, n.was):
	case n.now == "":
		m.closeCard()
	default:
		m.removing = m.groupRemoval(n.now)
	}
}

func (m Model) viewRemoval() string {
	return placeConfirmation(m.removing.spec(), m.contentWidth(), m.contentHeight(), m.themeState.active, m.colourless)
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
		saved := m.saveProjects(act{asked.name, "removing", "removed"}, asked.show, asked.remove, asked.group)
		return m, tea.Batch(cmd, saved)
	case keyIsCode(pressed, tea.KeyEscape):
		cmd := m.closeCard()
		return m, cmd
	}
	return m, nil
}
