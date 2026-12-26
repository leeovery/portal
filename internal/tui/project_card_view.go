package tui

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
	typing := m.edit.typing.on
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
		title: []inkedText{{bold(textPrimary), projectCardTitle}, {bold(accentPrimary), oneLine(m.edit.project.Name)}},
		note:  m.edit.note, keys: m.projectCardKeys(),
	}
	if saving := m.stillSaving(); c.note.text == "" && saving != "" {
		c.note = cardNote{text: saving}
	}
	if m.edit.typing.on {
		c.badge = editModeIndicator
	}
	c.fields(pen, []cardField{m.nameField(pen), m.aliasesField(pen), m.groupField(pen)}, int(m.edit.focus))
	return c
}

func (m Model) nameField(pen cardPen) cardField {
	focused := m.edit.focus == editFieldName
	box := pen.lineBox(oneLine(m.edit.project.Name), projectBoxWidth, focused, m.edit.typing)
	return pen.field(editLabelName, focused, box, 0, len(box))
}

func (m Model) aliasesField(pen cardPen) cardField {
	chips := make([]chip, 0, len(m.edit.aliases)+1)
	for i, alias := range m.edit.aliases {
		state := boxAtRest
		if m.focusedOnChip() && i == m.edit.aliasAt {
			state = boxFocused
		}
		chips = append(chips, pen.chip(alias, state, m.edit.typing))
	}
	onAdd := m.edit.focus == editFieldAliases && !m.focusedOnChip()
	chips = append(chips, pen.slot(editAddSlot, onAdd, m.edit.typing))
	rows, from, to := pen.flow(chips, m.edit.aliasAt)
	return pen.field(editLabelAliases, m.edit.focus == editFieldAliases, rows, from, to)
}

func (m Model) groupField(pen cardPen) cardField {
	names := m.groupsToChoose()
	chosen := indexFold(names, m.editedGroup().name)
	var chips []chip
	for i, name := range names {
		state := boxAtRest
		switch {
		case i != chosen || m.edit.onNewGroup && m.edit.typing.on:
		case m.edit.focus == editFieldGroup && !m.edit.onNewGroup:
			state = boxFocused
		default:
			state = boxChosen
		}
		chips = append(chips, pen.chip(name, state, m.edit.typing))
	}
	chips = append(chips, pen.slot(editNewSlot, m.edit.onNewGroup, m.edit.typing))
	at := max(chosen, 0)
	if m.edit.onNewGroup {
		at = len(names)
	}
	rows, from, to := pen.flow(chips, at)
	f := pen.field(editLabelGroup, m.edit.focus == editFieldGroup, rows, from, to)
	f.rows = append(f.rows, pen.says(m.groupHint()...))
	f.to = len(f.rows)
	return f
}

// groupHint says what puts the project in the group it is in.
func (m Model) groupHint() []inkedText {
	says := func(text string) inkedText { return inkedText{plain(textMuted), text} }
	folder := m.folderGroup(m.edit.project)
	switch g := m.editedGroup(); {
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
