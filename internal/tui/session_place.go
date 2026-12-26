package tui

import (
	"cmp"
	"maps"
	"slices"
	"time"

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

// keyOf is dir's key as far as it is known: until the disk has answered, dir as
// it is spelled, which places it right unless a symlink or a case parts the two.
func (m Model) keyOf(dir string) string {
	if key, known := m.dirKeys[dir]; known {
		return key
	}
	return project.SpelledDirKey(dir)
}

// findPlaces asks the disk, off the update loop, for what is still to be known
// of where the sessions live.
func (m *Model) findPlaces() tea.Cmd { return tea.Batch(m.findUnplaced(), m.findKeys()) }

// keysTogether is how long the keys that come one after another are gathered,
// to be taken in at once.
const keysTogether = 20 * time.Millisecond

// dirKeysMsg is the keys found of some folders. left more are still being
// looked for, each to come on rest.
type dirKeysMsg struct {
	keys map[string]string
	rest <-chan foundKey
	left int
}

type foundKey struct{ dir, key string }

// findKeys asks the disk for the key of each folder there is to place a session
// by, once each. A dead mount can hold one for good, so each is asked beside
// the others, and those that answer wait for none that doesn't.
func (m *Model) findKeys() tea.Cmd {
	if m.dirKey == nil {
		return nil
	}
	var dirs []string
	for _, s := range m.sessions {
		dirs = append(dirs, m.projectDir(s))
	}
	for _, p := range m.catalog.Projects {
		dirs = append(dirs, p.Path)
	}
	for _, g := range m.catalog.Groups {
		dirs = append(dirs, g.Folders...)
	}
	slices.Sort(dirs)
	dirs = slices.DeleteFunc(slices.Compact(dirs), func(dir string) bool { return dir == "" || m.dirsAsked[dir] })
	if len(dirs) == 0 {
		return nil
	}
	// Another map, since earlier models share the one there is.
	asked := maps.Clone(m.dirsAsked)
	if asked == nil {
		asked = map[string]bool{}
	}
	found, key := make(chan foundKey, len(dirs)), m.dirKey
	for _, dir := range dirs {
		asked[dir] = true
	}
	m.dirsAsked = asked
	return func() tea.Msg {
		for _, dir := range dirs {
			go func() { found <- foundKey{dir, key(dir)} }()
		}
		return gatherKeys(found, len(dirs))
	}
}

// gatherKeys waits for the first of left keys to come on found, and takes those
// that follow close behind.
func gatherKeys(found <-chan foundKey, left int) tea.Msg {
	keys := map[string]string{}
	var together <-chan time.Time
	for left > 0 {
		select {
		case f := <-found:
			keys[f.dir] = f.key
			left--
			if together == nil {
				together = time.After(keysTogether)
			}
		case <-together:
			return dirKeysMsg{keys: keys, rest: found, left: left}
		}
	}
	return dirKeysMsg{keys: keys}
}

// takeInKeys places the sessions by the keys found, where any isn't as its
// folder was spelled, and waits for the rest.
func (m *Model) takeInKeys(msg dirKeysMsg) tea.Cmd {
	news := false
	for dir, key := range msg.keys {
		news = news || key != m.keyOf(dir)
	}
	if news {
		keys := maps.Clone(msg.keys)
		maps.Copy(keys, m.dirKeys)
		m.dirKeys = keys
		m.setCatalog(m.catalog)
		m.rebuildSessionList()
	}
	if msg.left == 0 {
		return nil
	}
	return func() tea.Msg { return gatherKeys(msg.rest, msg.left) }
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

func (m *Model) takeInPlaces(msg placesFoundMsg) tea.Cmd {
	if len(msg.dirs) == 0 {
		return nil
	}
	// Another map, since earlier models share the one there is.
	dirs := maps.Clone(msg.dirs)
	maps.Copy(dirs, m.foundDirs)
	m.foundDirs = dirs
	m.rebuildSessionList()
	return m.findKeys()
}
