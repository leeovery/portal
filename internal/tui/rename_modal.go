package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/theme"
)

const (
	renameTitle      = "Rename session"
	renameFieldLabel = "NEW NAME"
	renameWasPrefix  = "was: "

	// The cells a row takes where the screen has room for them, whatever the names'
	// lengths, and what the input box leaves of a row at its right.
	renameBodyWidth  = 46
	renameBoxOutdent = 2

	renameKeyConfirm   = "⏎"
	renameLabelConfirm = "rename"
	renameKeyCancel    = "esc"
	renameLabelCancel  = "cancel"
)

// renameModalLayout is the modal's panel in a region width cells wide: its title and
// key hints hold still, and its body scrolls.
func renameModalLayout(input textinput.Model, oldName string, width int, th theme.Theme, colourless bool) panelLayout {
	room := promptRoom(renameBodyWidth, width)
	header := []string{renameModalHeaderRow(room, th, colourless)}
	body := renameModalBodyRows(input, oldName, room, th, colourless)
	hints := []footerHintGroup{{renameKeyConfirm, renameLabelConfirm}, {renameKeyCancel, renameLabelCancel}}
	footer := modalFooterRows(hints, room, th, colourless)
	return panelLayout{compartments: [][]string{header, body, footer}, head: 1, foot: 1}
}

// Always editing — there is no navigate state — so the badge always shows.
func renameModalHeaderRow(room int, th theme.Theme, colourless bool) string {
	title := headerStyle(th.TextPrimary, th, colourless).Bold(true).Render(renameTitle)
	badge := headerStyle(th.AccentAttention, th, colourless).Bold(true).Render(editModeIndicator)
	gap := spaces(max(room-lipgloss.Width(title)-lipgloss.Width(badge), 1))
	return cutCells(title+headerCanvasBg(th, colourless).Render(gap)+badge, room, "…")
}

func renameModalBodyRows(input textinput.Model, oldName string, room int, th theme.Theme, colourless bool) []string {
	rows := []string{renameModalLabelRow(th, colourless)}
	rows = append(rows, renameModalInputBoxRows(input, room, th, colourless)...)
	rows = append(rows, renameModalWasRow(oldName, room, th, colourless))
	return rows
}

func renameModalLabelRow(th theme.Theme, colourless bool) string {
	return headerStyle(th.AccentPrimary, th, colourless).Render(renameFieldLabel)
}

func renameModalInputBoxRows(input textinput.Model, room int, th theme.Theme, colourless bool) []string {
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, boxPad).Width(max(room-renameBoxOutdent, boxEdges+1))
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
func renameModalWasRow(oldName string, room int, th theme.Theme, colourless bool) string {
	nameBudget := max(room-renameBoxOutdent-lipgloss.Width(renameWasPrefix), 1)
	name := cutCells(oldName, nameBudget, "…")
	return headerStyle(th.TextMuted, th, colourless).Render(renameWasPrefix + name)
}

func (m Model) handleRenameKey() (tea.Model, tea.Cmd) {
	si, ok := m.chosenSession()
	if !ok {
		return m, nil
	}
	if m.sessionLabeller == nil {
		return m, nil
	}
	if a := m.ending(si.Session.Name, renameKey); a != nil {
		return m.sayEnding(a)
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
			s, label, labeller := m.renameTarget, m.renameInput.Value(), m.sessionLabeller
			m.modal = modalNone
			m.renameTarget = Session{}
			m.uncover()
			m.forgetPictures()
			rename := &sessionAct{underWay: underWay{act: act{s.DisplayName(), "renaming", "renamed"}}, session: s}
			return m.actOn(rename, func() error { return labeller.SetLabel(s.Name, label) })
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
