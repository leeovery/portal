package tui

import (
	"fmt"
	"slices"
	"strings"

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
	return g.own == o.own && strings.EqualFold(g.name, o.name)
}

// folderGroup is the group p's folder puts it in, whatever is set on p.
func (m Model) folderGroup(p project.Project) string { return m.projectIndex.FolderGroup(p.Path) }

func (m Model) storedGroup(p project.Project) groupChoice {
	if p.Group != "" {
		return groupChoice{name: p.Group, own: true}
	}
	return groupChoice{name: m.folderGroup(p)}
}

// editedGroup is the group the card shows its project in: the one chosen there,
// or else the one it is in.
func (m Model) editedGroup() groupChoice {
	if m.edit.chose {
		return m.edit.group
	}
	return m.storedGroup(m.edit.project)
}

// chooseGroup chooses g, or unless it differs from the group the project is in,
// nothing.
func (m *Model) chooseGroup(g groupChoice) {
	m.edit.onNewGroup, m.edit.group, m.edit.chose = false, g, !g.same(m.storedGroup(m.edit.project))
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
	return slices.IndexFunc(names, func(n string) bool { return strings.EqualFold(n, name) })
}

// moveGroup chooses the group delta along, or the + new slot past the last, which
// chooses none. Coming back to the group the project is in chooses none either,
// however it is in it, and where it is in none so does going back past the first.
func (m *Model) moveGroup(delta int) {
	names, in := m.groupsToChoose(), m.storedGroup(m.edit.project)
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
	case to < 0, to == len(names), strings.EqualFold(names[to], in.name):
		m.chooseGroup(in)
		m.edit.onNewGroup = to == len(names)
	default:
		m.chooseGroup(groupChoice{name: names[to], own: true})
	}
}

// useFolderGroup puts the project back in its folder's group.
func (m *Model) useFolderGroup() tea.Cmd {
	m.chooseGroup(groupChoice{name: m.folderGroup(m.edit.project)})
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
	group, p, editor := m.edit.group, &m.edit.project, m.projectEditor
	m.edit.chose, p.Group = false, ""
	if group.own {
		p.Group = group.name
	}
	name, path := p.Name, p.Path
	return m.saveProjects(name+"'s group", func() error {
		var err error
		if group.own {
			_, err = editor.SetGroup(path, group.name, "tui")
		} else {
			_, err = editor.ClearGroup(path, "tui")
		}
		if err != nil {
			return fmt.Errorf("couldn't save %s's group: %w", name, err)
		}
		return nil
	})
}
