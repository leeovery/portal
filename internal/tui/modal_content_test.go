package tui

import (
	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
)

// Each modal's panel whole, however short the terminal: the picker draws it
// fitted to its room, through placeModal.

func joinedPanel(compartments [][]string, border theme.Token, th theme.Theme, colourless bool) string {
	rows, _ := framedPanelRows(compartments, border, th, colourless)
	return lipgloss.JoinVertical(lipgloss.Left, rows...)
}

func renderKillModalContent(name string, fromInside bool, th theme.Theme, colourless bool) string {
	return renderDestructiveConfirm(killModalSpec(Session{Name: name}, fromInside, false), th, colourless)
}

func renderDestructiveConfirm(spec destructiveConfirmSpec, th theme.Theme, colourless bool) string {
	return joinedPanel(destructiveConfirmLayout(spec, 120, 40, th, colourless).compartments, th.Border, th, colourless)
}

func renderRemoveModalContent(name, path string, th theme.Theme, colourless bool) string {
	return renderDestructiveConfirm(projectRemoval(project.Project{Name: name}, path).spec(), th, colourless)
}

func renderRenameModalContent(input textinput.Model, oldName string, th theme.Theme, colourless bool) string {
	return joinedPanel(renameModalLayout(input, oldName, 120, th, colourless).compartments, th.Border, th, colourless)
}

func helpModalBody(entries []keymapEntry, th theme.Theme, colourless bool) string {
	return lipgloss.JoinVertical(lipgloss.Left, helpModalBodyRows(entries, th, colourless)...)
}
