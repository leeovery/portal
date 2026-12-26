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
	modalTaken
	modalSnooze
	modalRename
	modalNewSession
	modalEditProject
	modalRemoveProject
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

// placeModal centres the layout's panel fitted to the room a modal has, its
// scrolling rows offset rows down.
func placeModal(layout panelLayout, offset, width, height int, th theme.Theme, colourless bool) string {
	panel := renderFittedPanel(layout, modalRoom(height), offset, th.Border, th, colourless)
	return placeModalOnClearedCanvas(panel, width, height)
}

// The title names the scroll keys only where the body scrolls in the room.
func renderHelpModalOnClearedCanvas(entries []keymapEntry, legend []helpLegendEntry, offset, width, height int, th theme.Theme, colourless bool) string {
	layout := helpModalLayout(entries, legend, false, th, colourless)
	if layout.rows() > modalRoom(height) {
		layout = helpModalLayout(entries, legend, true, th, colourless)
	}
	return placeModal(layout, offset, width, height, th, colourless)
}

func renderKillModalOnClearedCanvas(s Session, fromInside bool, width, height int, th theme.Theme, colourless bool) string {
	return placeModal(destructiveConfirmLayout(killModalSpec(s, fromInside), th, colourless), 0, width, height, th, colourless)
}

func renderRemoveModalOnClearedCanvas(name, path string, width, height int, th theme.Theme, colourless bool) string {
	return placeModal(destructiveConfirmLayout(removeModalSpec(name, path, th, colourless), th, colourless), 0, width, height, th, colourless)
}

func renderRenameModalOnClearedCanvas(input textinput.Model, oldName string, width, height int, th theme.Theme, colourless bool) string {
	return placeModal(renameModalLayout(input, oldName, th, colourless), 0, width, height, th, colourless)
}

// viewOverPage is the card or the prompt that stands in place of whatever page is
// open, false where none is.
func (m Model) viewOverPage() (string, bool) {
	switch m.modal {
	case modalNewSession:
		return m.viewCard(m.newSessionView(m.startFolders())), true
	case modalEditProject:
		return m.viewProjectCard(), true
	case modalRemoveProject:
		return renderRemoveModalOnClearedCanvas(m.removing.Name, m.removing.Path, m.contentWidth(), m.contentHeight(), m.themeState.active, m.colourless), true
	}
	return "", false
}

func (m Model) updateModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok && keyIsCtrlC(keyMsg) {
		return m, tea.Quit
	}

	switch m.modal {
	case modalKillConfirm:
		return m.updateKillConfirmModal(msg)
	case modalTaken:
		return m.updateTakenModal(msg)
	case modalSnooze:
		return m.updateSnoozeModal(msg)
	case modalRename:
		return m.updateRenameModal(msg)
	case modalNewSession:
		return m.updateNewSession(msg)
	case modalEditProject:
		return m.updateEditProjectModal(msg)
	case modalRemoveProject:
		return m.updateRemoveProjectModal(msg)
	case modalHelp:
		return m.updateHelpModal(msg)
	default:
		return m, nil
	}
}
