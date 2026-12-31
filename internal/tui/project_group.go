package tui

import (
	"errors"
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// groupOfAnother is said of a name refused as another group has it, Enter pressed
// on it again.
const groupOfAnother = "There is a group called %s already. ⏎ again puts %s in it."

// groupChoice is the group a project is in, empty for none, and whether that is
// set on the project itself, over its folder's.
type groupChoice struct {
	name string
	own  bool
}

func (g groupChoice) same(o groupChoice) bool {
	return g.own == o.own && project.SameGroup(g.name, o.name)
}

// folderGroup is the group the card's project is in by its folder, whatever is set
// on it.
func (m Model) folderGroup() string { return m.places.index.FolderGroup(m.edit.project.Path) }

func (m Model) storedGroup() groupChoice {
	if own := m.places.index.OwnGroup(m.edit.project.Path); own != "" {
		return groupChoice{name: own, own: true}
	}
	return groupChoice{name: m.folderGroup()}
}

// editedGroup is the group the card shows its project in: the one chosen there,
// or else the one it is in.
func (m Model) editedGroup() groupChoice {
	if m.edit.chose {
		return m.edit.group
	}
	return m.storedGroup()
}

// chooseGroup chooses g, or unless it differs from the group the project is in,
// nothing.
func (m *Model) chooseGroup(g groupChoice) {
	m.edit.onNewGroup, m.edit.group, m.edit.chose = false, g, !g.same(m.storedGroup())
}

// leaveNewGroupMade has the keys leave the + new slot for the group, which the
// project is in now, that was typed there.
func (m *Model) leaveNewGroupMade(naming) {
	if m.edit.typing.saving {
		m.edit.onNewGroup, m.edit.typing = false, typing{}
	}
}

// groupsToChoose are the groups there are, hidden ones too.
func (m Model) groupsToChoose() []string {
	names := make([]string, len(m.catalog.Groups))
	for i, g := range m.catalog.Groups {
		names[i] = g.Name
	}
	return names
}

func indexFold(names []string, name string) int {
	return slices.IndexFunc(names, func(n string) bool { return project.SameGroup(n, name) })
}

// moveGroup chooses the group delta along, or the + new slot past the last, which
// chooses none. Coming back to the group the project is in chooses none either,
// however it is in it, and where it is in none so does going back past the first.
func (m *Model) moveGroup(delta int) {
	names, in := m.groupsToChoose(), m.storedGroup()
	at, first := indexFold(names, m.editedGroup().name), 0
	if in.name == "" {
		first = -1
	}
	if m.edit.onNewGroup {
		at = len(names)
	}
	to := clampInt(at+delta, first, len(names))
	switch {
	case to == at:
	case to < 0, to == len(names), project.SameGroup(names[to], in.name):
		m.chooseGroup(in)
		m.edit.onNewGroup = to == len(names)
	default:
		m.chooseGroup(groupChoice{name: names[to], own: true})
	}
}

// useFolderGroup puts the project back in its folder's group.
func (m *Model) useFolderGroup() tea.Cmd {
	if m.refusedForName() {
		return nil
	}
	m.chooseGroup(groupChoice{name: m.folderGroup()})
	return m.saveGroupChosen()
}

// nameGroup puts the project in the group typed: the one the card shows by that name,
// or else one made with it. A name no group can have stays in its box, the card
// saying why. So does one just refused as it is another group's, until the card has
// said that Enter now picks that group.
func (m *Model) nameGroup(typed string) tea.Cmd {
	if typed == "" {
		return nil
	}
	if g, there := groupIn(m.catalog, typed); there {
		if t := &m.edit.typing; t.unanswered(m.clock()) {
			t.reopen()
			m.edit.note = cardNote{text: fmt.Sprintf(groupOfAnother, g.Name, oneLine(m.edit.project.Name)), amiss: true}
			return nil
		}
		m.failures.drop(m.edit.typing.refusal)
		m.chooseGroup(groupChoice{name: g.Name, own: true})
		return m.saveGroupChosen()
	}
	name, err := m.catalog.FreeGroupName(typed, "")
	if err != nil {
		m.edit.typing.reopen()
		m.edit.note = cardNote{text: err.Error(), amiss: true}
		return nil
	}
	p, editor := m.edit.project, m.projectEditor
	return m.saveName(naming{now: name}, &m.edit.typing, savingOf(p, "group"),
		func(c project.Catalog, key func(string) string) project.Catalog { return c.Grouped(p.Path, name, key) },
		func() error {
			_, err := editor.SetNewGroup(p.Path, name, "tui")
			return groupUnsaved(p, err)
		})
}

// groupUnsaved is why p's group couldn't be saved, nil where it was.
func groupUnsaved(p project.Project, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("couldn't save %s's group: %w", p.Name, err)
}

// saveGroupChosen stores the group chosen, nil where none has been.
func (m *Model) saveGroupChosen() tea.Cmd {
	if !m.edit.chose {
		return nil
	}
	m.edit.chose = false
	own, p, editor := "", m.edit.project, m.projectEditor
	if m.edit.group.own {
		own = m.edit.group.name
	}
	show := func(c project.Catalog, key func(string) string) project.Catalog {
		if _, there := groupIn(c, own); own != "" && !there { // Gone since, and Grouped would show it made again.
			return c
		}
		return c.Grouped(p.Path, own, key)
	}
	return m.saveGroups(&underWay{act: savingOf(p, "group"), show: show}, func() error {
		var err error
		if own != "" {
			_, err = editor.SetExistingGroup(p.Path, own, "tui")
		} else {
			_, err = editor.ClearGroup(p.Path, "tui")
		}
		if errors.Is(err, project.ErrNoOwnGroup) { // As asked for already.
			err = nil
		}
		return groupUnsaved(p, err)
	})
}
