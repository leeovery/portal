package tui

import (
	"cmp"
	"maps"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/session"
)

// projectDir is the directory of the project s is in: the one recorded, else
// the one it was made in, else what was found for its cwd, which is a guess and
// is kept by the picker alone.
func (m Model) projectDir(s Session) string {
	return cmp.Or(s.Project, s.Dir, m.foundDirs[s.Cwd])
}

// placeOf is where s lives. A project that isn't remembered, one the user
// removed say, goes by the name it would be remembered under.
func (m Model) placeOf(s Session) Place {
	dir := m.projectDir(s)
	if dir == "" {
		return Place{}
	}
	stored, _, _ := m.projectIndex.Match(dir)
	return Place{Group: m.projectIndex.Group(dir), Project: cmp.Or(stored.Name, project.DefaultName(dir))}
}

// keptDirKey is key, asked once for each directory: it reads the disk, and
// every re-list asks of the same few.
func keptDirKey(key func(string) string) func(string) string {
	kept := map[string]string{}
	return func(dir string) string {
		at, ok := kept[dir]
		if !ok {
			at = key(dir)
			kept[dir] = at
		}
		return at
	}
}

// placesFoundMsg is the repository found for each cwd asked of.
type placesFoundMsg struct{ dirs map[string]string }

// findUnplaced asks git for the project of each session with no directory
// recorded, by its cwd, off the update loop, which a dead mount would hold.
func (m *Model) findUnplaced() tea.Cmd {
	if m.dirRunner == nil {
		return nil
	}
	var asked []string
	for _, s := range m.sessions {
		if m.projectDir(s) == "" && s.Cwd != "" {
			asked = append(asked, s.Cwd)
		}
	}
	if len(asked) == 0 {
		return nil
	}
	runner := m.dirRunner
	return func() tea.Msg {
		found := map[string]string{}
		for _, cwd := range asked {
			if dir, ok := session.GroupingDir(cwd, runner); ok {
				found[cwd] = dir
			}
		}
		return placesFoundMsg{dirs: found}
	}
}

func (m *Model) takeInPlaces(msg placesFoundMsg) {
	if len(msg.dirs) == 0 {
		return
	}
	// Another map, since earlier models share the one there is.
	dirs := maps.Clone(msg.dirs)
	maps.Copy(dirs, m.foundDirs)
	m.foundDirs = dirs
	m.rebuildSessionList()
}
