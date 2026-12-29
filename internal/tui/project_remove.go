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

// askRemoveProject asks, over p's own card, before it goes.
func (m Model) askRemoveProject(p project.Project) (tea.Model, tea.Cmd) {
	if m.projectStore == nil {
		return m, nil
	}
	store := m.projectStore
	r := projectRemoval(p, m.shortDir(p.Path))
	r.show = func(c project.Catalog, _ func(string) string) project.Catalog { return c.Removed(p.Path) }
	r.remove = func() error {
		if err := store.Remove(p.Path, "tui"); err != nil {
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
