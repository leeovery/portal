package tui

import (
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/theme"
)

type modalState int

const (
	modalNone modalState = iota
	modalKillConfirm
	modalKillSeveral
	modalSignpost
	modalSnooze
	modalSnoozeSeveral
	modalRename
	modalNewSession
	modalAgents
	modalEditProject
	modalGroups
	modalEditGroup
	modalLinkFolder
	modalRemove
	modalThemes
	modalHelp
)

// Centring only — the outer fillCanvas wrap in View() paints the backdrop.
func placeModalOnClearedCanvas(panel string, width, height int) string {
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, panel)
}

// modalRoom is the most rows a modal takes in a content region height rows
// tall: it keeps clear of the region's first and last rows, where the page's
// header and footer sit, so however short the terminal it reaches neither.
func modalRoom(height int) int {
	return height - 2
}

// renderModalPanel is the layout's panel fitted to the room a modal has, its
// scrolling rows offset rows down.
func renderModalPanel(layout panelLayout, offset, height int, th theme.Theme, colourless bool) string {
	return renderFittedPanel(layout, modalRoom(height), offset, th.Border, th, colourless)
}

// placeModal centres the layout's panel, as renderModalPanel draws it.
func placeModal(layout panelLayout, offset, width, height int, th theme.Theme, colourless bool) string {
	return placeModalOnClearedCanvas(renderModalPanel(layout, offset, height, th, colourless), width, height)
}

func renderHelpModalOnClearedCanvas(entries []keymapEntry, legend []helpLegendEntry, offset, width, height int, th theme.Theme, colourless bool) string {
	return placeModalOnClearedCanvas(renderHelpPanel(entries, legend, offset, height, th, colourless), width, height)
}

// renderHelpPanel is the help modal's panel, fitted to a content region height rows
// tall. The title names the scroll keys only where the body scrolls in the room.
func renderHelpPanel(entries []keymapEntry, legend []helpLegendEntry, offset, height int, th theme.Theme, colourless bool) string {
	layout := helpModalLayout(entries, legend, false, th, colourless)
	if layout.rows() > modalRoom(height) {
		layout = helpModalLayout(entries, legend, true, th, colourless)
	}
	return renderModalPanel(layout, offset, height, th, colourless)
}

func renderKillModalOnClearedCanvas(s Session, fromInside, woken bool, width, height int, th theme.Theme, colourless bool) string {
	return placeConfirmation(killModalSpec(s, fromInside, woken), width, height, th, colourless)
}

func renderRenameModalOnClearedCanvas(input textinput.Model, oldName string, width, height int, th theme.Theme, colourless bool) string {
	return placeModal(renameModalLayout(input, oldName, width, th, colourless), 0, width, height, th, colourless)
}

func (m Model) updateModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok && keyIsCtrlC(keyMsg) {
		return m.quit()
	}

	if kind, ok := cardOf(m.modal); ok {
		return kind.update(m, msg)
	}
	switch m.modal {
	case modalKillConfirm:
		return m.updateKillConfirmModal(msg)
	case modalSignpost:
		return m.updateSignpost(msg)
	case modalSnooze:
		return m.updateSnoozeModal(msg)
	case modalKillSeveral, modalSnoozeSeveral:
		return m.updateSeveral(msg)
	case modalRename:
		return m.updateRenameModal(msg)
	case modalHelp:
		return m.updateHelpModal(msg)
	default:
		return m, nil
	}
}
