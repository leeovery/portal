package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// groupEdit is one group's card: its name and the folders linked to it, each
// change kept as it is made.
type groupEdit struct {
	// name is the group's, empty for one being named, which is made as it is.
	name string
	// gone is why the card changes nothing, its group being no more. Another may come
	// to have its name, and the card is none of that one's.
	gone  string
	focus groupField
	// folders are those linked, as they are stored.
	folders chipRow
	typing  typing
	note    cardNote
}

type groupField int

const (
	groupFieldName groupField = iota
	groupFieldFolders
	groupFields
)

func (m Model) editGroup(name string) (tea.Model, tea.Cmd) {
	m.group = groupEdit{name: name}
	m.refreshGroupCard()
	m.openCard(modalEditGroup)
	return m, nil
}

// nameNewGroup opens the card of a group to be made, its name being typed.
func (m Model) nameNewGroup() (tea.Model, tea.Cmd) {
	if m.refusedForName() {
		return m, nil
	}
	m.group = groupEdit{}
	m.group.typing.start("")
	m.openCard(modalEditGroup)
	return m, nil
}

// refreshGroupCard has the card follow its group. One renamed elsewhere can't be
// told from one deleted, so either way the card stays as it was, and changes
// nothing.
func (m *Model) refreshGroupCard() {
	card := &m.group
	if card.name == "" || card.gone != "" {
		return
	}
	if g, there := groupIn(m.catalog, card.name); there {
		card.name = g.Name
		card.folders.follow(g.Folders)
		return
	}
	card.gone, card.typing = fmt.Sprintf(groupGoneNote, card.name), typing{}
}

// nameCardsGroup has the card be of its group by the name it has now. One that is
// for a group to be made is then that group's, for its folders, and its row is the
// one highlighted.
func (m *Model) nameCardsGroup(n naming) {
	switch card := &m.group; {
	case card.name == "" && card.typing.saving:
		*card = groupEdit{name: n.now, focus: groupFieldFolders}
		m.groups.list.at = groupKey(n.now)
	case card.gone == "" && n.was != "" && project.SameGroup(card.name, n.was):
		card.name, card.typing.saving = n.now, false
	}
}

func (m Model) updateGroupCard(msg tea.Msg) (tea.Model, tea.Cmd) {
	pressed, isKey := msg.(tea.KeyPressMsg)
	if isKey {
		m.group.note = cardNote{}
	}
	switch {
	case m.group.typing.on:
		return m.typeInGroupCard(msg)
	case isKey:
		return m.moveInGroupCard(pressed)
	}
	return m, nil
}

func (m Model) moveInGroupCard(pressed tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	onFolder := m.group.focus == groupFieldFolders && !m.group.folders.onSlot()
	onSlot := m.group.focus == groupFieldFolders && !onFolder
	switch {
	case keyIsCode(pressed, tea.KeyEscape):
		cmd := m.closeCard()
		return m, cmd
	case m.group.gone != "":
	case m.group.name == "":
		m.refusedForName()
	case keyIsCode(pressed, tea.KeyTab), keyIsCode(pressed, tea.KeyDown):
		m.focusGroupField((m.group.focus + 1) % groupFields)
	case pressed.Code == tea.KeyTab && pressed.Mod == tea.ModShift, keyIsCode(pressed, tea.KeyUp):
		m.focusGroupField((m.group.focus + groupFields - 1) % groupFields)
	case keyIsCode(pressed, tea.KeyLeft) && m.group.focus == groupFieldFolders:
		m.group.folders.move(-1)
	case keyIsCode(pressed, tea.KeyRight) && m.group.focus == groupFieldFolders:
		m.group.folders.move(+1)
	case keyIsCode(pressed, tea.KeyEnter), isRuneKey(pressed, "e") && !onSlot, isRuneKey(pressed, "+") && onSlot:
		return m.actOnGroupField()
	case isRuneKey(pressed, "x") && onFolder:
		cmd := m.unlinkFolder()
		return m, cmd
	}
	return m, nil
}

// focusGroupField has the keys be for field, the folders opening on their + add
// slot.
func (m *Model) focusGroupField(field groupField) {
	m.group.focus, m.group.typing = field, typing{}
	m.group.folders.toSlot()
}

// actOnGroupField has the name typed in, or a folder linked: another, or one in
// place of the one the keys are for.
func (m Model) actOnGroupField() (tea.Model, tea.Cmd) {
	if m.refusedForName() {
		return m, nil
	}
	if m.group.focus == groupFieldName {
		m.group.typing.start(m.group.name)
		return m, nil
	}
	return m.openLinkCard(m.group.folders.value())
}

func (m Model) typeInGroupCard(msg tea.Msg) (tea.Model, tea.Cmd) {
	step, cmd := m.group.typing.step(msg)
	switch {
	case step == typingKept:
		return m.nameGroupTyped()
	case step == typingDropped && m.group.name == "":
		closed := m.closeCard()
		return m, closed
	}
	return m, cmd
}

// nameGroupTyped makes the group being named, or renames the card's. A name no
// group can have, or that another has, stays in its box, the card saying why.
func (m Model) nameGroupTyped() (tea.Model, tea.Cmd) {
	typed := m.group.typing.value()
	if typed == "" && m.group.name != "" {
		return m, nil
	}
	name, err := m.catalog.FreeGroupName(typed, m.group.name)
	if err != nil {
		m.group.typing.reopen()
		m.group.note = cardNote{text: err.Error(), amiss: true}
		return m, nil
	}
	if m.group.name == "" {
		cmd := m.makeGroup(name)
		return m, cmd
	}
	cmd := m.renameGroup(name)
	return m, cmd
}

// makeGroup makes a group called name.
func (m *Model) makeGroup(name string) tea.Cmd {
	editor := m.groupEditor
	return m.saveName(naming{now: name}, &m.group.typing, act{what: name, doing: "making", done: "made"},
		func(c project.Catalog, _ func(string) string) project.Catalog { return c.GroupAdded(name) },
		func() error {
			if err := editor.AddGroup(name, "tui"); err != nil {
				return fmt.Errorf("couldn't make %s: %w", name, err)
			}
			return nil
		})
}

func (m *Model) renameGroup(name string) tea.Cmd {
	was, editor := m.group.name, m.groupEditor
	return m.saveName(naming{was: was, now: name}, &m.group.typing, saving(was+"'s new name"),
		func(c project.Catalog, _ func(string) string) project.Catalog { return c.GroupRenamed(was, name) },
		func() error {
			if _, err := editor.RenameGroup(was, name, "tui"); err != nil {
				return fmt.Errorf("couldn't rename %s: %w", was, err)
			}
			return nil
		})
}

// unlinkFolder unlinks the folder the keys are for, which are then for the next.
func (m *Model) unlinkFolder() tea.Cmd {
	at, folder, group, editor := m.group.folders.at, m.group.folders.value(), m.group.name, m.groupEditor
	called := m.shortDir(folder)
	cmd := m.saveGroups(saving(group+"'s folders"),
		func(c project.Catalog, key func(string) string) project.Catalog {
			return c.FolderMoved(folder, group, "", key)
		},
		func() error {
			if _, err := editor.MoveFolder(folder, group, "", "tui"); err != nil {
				return fmt.Errorf("couldn't unlink %s from %s: %w", called, group, err)
			}
			return nil
		})
	m.group.folders.at = min(at, len(m.group.folders.values))
	return cmd
}
