package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

const (
	removalConfirmKey = "y"
	groupGoneAlready  = "%s has gone already"
)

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
	// folds is underWay's.
	folds func(folds) folds
	// gone is that the group has gone since. Another may come to have its name, and
	// the prompt asks of none of that one.
	gone bool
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
	if r.group != "" && m.refusedForName() {
		return m, nil
	}
	m.removing = r
	m.openCard(modalRemove)
	return m, nil
}

// followRemoval has the prompt know once its group has gone.
func (m *Model) followRemoval() {
	if r := &m.removing; r.group != "" {
		_, there := groupIn(m.catalog, r.group)
		r.gone = r.gone || !there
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
		if asked.gone {
			return m, tea.Batch(cmd, m.sayFailed(fmt.Errorf(groupGoneAlready, asked.name)))
		}
		if asked.group != "" && m.refusedForName() {
			return m, cmd
		}
		save := &underWay{act: act{asked.name, "removing", "removed"}, show: asked.show, folds: asked.folds}
		return m, tea.Batch(cmd, m.save(save, asked.remove))
	case keyIsCode(pressed, tea.KeyEscape):
		cmd := m.closeCard()
		return m, cmd
	}
	return m, nil
}
