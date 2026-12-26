package tui

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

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
func (m Model) folderGroup() string { return m.projectIndex.FolderGroup(m.edit.project.Path) }

func (m Model) storedGroup() groupChoice {
	if own := m.projectIndex.OwnGroup(m.edit.project.Path); own != "" {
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

// renameGroupChosen has the group chosen, and not saved yet, go by the name it has
// now. One with none was never made, so it is chosen no more.
func (m *Model) renameGroupChosen(n naming) {
	if m.edit.chose && project.SameGroup(m.edit.group.name, n.was) {
		m.edit.group.name, m.edit.chose = n.now, n.now != ""
	}
}

// groupsToChoose are the groups there are, hidden ones too, and one only now
// named, until it is stored.
func (m Model) groupsToChoose() []string {
	var names []string
	for _, g := range m.catalog.Groups {
		names = append(names, g.Name)
	}
	if name := m.editedGroup().name; name != "" && !containsFold(names, name) {
		names = append(names, name)
	}
	return names
}

func containsFold(names []string, name string) bool { return indexFold(names, name) >= 0 }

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
	m.chooseGroup(groupChoice{name: m.folderGroup()})
	return m.saveGroupChosen()
}

// nameGroup puts the project in the group called name, made where there is none.
func (m *Model) nameGroup(name string) tea.Cmd {
	if name == "" {
		return nil
	}
	m.chooseGroup(groupChoice{name: name, own: true})
	return m.saveGroupChosen()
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
	return m.saveProjects(saving(p.Name+"'s group"),
		func(c project.Catalog, key func(string) string) project.Catalog { return c.Grouped(p.Path, own, key) },
		func() error {
			var err error
			if own != "" {
				_, err = editor.SetGroup(p.Path, own, "tui")
			} else {
				_, err = editor.ClearGroup(p.Path, "tui")
			}
			if err != nil {
				return fmt.Errorf("couldn't save %s's group: %w", p.Name, err)
			}
			return nil
		}, own)
}
