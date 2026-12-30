package tui

import (
	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
)

// Each modal's panel whole, however short the terminal: the picker draws it
// fitted to its room, through placeModal.

func joinedPanel(compartments [][]string, border theme.Token, th theme.Theme, colourless bool) string {
	rows, _ := framedPanelRows(compartments, border, th, colourless)
	return lipgloss.JoinVertical(lipgloss.Left, rows...)
}

// endPromptContent is the prompt that ends s so, its agent at work.
func endPromptContent(way endWay, s Session, th theme.Theme, colourless bool) string {
	return renderDestructiveConfirm(endPrompt{way: way, session: s, work: agents.AtWork}.spec(120, th, colourless), th, colourless)
}

// drawnEndPrompt is that over a page width cells wide, without colour.
func drawnEndPrompt(way endWay, s Session, width int, th theme.Theme) string {
	return placeConfirmation(endPrompt{way: way, session: s, work: agents.AtWork}.spec(width, th, true), width, 40, th, true)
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
