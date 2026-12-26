package tui

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// groupEdit is one group's card: its name and the folders linked to it, each
// change kept as it is made.
type groupEdit struct {
	// name is the group's, empty for one being named, which is made as it is. was is
	// what it was called before each rename here that may yet fail, the last first.
	name string
	was  []string
	// gone is that no group is called name any more.
	gone  bool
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
	m.group = groupEdit{}
	m.group.typing.start("")
	m.openCard(modalEditGroup)
	return m, nil
}

func (m Model) groupCalled(name string) (project.Group, bool) {
	i := slices.IndexFunc(m.catalog.Groups, func(g project.Group) bool { return foldKey(g.Name) == foldKey(name) })
	if i < 0 {
		return project.Group{}, false
	}
	return m.catalog.Groups[i], true
}

// refreshGroupCard has the card, and the row of the group under it, follow the
// groups. A new name that couldn't be stored goes back to the last. A group renamed
// elsewhere can't be told from one deleted, so either way the card stays as it was,
// and changes nothing.
func (m *Model) refreshGroupCard() {
	card := &m.group
	if card.name == "" {
		return
	}
	names := append([]string{card.name}, card.was...)
	for i, name := range names {
		if g, there := m.groupCalled(name); there {
			card.gone, card.name, card.was = false, g.Name, names[i+1:]
			if len(m.saves) == 0 {
				card.was = nil
			}
			card.folders.follow(g.Folders)
			m.groups.list.at = groupKey(g.Name)
			return
		}
	}
	card.gone, card.typing.on = true, false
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
	case m.group.gone:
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
	m.group.focus = field
	m.group.folders.toSlot()
}

// actOnGroupField has the name typed in, or a folder linked: another, or one in
// place of the one the keys are for.
func (m Model) actOnGroupField() (tea.Model, tea.Cmd) {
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
		m.group.typing.on = true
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

// makeGroup makes a group called name, whose card this then is, for its folders.
func (m *Model) makeGroup(name string) tea.Cmd {
	editor := m.groupEditor
	m.group = groupEdit{name: name, focus: groupFieldFolders}
	return m.saveProjects(act{name, "making", "made"},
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
	m.group.name, m.group.was = name, append([]string{was}, m.group.was...)
	return m.saveProjects(saving(was+"'s new name"),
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
	cmd := m.saveProjects(saving(group+"'s folders"),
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
