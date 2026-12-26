package tui

import (
	"fmt"
	"slices"
)

const (
	editGroupTitle   = "Edit group "
	newGroupTitle    = "New group"
	groupCardWidth   = 64
	groupLabelFolder = "FOLDERS"

	groupGoneNote = "%s has gone, so nothing here can be changed."
	// folderHintRows is the most rows the line under the folders takes.
	folderHintRows = 3
)

// The keys a group's card names, by what they are for.
var (
	namingKeys     = []keymapEntry{{Key: "⏎", Action: "make it"}, {Key: "←→", Action: "cursor"}, {Key: "esc", Action: "back"}}
	groupNameKeys  = []keymapEntry{{Key: "⏎", Action: "edit"}, {Key: "⇥", Action: "next field"}, {Key: "esc", Action: "close"}}
	folderKeys     = []keymapEntry{{Key: "⏎", Action: "edit"}, {Key: "x", Action: "unlink"}, {Key: "⇥", Action: "next field"}, {Key: "esc", Action: "close"}}
	manyFolderKeys = slices.Insert(slices.Clone(folderKeys), 2, keymapEntry{Key: "←→", Action: "move"})
	goneKeys       = []keymapEntry{{Key: "esc", Action: "close"}}
)

func (m Model) groupCardKeys() []keymapEntry {
	switch card := m.group; {
	case card.gone != "":
		return goneKeys
	case card.name == "" && card.typing.saving:
		return []keymapEntry{groupsBack}
	case card.name == "":
		return namingKeys
	case card.typing.on:
		return typingKeys
	case card.typing.saving:
		return groupNameKeys[1:]
	case card.focus == groupFieldName:
		return groupNameKeys
	case card.folders.onSlot():
		return addAliasKeys
	case len(card.folders.values) > 1:
		return manyFolderKeys
	}
	return folderKeys
}

func (m Model) viewGroupCard() string {
	pen := m.cardPen(groupCardWidth)
	return m.viewCard(pen.view(m.groupCard(pen), modalRoom(m.contentHeight())))
}

func (m Model) groupCard(pen cardPen) card {
	c := card{note: m.groupCardNote(), keys: m.groupCardKeys()}
	if m.group.typing.on {
		c.badge = editModeIndicator
	}
	fields := []cardField{m.groupNameField(pen)}
	if m.group.name == "" {
		c.title = []inkedText{{bold(textPrimary), newGroupTitle}}
	} else {
		c.title = []inkedText{{bold(textPrimary), editGroupTitle}, {bold(accentPrimary), m.group.name}}
		fields = append(fields, m.foldersField(pen))
	}
	c.fields(pen, fields, int(m.group.focus))
	return c
}

// groupCardNote is what the card says: that its group has gone, unless something
// failed, which may be why.
func (m Model) groupCardNote() cardNote {
	note := m.cardSays(m.group.note)
	if m.group.gone != "" && !note.amiss {
		return cardNote{text: m.group.gone, amiss: true}
	}
	return note
}

func (m Model) groupNameField(pen cardPen) cardField {
	focused := m.group.focus == groupFieldName
	box := pen.lineBox(m.group.name, projectBoxWidth, focused, m.group.typing)
	return pen.field(editLabelName, focused, box, 0, len(box))
}

func (m Model) foldersField(pen cardPen) cardField {
	focused, shown := m.group.focus == groupFieldFolders, m.group.folders
	shown.values = make([]string, len(m.group.folders.values))
	for i, folder := range m.group.folders.values {
		shown.values[i] = endOf(oneLine(m.shortDir(folder)), pen.room()-boxEdges)
	}
	rows, from, to := pen.chipRow(shown, editAddSlot, focused, typing{})
	f := pen.field(groupLabelFolder, focused, rows, from, to)
	for _, line := range wrapCappedAtSpaces(m.foldersHint(), pen.room(), folderHintRows, "…") {
		f.rows = append(f.rows, pen.says(inkedText{plain(textMuted), line}))
	}
	if to == len(rows) {
		f.to = len(f.rows)
	}
	return f
}

// foldersHint says what linking a folder to the group does.
func (m Model) foldersHint() string {
	which := "in this folder"
	switch len(m.group.folders.values) {
	case 0:
		return fmt.Sprintf("Link a folder, and any project in it is in %s, now or later.", m.group.name)
	case 1:
	default:
		which = "in these folders"
	}
	return fmt.Sprintf("Any project %s is in %s, now or later.", which, m.group.name)
}
