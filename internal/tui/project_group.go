package tui

import (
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

// groupsToChoose are the groups there are, hidden ones too, and one only now
// named, until it is stored.
func (m Model) groupsToChoose() []string {
	var names []string
	for _, g := range m.catalog.Groups {
		names = append(names, g.Name)
	}
	if name := m.edit.group.name; name != "" && !containsFold(names, name) {
		names = append(names, name)
	}
	return names
}

func containsFold(names []string, name string) bool { return indexFold(names, name) >= 0 }

func indexFold(names []string, name string) int {
	return slices.IndexFunc(names, func(n string) bool { return strings.EqualFold(n, name) })
}

// moveGroup chooses the group delta along, or the + new slot past the last, which
// leaves the project in the group it is in.
func (m *Model) moveGroup(delta int) {
	names := m.groupsToChoose()
	at := indexFold(names, m.edit.group.name)
	if m.edit.onNewGroup {
		at = len(names)
	}
	switch to := clampInt(at+delta, 0, len(names)); {
	case at < 0 && delta < 0, to == at:
	case to == len(names):
		m.edit.onNewGroup, m.edit.group = true, m.storedGroup(m.edit.project)
	default:
		m.edit.onNewGroup, m.edit.group = false, groupChoice{name: names[to], own: true}
	}
}

// useFolderGroup puts the project back in its folder's group.
func (m *Model) useFolderGroup() tea.Cmd {
	m.edit.onNewGroup, m.edit.group = false, groupChoice{name: m.folderGroup(m.edit.project)}
	return m.saveGroupChosen()
}

// nameGroup puts the project in the group called name, made where there is none.
func (m *Model) nameGroup(name string) tea.Cmd {
	if name == "" {
		return nil
	}
	m.edit.onNewGroup, m.edit.group = false, groupChoice{name: name, own: true}
	return m.saveGroupChosen()
}

// groupSave is a project's group to be stored.
type groupSave struct {
	path  string
	group groupChoice
}

// groupSavedMsg is the end of the group save at the head of the queue.
type groupSavedMsg struct{ projects ProjectsLoadedMsg }

// saveGroupChosen stores the group chosen, nil where it is the one stored.
func (m *Model) saveGroupChosen() tea.Cmd {
	if m.edit.group.same(m.storedGroup(m.edit.project)) {
		return nil
	}
	m.edit.project.Group = ""
	if m.edit.group.own {
		m.edit.project.Group = m.edit.group.name
	}
	save := groupSave{path: m.edit.project.Path, group: m.edit.group}
	m.groupSaves = append(slices.Clone(m.groupSaves), save)
	if len(m.groupSaves) > 1 {
		return nil
	}
	return m.storeGroup(save)
}

// storeGroup stores one off the update loop, since it waits for the projects'
// lock and reads the disk. The rest wait for it, so the last chosen is the one
// kept.
func (m Model) storeGroup(save groupSave) tea.Cmd {
	return func() tea.Msg {
		var err error
		if save.group.own {
			_, err = m.projectEditor.SetGroup(save.path, save.group.name, "tui")
		} else {
			_, err = m.projectEditor.ClearGroup(save.path, "tui")
		}
		return groupSavedMsg{m.readProjects(err)}
	}
}

// landGroupSaved takes in the projects as a save left them. Where that is the
// last of them, an open card has its project's group as it is stored now.
func (m Model) landGroupSaved(msg groupSavedMsg) (tea.Model, tea.Cmd) {
	saved := m.groupSaves[0]
	m.groupSaves = m.groupSaves[1:]
	m, cmd := m.applyProjectsLoaded(msg.projects)
	if len(m.groupSaves) > 0 {
		return m, tea.Batch(cmd, m.storeGroup(m.groupSaves[0]))
	}
	if stored, _, ok := m.projectIndex.Match(saved.path); ok && m.modal == modalEditProject && m.edit.project.Path == saved.path {
		chosenSince := !m.edit.group.same(m.storedGroup(m.edit.project))
		m.edit.project.Group = stored.Group
		if !chosenSince {
			m.edit.group = m.storedGroup(m.edit.project)
		}
	}
	return m, cmd
}
