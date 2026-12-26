package tui

import (
	"slices"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	projectCardTitle = "Edit project "
	projectCardWidth = 64
	projectBoxWidth  = 56

	editModeIndicator = "◉ EDIT MODE"

	editLabelName    = "NAME"
	editLabelAliases = "ALIASES"
	editLabelGroup   = "GROUP"

	editAddSlot = "+ add"
	editNewSlot = "+ new"
)

// The keys a project's card names, by what they are for.
var (
	typingKeys      = []keymapEntry{{Key: "⏎", Action: "save"}, {Key: "←→", Action: "cursor"}, {Key: "esc", Action: "discard"}}
	typingAliasKeys = []keymapEntry{{Key: "⏎", Action: "save, or delete if empty"}, {Key: "←→", Action: "cursor"}, {Key: "esc", Action: "discard"}}
	nameKeys        = []keymapEntry{{Key: "⏎", Action: "edit"}, {Key: "d", Action: "remove project"}, {Key: "⇥", Action: "next field"}, {Key: "esc", Action: "close"}}
	aliasKeys       = []keymapEntry{{Key: "⏎", Action: "edit"}, {Key: "x", Action: "remove"}, {Key: "←→", Action: "move"}, {Key: "⇥", Action: "next field"}, {Key: "esc", Action: "close"}}
	addAliasKeys    = []keymapEntry{{Key: "⏎", Action: "add"}, {Key: "←→", Action: "move"}, {Key: "⇥", Action: "next field"}, {Key: "esc", Action: "close"}}
	groupKeys       = []keymapEntry{{Key: "←→", Action: "choose"}, {Key: "f", Action: "use its folder"}, {Key: "⇥", Action: "next field"}, {Key: "esc", Action: "close"}}
	newGroupKeys    = []keymapEntry{{Key: "⏎", Action: "name it"}, {Key: "←→", Action: "choose"}, {Key: "⇥", Action: "next field"}, {Key: "esc", Action: "close"}}
)

func (m Model) projectCardKeys() []keymapEntry {
	typing := m.edit.mode == editModeEdit
	switch m.edit.focus {
	case editFieldAliases:
		switch {
		case typing:
			return typingAliasKeys
		case m.focusedOnChip():
			return aliasKeys
		}
		return addAliasKeys
	case editFieldGroup:
		switch {
		case typing:
			return typingKeys
		case m.edit.onNewGroup:
			return newGroupKeys
		}
		return groupKeys
	}
	if typing {
		return typingKeys
	}
	return nameKeys
}

func (m Model) viewProjectCard() string {
	pen := m.cardPen(projectCardWidth)
	return m.viewCard(pen.view(m.projectCard(pen), modalRoom(m.contentHeight())))
}

func (m Model) projectCard(pen cardPen) card {
	c := card{
		title: []inkedText{{bold(textPrimary), projectCardTitle}, {bold(accentPrimary), m.edit.project.Name}},
		note:  m.edit.note, keys: m.projectCardKeys(), airy: true,
	}
	if m.edit.mode == editModeEdit {
		c.badge = editModeIndicator
	}
	var rows []string
	for i, f := range []cardField{m.nameField(pen), m.aliasesField(pen), m.groupField(pen)} {
		if i > 0 {
			rows = append(rows, pen.says())
		}
		if editField(i) == m.edit.focus {
			c.from, c.to = len(rows)+f.from, len(rows)+f.to
		}
		rows = append(rows, f.rows...)
	}
	if m.edit.focus == editFieldGroup {
		c.to = len(rows)
	}
	c.rows, c.row = len(rows), func(i int) string { return rows[i] }
	return c
}

// cardField is a field's rows, its label first, and which of them must be in view
// while the keys are for it.
type cardField struct {
	rows     []string
	from, to int
}

func (m Model) labelled(pen cardPen, label string, field editField, rows []string, from, to int) cardField {
	i := plain(textMuted)
	if m.edit.focus == field {
		i = bold(accentPrimary)
	}
	f := cardField{rows: []string{pen.says(inkedText{i, label})}, from: from + 1, to: to + 1}
	if from == 0 {
		f.from = 0
	}
	for _, row := range rows {
		f.rows = append(f.rows, pen.holds(row))
	}
	return f
}

// typingIn reports whether field is being typed in.
func (m Model) typingIn(field editField) bool {
	return m.edit.focus == field && m.edit.mode == editModeEdit
}

func (m Model) nameField(pen cardPen) cardField {
	width := min(projectBoxWidth, pen.room())
	var box []string
	switch {
	case m.typingIn(editFieldName):
		box = pen.box(m.typedIn(pen, width-boxEdges), width, lipgloss.RoundedBorder(), boxTyped)
	case m.edit.focus == editFieldName:
		box = pen.box(pen.inked(bold(textPrimary), m.edit.name), width, lipgloss.RoundedBorder(), boxFocused)
	default:
		box = pen.box(pen.inked(bold(textPrimary), m.edit.name), width, lipgloss.RoundedBorder(), boxAtRest)
	}
	return m.labelled(pen, editLabelName, editFieldName, box, 0, len(box))
}

func (m Model) typedIn(pen cardPen, room int) string {
	return pen.typed(m.edit.input.Value(), m.edit.input.Position(), room, bold(accentAttention))
}

func (m Model) aliasesField(pen cardPen) cardField {
	chips := make([]chip, 0, len(m.edit.aliases)+1)
	for i, alias := range m.edit.aliases {
		state := boxAtRest
		if m.focusedOnChip() && i == m.edit.aliasAt {
			state = boxFocused
		}
		chips = append(chips, m.chip(pen, alias, state))
	}
	onAdd := m.edit.focus == editFieldAliases && !m.focusedOnChip()
	chips = append(chips, m.slot(pen, editAddSlot, onAdd))
	rows, from, to := pen.flow(chips, m.edit.aliasAt)
	return m.labelled(pen, editLabelAliases, editFieldAliases, rows, from, to)
}

func (m Model) groupField(pen cardPen) cardField {
	names := m.groupsToChoose()
	chosen := indexFold(names, m.edit.group.name)
	var chips []chip
	for i, name := range names {
		state := boxAtRest
		switch {
		case i != chosen || m.edit.onNewGroup && m.edit.mode == editModeEdit:
		case m.edit.focus == editFieldGroup && !m.edit.onNewGroup:
			state = boxFocused
		default:
			state = boxChosen
		}
		chips = append(chips, m.chip(pen, name, state))
	}
	chips = append(chips, m.slot(pen, editNewSlot, m.edit.onNewGroup))
	at := max(chosen, 0)
	if m.edit.onNewGroup {
		at = len(names)
	}
	rows, from, to := pen.flow(chips, at)
	f := m.labelled(pen, editLabelGroup, editFieldGroup, rows, from, to)
	f.rows = append(f.rows, pen.says(m.groupHint()...))
	return f
}

// groupHint says what puts the project in the group it is in.
func (m Model) groupHint() []inkedText {
	says := func(text string) inkedText { return inkedText{plain(textMuted), text} }
	folder := m.folderGroup(m.edit.project)
	switch g := m.edit.group; {
	case g.name == "":
		return []inkedText{says("In no group, and nor is its folder.")}
	case !g.own:
		return []inkedText{says("From its folder.")}
	case folder == "":
		return []inkedText{says("Set on this project. Its folder is in no group.")}
	case g.same(groupChoice{name: folder, own: true}):
		return []inkedText{says("Set on this project, as on its folder.")}
	default:
		return []inkedText{says("Set on this project. Its folder would make it "), {plain(textTertiary), folder}, says(".")}
	}
}

// chip is one of a row of boxes: three rows, each width cells.
type chip struct {
	rows  []string
	width int
}

func (m Model) chip(pen cardPen, text string, state boxState) chip {
	i := plain(textTertiary)
	if state != boxAtRest {
		i = bold(textPrimary)
	}
	content := pen.inked(i, ansi.Truncate(text, pen.room()-boxEdges, "…"))
	if state == boxFocused && m.edit.mode == editModeEdit {
		content, state = m.typedIn(pen, pen.room()-boxEdges), boxTyped
	}
	return boxedChip(pen, content, state)
}

// slot is where another is added. It has a box only while the keys are for it.
func (m Model) slot(pen cardPen, text string, focused bool) chip {
	switch {
	case focused && m.edit.mode == editModeEdit:
		return boxedChip(pen, m.typedIn(pen, pen.room()-boxEdges), boxTyped)
	case focused:
		return boxedChip(pen, pen.inked(bold(textPrimary), text), boxFocused)
	}
	width := ansi.StringWidth(text)
	blank := pen.inked(plain(textSubtle), spaces(width))
	return chip{rows: []string{blank, pen.inked(plain(textSubtle), text), blank}, width: width}
}

func boxedChip(pen cardPen, content string, state boxState) chip {
	width := lipgloss.Width(content) + boxEdges
	return chip{rows: pen.box(content, width, lipgloss.NormalBorder(), state), width: width}
}

// flow sets chips side by side, on another row where they outgrow the card, and
// gives the rows that the one at is on.
func (p cardPen) flow(chips []chip, at int) (rows []string, from, to int) {
	gap, room := p.inked(plain(textMuted), " "), p.room()
	used := room
	for i, c := range chips {
		if i == 0 || used+1+c.width > room {
			rows, used = append(rows, c.rows...), c.width
		} else {
			for j, row := range c.rows {
				rows[len(rows)-len(c.rows)+j] += gap + row
			}
			used += 1 + c.width
		}
		if i == at {
			from, to = len(rows)-len(c.rows), len(rows)
		}
	}
	return slices.Clip(rows), from, to
}
