package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
)

const (
	removeTitle       = "Remove project?"
	removeConsequence = "Removes its name and group from Portal. Its aliases, your sessions and your files stay."

	removeKeyConfirm   = "y"
	removeLabelConfirm = "remove"
)

func removeModalSpec(name, path string, th theme.Theme, colourless bool) destructiveConfirmSpec {
	return destructiveConfirmSpec{
		title:         removeTitle,
		targetName:    name,
		extraBodyRows: []string{removeModalPathRow(path, th, colourless)},
		consequence:   removeConsequence,
		confirmKey:    removeKeyConfirm,
		confirmLabel:  removeLabelConfirm,
	}
}

func removeModalPathRow(path string, th theme.Theme, colourless bool) string {
	visible := ansi.Truncate(path, destructiveBodyWidth, "…")
	return headerStyle(th.TextMuted, th, colourless).Render(visible)
}

// removeAndRefreshProjects removes p, then reads the projects again whatever its
// outcome.
func (m Model) removeAndRefreshProjects(p project.Project) tea.Cmd {
	return func() tea.Msg {
		err := m.projectStore.Remove(p.Path, "cli")
		if err != nil {
			err = fmt.Errorf("couldn't remove project %s: %w", p.Name, err)
		}
		return m.readProjects(err)
	}
}

func (m Model) handleDeleteProjectKey() (tea.Model, tea.Cmd) {
	pi, ok := m.chosenProject()
	if !ok {
		return m, nil
	}
	return m.askRemoveProject(pi.Project)
}

// askRemoveProject asks before p goes, over whatever is open, which Esc goes back
// to.
func (m Model) askRemoveProject(p project.Project) (tea.Model, tea.Cmd) {
	if m.projectStore == nil {
		return m, nil
	}
	m.removing, m.removeFrom = p, m.modal
	m.modal = modalRemoveProject
	return m, nil
}

func (m Model) updateRemoveProjectModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	pressed, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch {
	case isRuneKey(pressed, removeKeyConfirm):
		gone := m.removing
		m.modal, m.removing = m.removeFrom, project.Project{}
		if m.modal == modalEditProject {
			m.leaveProjectCard()
		}
		return m, m.removeAndRefreshProjects(gone)
	case keyIsCode(pressed, tea.KeyEscape):
		m.modal, m.removing = m.removeFrom, project.Project{}
	}
	return m, nil
}
