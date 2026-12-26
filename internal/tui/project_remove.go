package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

const (
	removeTitle       = "Remove project?"
	removeConsequence = "Removes its name and group from Portal. Its aliases, your sessions and your files stay."

	removeLabelConfirm = "remove"
)

func (m Model) handleDeleteProjectKey() (tea.Model, tea.Cmd) {
	pi, ok := m.chosenProject()
	if !ok {
		return m, nil
	}
	return m.askRemoveProject(pi.Project, false)
}

// askRemoveProject asks before p goes, ownCard being whether its own card asks.
func (m Model) askRemoveProject(p project.Project, ownCard bool) (tea.Model, tea.Cmd) {
	if m.projectStore == nil {
		return m, nil
	}
	r := projectRemoval(p, m.shortDir(p.Path))
	r.ownCard = ownCard
	r.show = func(c project.Catalog, _ func(string) string) project.Catalog { return c.Removed(p.Path) }
	r.remove = func() error {
		if err := m.projectStore.Remove(p.Path, "cli"); err != nil {
			return fmt.Errorf("couldn't remove project %s: %w", p.Name, err)
		}
		return nil
	}
	return m.askRemoval(r)
}

// projectRemoval asks to remove p, its folder said as path.
func projectRemoval(p project.Project, path string) removal {
	return removal{title: removeTitle, name: oneLine(p.Name), of: path, consequence: removeConsequence, label: removeLabelConfirm}
}
