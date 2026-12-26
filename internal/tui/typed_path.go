package tui

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// folderReads is what the disk has said of the folders the cards offer: what is at
// each path asked after, and inside the folders in each folder read. asking and
// askingTyped are the reads that have yet to answer, of what is stored and of what
// is typed.
type folderReads struct {
	looks               map[string]FolderLook
	inside              map[string][]string
	asking, askingTyped map[string]bool
}

// cleared forgets all but the reads still to answer, so none is asked again.
func (r folderReads) cleared() folderReads {
	return folderReads{asking: r.asking, askingTyped: r.askingTyped}
}

// typedPath is the path text is, false where it is none.
func (m Model) typedPath(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == "" || !strings.HasPrefix(text, ".") && !strings.Contains(text, "/") && text != "~" {
		return "", false
	}
	return m.fullPath(text)
}

// fullPath is path from the root, false where nothing says where it is from. One
// from no root is from where Portal was run, as portal open takes it.
func (m Model) fullPath(path string) (string, bool) {
	underHome := path == "~" || strings.HasPrefix(path, "~/")
	switch {
	case underHome && m.home != "":
		return filepath.Join(m.home, path[1:]), true
	case underHome, path == "":
		return "", false
	case filepath.IsAbs(path):
		return filepath.Clean(path), true
	case m.cwd != "":
		return filepath.Join(m.cwd, path), true
	}
	return "", false
}

// typedPathUntold reports whether text is a path that the disk has yet to say
// anything of. Nothing else is highlighted meanwhile: Enter would act on another
// folder than was typed.
func (m Model) typedPathUntold(text string) bool {
	path, ok := m.typedPath(text)
	return ok && m.reads.looks[path] == ""
}

// typedFolder is the folder at the path text is, once it is known to be one.
func (m Model) typedFolder(text string) []startFolder {
	path, ok := m.typedPath(text)
	if !ok || m.reads.looks[path] != FolderThere {
		return nil
	}
	f := m.folderIn(path, path)
	f.typed = true
	return []startFolder{f}
}

// beside is the folder whose own folders text, a path being typed, may go on to,
// and what the name of one must begin with.
func (m Model) beside(text string) (dir, prefix string, ok bool) {
	path, ok := m.typedPath(text)
	if !ok {
		return "", "", false
	}
	text = strings.TrimSpace(text)
	if last := text[strings.LastIndex(text, "/")+1:]; last != "" && last != "~" && last != "." && last != ".." {
		return filepath.Dir(path), last, true
	}
	return path, "", true
}

// withBesideTyped is folders and those that text may go on to be the path of. Those
// whose name begins with a dot wait for it to be typed.
func (m Model) withBesideTyped(text string, folders []startFolder) []startFolder {
	dir, prefix, ok := m.beside(text)
	if !ok {
		return folders
	}
	has := make(map[string]bool, len(folders))
	for _, f := range folders {
		has[f.key] = true
	}
	inside := m.reads.inside[dir]
	folders = slices.Grow(folders, len(inside))
	for _, folder := range inside {
		name := folder[strings.LastIndex(folder, "/")+1:]
		if len(name) < len(prefix) || !strings.EqualFold(name[:len(prefix)], prefix) || prefix == "" && strings.HasPrefix(name, ".") {
			continue
		}
		if key := m.keyOf(folder); !has[key] {
			folders = append(folders, startFolder{dir: folder, key: key, placed: folder})
		}
	}
	return folders
}

// nothingAtPath says why no folder is offered at the path text is, false where it is
// no path.
func (m Model) nothingAtPath(text string) (string, bool) {
	path, isPath := m.typedPath(text)
	switch look := m.reads.looks[path]; {
	case !isPath:
		return "", false
	case look == "":
		return "Looking for that folder", true
	case look == FolderUntold:
		return "Portal can't read that folder", true
	}
	return "No folder there", true
}

// mostAsked is how many reads of what is typed may be under way at once, since a
// mount that has gone holds each of its own for good.
const mostAsked = 8

type (
	folderLooksMsg struct{ answers }
	typedLookMsg   struct {
		path string
		look FolderLook
	}
	insideMsg struct {
		dir     string
		folders []string
	}
)

// askTyped asks what is at the path text is, and for the folders beside it, but
// nothing at or under a path that has yet to answer: a mount that has gone would
// hold every letter's.
func (m *Model) askTyped(text string) tea.Cmd {
	s := &m.reads
	path, ok := m.typedPath(text)
	if !ok || len(s.askingTyped) >= mostAsked || m.unanswered(path) {
		return nil
	}
	folders := m.folders
	var look, list tea.Cmd
	if s.looks[path] == "" {
		_, s.askingTyped = unasked([]string{path}, s.askingTyped)
		look = func() tea.Msg { return typedLookMsg{path, folders.Look(path)} }
	}
	dir, _, _ := m.beside(text)
	if _, read := s.inside[dir]; !read {
		_, s.askingTyped = unasked([]string{listing(dir)}, s.askingTyped)
		list = func() tea.Msg { return insideMsg{dir, folders.Folders(dir)} }
	}
	return tea.Batch(look, list)
}

// listing is what the read of dir's own folders is asked after as, apart from
// the look at dir itself.
func listing(dir string) string { return strings.TrimSuffix(dir, "/") + "/" }

// unanswered reports whether a read of path, or of any folder over it, has yet to
// answer.
func (m Model) unanswered(path string) bool {
	s := m.reads
	for ; ; path = filepath.Dir(path) {
		if s.asking[path] || s.askingTyped[path] || s.askingTyped[listing(path)] {
			return true
		}
		if path == filepath.Dir(path) {
			return false
		}
	}
}

// takeInLooks takes in what the disk said of the stored folders, and waits for
// the rest.
func (m *Model) takeInLooks(msg folderLooksMsg) tea.Cmd {
	looks, asking := maps.Clone(m.reads.looks), maps.Clone(m.reads.asking)
	if looks == nil {
		looks = make(map[string]FolderLook, len(msg.said))
	}
	for dir, look := range msg.said {
		looks[dir] = FolderLook(look)
		delete(asking, dir)
	}
	m.reads.looks, m.reads.asking = looks, asking
	if msg.left == 0 {
		return nil
	}
	return func() tea.Msg { return folderLooksMsg{msg.next()} }
}

func (m *Model) takeInTypedLook(msg typedLookMsg) {
	m.reads.looks = withKey(m.reads.looks, msg.path, msg.look)
	m.reads.askingTyped = withoutKey(m.reads.askingTyped, msg.path)
}

func (m *Model) takeInInside(msg insideMsg) {
	folders := slices.SortedFunc(slices.Values(msg.folders), func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
	})
	m.reads.inside = withKey(m.reads.inside, msg.dir, folders)
	m.reads.askingTyped = withoutKey(m.reads.askingTyped, listing(msg.dir))
}
