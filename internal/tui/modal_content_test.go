package tui

import (
	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/theme"
)

// Each modal's panel whole, however short the terminal: the picker draws it
// fitted to its room, through placeModal.

func renderKillModalContent(name string, fromInside bool, th theme.Theme, colourless bool) string {
	return renderDestructiveConfirm(killModalSpec(Session{Name: name}, fromInside), th, colourless)
}

func renderDestructiveConfirm(spec destructiveConfirmSpec, th theme.Theme, colourless bool) string {
	return renderJoinedPanel(destructiveConfirmLayout(spec, th, colourless).compartments, th.Border, th, colourless)
}

func renderDeleteModalContent(name, path string, th theme.Theme, colourless bool) string {
	return renderDestructiveConfirm(deleteModalSpec(name, path, th, colourless), th, colourless)
}

func renderRenameModalContent(input textinput.Model, oldName string, th theme.Theme, colourless bool) string {
	return renderJoinedPanel(renameModalLayout(input, oldName, th, colourless).compartments, th.Border, th, colourless)
}

func (m Model) renderEditProjectContent() string {
	th := m.themeState.active
	return renderJoinedPanel(m.editModalLayout().compartments, th.Border, th, m.colourless)
}

func helpModalBody(entries []keymapEntry, th theme.Theme, colourless bool) string {
	return lipgloss.JoinVertical(lipgloss.Left, helpModalBodyRows(entries, th, colourless)...)
}
