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
		if p.projectDir(s) == "" {
			cwds = append(cwds, s.Cwd)
		}
	}
	return cwds
}

// folders is the folders there are to place sessions by.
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
	return dirs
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

func (m Model) keyOf(dir string) string { return keyedBy(m.dirKeys)(dir) }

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

// answersTogether is how long the answers that come one after another are
// gathered, to be taken in at once.
const answersTogether = 20 * time.Millisecond

// answers is what the disk said of some folders, by folder. left more are still
// to answer, each to come on rest.
type answers struct {
	said map[string]string
	rest <-chan answer
	left int
}

type answer struct{ dir, said string }

// askEach asks of each of dirs beside the others, since a dead mount can hold
// one for good, and those that answer wait for none that doesn't.
func askEach(dirs []string, ask func(dir string) string) answers {
	return asking(dirs, ask).next()
}

// asking has none of the answers yet.
func asking(dirs []string, ask func(dir string) string) answers {
	come := make(chan answer, len(dirs))
	for _, dir := range dirs {
		go func() { come <- answer{dir, ask(dir)} }()
	}
	return answers{rest: come, left: len(dirs)}
}

// until waits for those still to answer until ctx ends, and takes every one that
// has by then.
func (a answers) until(ctx context.Context) answers {
	got := answers{said: map[string]string{}, rest: a.rest, left: a.left}
	for got.left > 0 {
		var come answer
		select {
		case come = <-got.rest:
		default:
			select {
			case come = <-got.rest:
			case <-ctx.Done():
				return got
			}
		}
		got.said[come.dir] = come.said
		got.left--
	}
	return got
}

// next waits for the first of those still to answer, and takes those that
// follow close behind.
func (a answers) next() answers {
	next := answers{said: map[string]string{}, rest: a.rest, left: a.left}
	var together <-chan time.Time
	for next.left > 0 {
		select {
		case come := <-next.rest:
			next.said[come.dir] = come.said
			next.left--
			if together == nil {
				together = time.After(answersTogether)
			}
		case <-together:
			return next
		}
	}
	return next
}

// unasked is each of dirs not in asked, once, and asked with those in it too. The
// asked given stays as it is, since earlier models share it.
func unasked(dirs []string, asked map[string]bool) ([]string, map[string]bool) {
	dirs = slices.Compact(slices.Sorted(slices.Values(dirs)))
	dirs = slices.DeleteFunc(dirs, func(dir string) bool { return dir == "" || asked[dir] })
	next := make(map[string]bool, len(asked)+len(dirs))
	maps.Copy(next, asked)
	for _, dir := range dirs {
		next[dir] = true
	}
	return dirs, next
}

// withKey is m with v at key, and withoutKey m with nothing there, m itself unchanged.
func withKey[V any](m map[string]V, key string, v V) map[string]V {
	next := maps.Clone(m)
	if next == nil {
		next = map[string]V{}
	}
	next[key] = v
	return next
}

func withoutKey[V any](m map[string]V, key string) map[string]V {
	next := maps.Clone(m)
	delete(next, key)
	return next
}

// joined is known with said over it, neither changed.
func joined(known, said map[string]string) map[string]string {
	next := make(map[string]string, len(known)+len(said))
	maps.Copy(next, known)
	maps.Copy(next, said)
	return next
}

type dirKeysMsg struct{ answers }

// findKeys asks the disk for the key of each folder there is to place a session
// by.
func (m *Model) findKeys() tea.Cmd {
	return m.askKeys(m.places.folders(m.sessions, m.catalog))
}

// askKeys asks the disk for the key of each of dirs, once each.
func (m *Model) askKeys(dirs []string) tea.Cmd {
	if m.dirKey == nil {
		return nil
	}
	dirs, m.dirsAsked = unasked(dirs, m.dirsAsked)
	if len(dirs) == 0 {
		return nil
	}
	key := m.dirKey
	return func() tea.Msg { return dirKeysMsg{askEach(dirs, key)} }
}

// takeInKeys places the sessions by the keys found, where any isn't as its
// folder was spelled, and waits for the rest.
func (m *Model) takeInKeys(msg dirKeysMsg) tea.Cmd {
	news := false
	for dir, key := range msg.said {
		news = news || key != m.keyOf(dir)
	}
	if news {
		m.dirKeys = joined(m.dirKeys, msg.said)
		m.showCatalog()
		m.rebuildSessionList()
	}
	if msg.left == 0 {
		return nil
	}
	return func() tea.Msg { return dirKeysMsg{msg.next()} }
}

// placesFoundMsg is the repository found for each cwd asked of, empty for one
// that has gone.
type placesFoundMsg struct{ answers }

// findUnplaced asks git for the project of each session with no directory
// recorded, by its cwd, once each.
func (m *Model) findUnplaced() tea.Cmd {
	if m.dirRunner == nil {
		return nil
	}
	cwds, asked := unasked(m.places.unplaced(m.sessions), m.cwdsAsked)
	m.cwdsAsked = asked
	if len(cwds) == 0 {
		return nil
	}
	return m.findDirs(cwds)
}

func (m Model) findDirs(cwds []string) tea.Cmd {
	find := projectOf(m.dirRunner)
	return func() tea.Msg { return placesFoundMsg{askEach(cwds, find)} }
}

// takeInPlaces places the sessions by the repositories found, and waits for the
// rest.
func (m *Model) takeInPlaces(msg placesFoundMsg) tea.Cmd {
	m.places.found = joined(m.places.found, msg.said)
	m.rebuildSessionList()
	if msg.left == 0 {
		return m.findKeys()
	}
	return tea.Batch(m.findKeys(), func() tea.Msg { return placesFoundMsg{msg.next()} })
}
