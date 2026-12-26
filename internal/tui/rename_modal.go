package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

const (
	renameTitle      = "Rename session"
	renameFieldLabel = "NEW NAME"
	renameWasPrefix  = "was: "

	// Anchors the panel's body width so the panel size is stable regardless of
	// value/old-name length.
	renameInputInnerWidth = 44

	renameKeyConfirm   = "⏎"
	renameLabelConfirm = "rename"
	renameKeyCancel    = "esc"
	renameLabelCancel  = "cancel"
)

// renameModalLayout is the modal's panel: its title and key hints hold still,
// and its body scrolls.
func renameModalLayout(input textinput.Model, oldName string, th theme.Theme, colourless bool) panelLayout {
	header := []string{renameModalHeaderRow(th, colourless)}
	body := renameModalBodyRows(input, oldName, th, colourless)
	footer := []string{renameModalFooterRow(th, colourless)}
	return panelLayout{compartments: [][]string{header, body, footer}, head: 1, foot: 1}
}

// Always editing — there is no navigate state — so the badge always shows.
func renameModalHeaderRow(th theme.Theme, colourless bool) string {
	title := headerStyle(th.TextPrimary, th, colourless).Bold(true).Render(renameTitle)
	badge := headerStyle(th.AccentAttention, th, colourless).Bold(true).Render(editModeIndicator)
	gap := spaces(renamePanelContentWidth() - lipgloss.Width(title) - lipgloss.Width(badge))
	return title + headerCanvasBg(th, colourless).Render(gap) + badge
}

// The input box is the widest body element and anchors the panel width, so the
// header pinned to this width matches the box edge.
func renamePanelContentWidth() int {
	return renameInputInnerWidth + 2
}

func renameModalBodyRows(input textinput.Model, oldName string, th theme.Theme, colourless bool) []string {
	rows := []string{renameModalLabelRow(th, colourless)}
	rows = append(rows, renameModalInputBoxRows(input, th, colourless)...)
	rows = append(rows, renameModalWasRow(oldName, th, colourless))
	return rows
}

func renameModalLabelRow(th theme.Theme, colourless bool) string {
	return headerStyle(th.AccentPrimary, th, colourless).Render(renameFieldLabel)
}

func renameModalInputBoxRows(input textinput.Model, th theme.Theme, colourless bool) []string {
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, boxPad).Width(renameInputInnerWidth)
	if !colourless {
		box = box.BorderForeground(th.AccentAttention.Color())
	}
	return strings.Split(box.Render(renameInputView(input, th, colourless)), "\n")
}

// Mutates only Prompt and Styles on the value copy. Blink is off so a captured
// frame is deterministic.
func renameInputView(input textinput.Model, th theme.Theme, colourless bool) string {
	input.Prompt = ""
	styles := input.Styles()
	if colourless {
		styles.Focused.Text = lipgloss.NewStyle()
		styles.Cursor.Color = lipgloss.NoColor{}
		styles.Cursor.Blink = false
		input.SetStyles(styles)
		return input.View()
	}
	styles.Focused.Text = lipgloss.NewStyle().Foreground(th.TextPrimary.Color())
	styles.Cursor.Color = th.AccentAttention.Color()
	styles.Cursor.Blink = false
	input.SetStyles(styles)
	return input.View()
}

// Truncated within the budget left by the prefix so a long name never overflows.
func renameModalWasRow(oldName string, th theme.Theme, colourless bool) string {
	nameBudget := max(renameInputInnerWidth-lipgloss.Width(renameWasPrefix), 1)
	name := ansi.Truncate(oldName, nameBudget, "…")
	return headerStyle(th.TextMuted, th, colourless).Render(renameWasPrefix + name)
}

func renameModalFooterRow(th theme.Theme, colourless bool) string {
	return renderConfirmCancelFooter(renameKeyConfirm, renameLabelConfirm, renameKeyCancel, renameLabelCancel, th, colourless)
}

func (m Model) handleRenameKey() (tea.Model, tea.Cmd) {
	si, ok := m.chosenSession()
	if !ok {
		return m, nil
	}
	if m.sessionLabeller == nil {
		return m, nil
	}
	m.modal = modalRename
	m.renameTarget = si.Session
	ti := textinput.New()
	// No inline prompt: the modal renders its own labelled input box, so a
	// prompt here would double up inside it.
	ti.Prompt = ""
	ti.SetValue(m.renameTarget.DisplayName())
	ti.Focus()
	m.renameInput = ti
	return m, nil
}

func (m Model) updateRenameModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if ok {
		switch keyMsg.Code {
		case tea.KeyEnter:
			name, label := m.renameTarget.Name, m.renameInput.Value()
			m.modal = modalNone
			m.renameTarget = Session{}
			m.forgetPictures()
			return m, m.actAndRefresh(func() error { return m.sessionLabeller.SetLabel(name, label) })
		case tea.KeyEscape:
			m.modal = modalNone
			m.renameTarget = Session{}
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.renameInput, cmd = m.renameInput.Update(msg)
	return m, cmd
}
