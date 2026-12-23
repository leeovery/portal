package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

const (
	deleteTitle       = "Delete project?"
	deleteConsequence = "Removes its name and tags from Portal. Its aliases, your sessions and your files stay."

	deleteKeyConfirm   = "y"
	deleteLabelConfirm = "delete"
)

func renderDeleteModalContent(name, path string, th theme.Theme, colourless bool) string {
	return renderDestructiveConfirm(deleteModalSpec(name, path, th, colourless), th, colourless)
}

func deleteModalSpec(name, path string, th theme.Theme, colourless bool) destructiveConfirmSpec {
	return destructiveConfirmSpec{
		title:         deleteTitle,
		targetName:    name,
		extraBodyRows: []string{deleteModalPathRow(path, th, colourless)},
		consequence:   deleteConsequence,
		confirmKey:    deleteKeyConfirm,
		confirmLabel:  deleteLabelConfirm,
	}
}

func deleteModalPathRow(path string, th theme.Theme, colourless bool) string {
	visible := ansi.Truncate(path, destructiveBodyWidth, "…")
	return headerStyle(th.TextMuted, th, colourless).Render(visible)
}

// deleteAndRefreshProjects deletes the project at path, then reads the projects
// again whatever its outcome.
func (m Model) deleteAndRefreshProjects(path, name string) tea.Cmd {
	return func() tea.Msg {
		err := m.projectStore.Remove(path, "cli")
		if err != nil {
			err = fmt.Errorf("couldn't delete project %s: %w", name, err)
		}
		return m.readProjects(err)
	}
}

func (m Model) handleDeleteProjectKey() (tea.Model, tea.Cmd) {
	pi, ok := m.selectedProjectItem()
	if !ok {
		return m, nil
	}
	if m.projectStore == nil {
		return m, nil
	}
	m.modal = modalDeleteProject
	m.pendingDeletePath = pi.Project.Path
	m.pendingDeleteName = pi.Project.Name
	return m, nil
}

func (m Model) updateDeleteProjectModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}

	switch {
	case isRuneKey(keyMsg, "y"):
		path, name := m.pendingDeletePath, m.pendingDeleteName
		m.modal = modalNone
		m.pendingDeletePath = ""
		m.pendingDeleteName = ""
		return m, m.deleteAndRefreshProjects(path, name)
	case keyIsCode(keyMsg, tea.KeyEscape):
		m.modal = modalNone
		m.pendingDeletePath = ""
		m.pendingDeleteName = ""
		return m, nil
	}
	return m, nil
}
