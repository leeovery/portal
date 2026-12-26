package tui

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/session"
)

// places is what is known of where sessions live. index is the saved projects
// and their groups: it is derived from the catalog, so setCatalog alone
// replaces it. found is the project found for a cwd, for a session with no
// directory recorded. That is a guess, never written anywhere and never put in
// Session.Dir, since a cwd drifts from where the session was made.
type places struct {
	index project.Index
	found map[string]string
}

// projectDir is the directory of the project s is in: the one recorded, else
// the one it was made in, else what was found for its cwd.
func (p places) projectDir(s Session) string {
	return cmp.Or(s.Project, s.Dir, p.found[s.Cwd])
}

// placeOf is where s lives. A project that isn't remembered, one the user
// removed say, goes by the name it would be remembered under.
func (p places) placeOf(s Session) Place {
	dir := p.projectDir(s)
	if dir == "" {
		return Place{}
	}
	stored, _, _ := p.index.Match(dir)
	return Place{Group: p.index.Group(dir), Project: cmp.Or(stored.Name, project.DefaultName(dir))}
}

// unplaced is the cwd of each of sessions that nothing else says the project
// of.
func (p places) unplaced(sessions []Session) []string {
	var cwds []string
	for _, s := range sessions {
		if p.projectDir(s) == "" && s.Cwd != "" {
			cwds = append(cwds, s.Cwd)
		}
	}
	return cwds
}

// folders is each folder there is to place sessions by, once.
func (p places) folders(sessions []Session, c project.Catalog) []string {
	var dirs []string
	for _, s := range sessions {
		dirs = append(dirs, p.projectDir(s))
	}
	for _, saved := range c.Projects {
		dirs = append(dirs, saved.Path)
	}
	for _, g := range c.Groups {
		dirs = append(dirs, g.Folders...)
	}
	slices.Sort(dirs)
	return slices.DeleteFunc(slices.Compact(dirs), func(dir string) bool { return dir == "" })
}

// keyedBy is each folder's key as far as keys tells: until the disk has
// answered, the folder as it is spelled, which places it right unless a symlink
// or a case parts the two.
func keyedBy(keys map[string]string) func(dir string) string {
	return func(dir string) string {
		if key, known := keys[dir]; known {
			return key
		}
		return project.SpelledDirKey(dir)
	}
}

// projectOf finds, by runner, the project a cwd is in, empty where there is
// none to find.
func projectOf(runner resolver.CommandRunner) func(cwd string) string {
	return func(cwd string) string {
		dir, _ := session.GroupingDir(cwd, runner)
		return dir
	}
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
	dirs := slices.DeleteFunc(m.places.folders(m.sessions, m.catalog), func(dir string) bool { return m.dirsAsked[dir] })
	if len(dirs) == 0 {
		return nil
	}
	// Another map, since earlier models share the one there is.
	asked := maps.Clone(m.dirsAsked)
	if asked == nil {
		asked = map[string]bool{}
	}
	for _, dir := range dirs {
		asked[dir] = true
	}
	m.dirsAsked = asked
	key := m.dirKey
	return func() tea.Msg { return gatherKeys(askEach(dirs, key), len(dirs)) }
}

// askEach asks of each of dirs at once, each answer coming as it is found.
func askEach(dirs []string, ask func(dir string) string) <-chan foundKey {
	found := make(chan foundKey, len(dirs))
	for _, dir := range dirs {
		go func() { found <- foundKey{dir, ask(dir)} }()
	}
	return found
}

// answersBy is what ask finds of each of dirs until ctx ends, those it finds
// nothing of left out.
func answersBy(ctx context.Context, dirs []string, ask func(dir string) string) map[string]string {
	answers := map[string]string{}
	found := askEach(dirs, ask)
	for range dirs {
		select {
		case f := <-found:
			if f.key != "" {
				answers[f.dir] = f.key
			}
		case <-ctx.Done():
			return answers
		}
	}
	return answers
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
		news = news || key != keyedBy(m.dirKeys)(dir)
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
	asked := m.places.unplaced(m.sessions)
	if len(asked) == 0 {
		return nil
	}
	find := projectOf(m.dirRunner)
	return func() tea.Msg {
		found := map[string]string{}
		for _, cwd := range asked {
			if dir := find(cwd); dir != "" {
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
	maps.Copy(dirs, m.places.found)
	m.places.found = dirs
	m.rebuildSessionList()
	return m.findKeys()
}
