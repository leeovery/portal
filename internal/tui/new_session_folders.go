package tui

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
)

// startFolder is a folder the new-session card offers to start a session in.
type startFolder struct {
	dir, name string
	// project is the one it is in, stored false where none is, and placed the
	// folder its group is told by.
	project project.Project
	stored  bool
	placed  string
	// here is that Portal was run from it, and typed that it is the path typed.
	here, typed bool
	// named is that only an alias leads to it, so it is offered only by one.
	named bool
}

// startFolders are the folders the card offers, for what is typed in it: the one
// Portal was run from, then the projects by last use, but for those of a hidden
// group, which wait to be typed for. A path typed comes before what else matches,
// and the folders beside it after.
func (m Model) startFolders() []startFolder {
	text := strings.TrimSpace(m.newSession.input.Value())
	aliases := m.aliasesByFolder()
	known := m.knownFolders()
	if text == "" {
		hidden := m.hiddenGroups()
		return slices.DeleteFunc(known, func(f startFolder) bool {
			return f.named || !f.here && slices.Contains(hidden, m.projectIndex.Group(f.placed))
		})
	}
	var exact, matched []startFolder
	for _, f := range known {
		switch names := append(aliases[m.keyOf(f.dir)], f.name); {
		case slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, text) }):
			exact = append(exact, f)
		case m.matches(f, names, strings.ToLower(text)):
			matched = append(matched, f)
		}
	}
	return m.onePerFolder(slices.Concat(m.typedFolder(), exact, matched, m.besideTyped()))
}

// knownFolders are the folders the card has of its own: the one Portal was run
// from, the projects by last use, and those an alias names that are no project.
func (m Model) knownFolders() []startFolder {
	var known []startFolder
	if m.cwd != "" {
		f := m.folderIn(m.cwd, cmp.Or(m.foundDirs[m.cwd], m.cwd))
		f.here = true
		known = append(known, f)
	}
	for _, p := range m.catalog.Projects {
		known = append(known, startFolder{dir: p.Path, name: p.Name, project: p, stored: true, placed: p.Path})
	}
	for _, name := range slices.Sorted(maps.Keys(m.newSession.aliases)) {
		if dir := m.newSession.aliases[name]; m.newSession.looks[dir] == FolderThere {
			f := m.folderIn(dir, dir)
			f.named = true
			known = append(known, f)
		}
	}
	return m.onePerFolder(known)
}

// folderIn is the folder dir, in the project at projectDir.
func (m Model) folderIn(dir, projectDir string) startFolder {
	stored, _, ok := m.projectIndex.Match(projectDir)
	return startFolder{dir: dir, name: cmp.Or(stored.Name, project.DefaultName(projectDir)), project: stored, stored: ok, placed: projectDir}
}

// onePerFolder keeps the first of folders for each folder, however spelled.
func (m Model) onePerFolder(folders []startFolder) []startFolder {
	seen := make(map[string]bool, len(folders))
	return slices.DeleteFunc(folders, func(f startFolder) bool {
		key := m.keyOf(f.dir)
		again := seen[key]
		seen[key] = true
		return again
	})
}

func (m Model) aliasesByFolder() map[string][]string {
	names := map[string][]string{}
	for name, dir := range m.newSession.aliases {
		names[m.keyOf(dir)] = append(names[m.keyOf(dir)], name)
	}
	return names
}

// matches reports whether want, in lower case, is part of f's folder, its group
// or any of its names.
func (m Model) matches(f startFolder, names []string, want string) bool {
	told := append(names, m.projectIndex.Group(f.placed), f.dir, m.shortDir(f.dir))
	return slices.ContainsFunc(told, func(s string) bool { return strings.Contains(strings.ToLower(s), want) })
}

func (m Model) shortDir(dir string) string { return resolver.AbbreviateHome(m.home, dir) }

// startAt is where dir is among folders, by whatever spelling, -1 where it isn't.
func (m Model) startAt(folders []startFolder, dir string) int {
	if dir == "" {
		return -1
	}
	if i := slices.IndexFunc(folders, func(f startFolder) bool { return f.dir == dir }); i >= 0 {
		return i
	}
	key := m.keyOf(dir)
	return slices.IndexFunc(folders, func(f startFolder) bool { return m.keyOf(f.dir) == key })
}

// typedPath is the path typed, false where what is typed is none. One from no
// root is from where Portal was run, as portal open takes it.
func (m Model) typedPath() (string, bool) {
	text := strings.TrimSpace(m.newSession.input.Value())
	underHome := text == "~" || strings.HasPrefix(text, "~/")
	switch {
	case underHome && m.home != "":
		return filepath.Join(m.home, text[1:]), true
	case underHome, text == "":
		return "", false
	case filepath.IsAbs(text):
		return filepath.Clean(text), true
	case m.cwd != "" && (text[0] == '.' || strings.Contains(text, "/")):
		return filepath.Join(m.cwd, text), true
	}
	return "", false
}

// typedPathUntold reports whether a path is typed that the disk has yet to say
// anything of. Nothing else is highlighted meanwhile: Enter would start a session
// elsewhere than what was typed.
func (m Model) typedPathUntold() bool {
	path, ok := m.typedPath()
	return ok && m.newSession.looks[path] == ""
}

// typedFolder is the folder at the path typed, once it is known to be one.
func (m Model) typedFolder() []startFolder {
	path, ok := m.typedPath()
	if !ok || m.newSession.looks[path] != FolderThere {
		return nil
	}
	f := m.folderIn(path, path)
	f.typed = true
	return []startFolder{f}
}

// beside is the folder whose own folders a path being typed may go on to, and
// what the name of one must begin with.
func (m Model) beside() (dir, prefix string, ok bool) {
	path, ok := m.typedPath()
	if !ok {
		return "", "", false
	}
	text := strings.TrimSpace(m.newSession.input.Value())
	if last := text[strings.LastIndex(text, "/")+1:]; last != "" && last != "~" && last != "." && last != ".." {
		return filepath.Dir(path), last, true
	}
	return path, "", true
}

// besideTyped are the folders that what is typed may go on to be the path of.
// Those whose name begins with a dot wait for it to be typed.
func (m Model) besideTyped() []startFolder {
	dir, prefix, ok := m.beside()
	if !ok {
		return nil
	}
	inside := m.newSession.inside[dir]
	beside := make([]startFolder, 0, len(inside))
	for _, folder := range inside {
		name := filepath.Base(folder)
		if len(name) < len(prefix) || !strings.EqualFold(name[:len(prefix)], prefix) || prefix == "" && name[0] == '.' {
			continue
		}
		beside = append(beside, m.folderIn(folder, folder))
	}
	return beside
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

// askFolders asks the disk what is still to be known of what the card shows:
// whether each project's folder is there, which project Portal was run from, and
// what is at the path typed and beside it.
func (m *Model) askFolders() tea.Cmd {
	if m.folders == nil {
		return m.askPlaceHere()
	}
	return tea.Batch(m.askPlaceHere(), m.askStored(), m.askTyped())
}

func (m *Model) askStored() tea.Cmd {
	dirs := slices.Collect(maps.Values(m.newSession.aliases))
	for _, p := range m.catalog.Projects {
		dirs = append(dirs, p.Path)
	}
	dirs = slices.DeleteFunc(dirs, func(dir string) bool { return m.newSession.looks[dir] != "" })
	dirs, m.newSession.asking = unasked(dirs, m.newSession.asking)
	if len(dirs) == 0 {
		return nil
	}
	folders := m.folders
	return func() tea.Msg {
		return folderLooksMsg{askEach(dirs, func(dir string) string { return string(folders.Look(dir)) })}
	}
}

// askTyped asks what is at the path typed, and for the folders beside it, but
// nothing at or under a path that has yet to answer: a mount that has gone would
// hold every letter's.
func (m *Model) askTyped() tea.Cmd {
	s := &m.newSession
	path, ok := m.typedPath()
	if !ok || len(s.askingTyped) >= mostAsked || m.unanswered(path) {
		return nil
	}
	folders := m.folders
	var look, list tea.Cmd
	if s.looks[path] == "" {
		_, s.askingTyped = unasked([]string{path}, s.askingTyped)
		look = func() tea.Msg { return typedLookMsg{path, folders.Look(path)} }
	}
	dir, _, _ := m.beside()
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
	s := m.newSession
	for ; ; path = filepath.Dir(path) {
		if s.asking[path] || s.askingTyped[path] || s.askingTyped[listing(path)] {
			return true
		}
		if path == filepath.Dir(path) {
			return false
		}
	}
}

// askPlaceHere asks git, once, for the project of the folder Portal was run from.
func (m *Model) askPlaceHere() tea.Cmd {
	if m.dirRunner == nil {
		return nil
	}
	var here []string
	if here, m.cwdsAsked = unasked([]string{m.cwd}, m.cwdsAsked); len(here) == 0 {
		return nil
	}
	return m.findDirs(here)
}

// takeInLooks takes in what the disk said of the stored folders, and waits for
// the rest.
func (m *Model) takeInLooks(msg folderLooksMsg) tea.Cmd {
	for dir, look := range msg.said {
		m.newSession.looks = withKey(m.newSession.looks, dir, FolderLook(look))
		m.newSession.asking = withoutKey(m.newSession.asking, dir)
	}
	if msg.left == 0 {
		return nil
	}
	return func() tea.Msg { return folderLooksMsg{msg.next()} }
}

func (m *Model) takeInTypedLook(msg typedLookMsg) {
	m.newSession.looks = withKey(m.newSession.looks, msg.path, msg.look)
	m.newSession.askingTyped = withoutKey(m.newSession.askingTyped, msg.path)
}

func (m *Model) takeInInside(msg insideMsg) {
	folders := slices.SortedFunc(slices.Values(msg.folders), func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
	})
	m.newSession.inside = withKey(m.newSession.inside, msg.dir, folders)
	m.newSession.askingTyped = withoutKey(m.newSession.askingTyped, listing(msg.dir))
}

// dirsOf is where each of folders is, which the card's list tells them by.
func dirsOf(folders []startFolder) []string {
	dirs := make([]string, len(folders))
	for i, f := range folders {
		dirs[i] = f.dir
	}
	return dirs
}

// startColumns is where each of a row's parts begins, and those it has no room
// for zero.
type startColumns struct{ group, folder int }

const (
	startNameColumn  = 2
	leastStartName   = 12
	mostStartName    = 22
	leastStartGroup  = 10
	mostStartGroup   = 14
	leastStartFolder = 12
	hereLabel        = "you're here"
	goneLabel        = "not there"
	// What they say where the folders have no room, each no wider than an age.
	hereShort = "here"
	goneShort = "gone"
)

// startColumns fits the columns to the names and groups there are, and to pen:
// the folders go first where it has no room for every one, then the groups.
func (m Model) startColumns(pen cardPen) startColumns {
	name, group := leastStartName, leastStartGroup
	for _, f := range m.knownFolders() {
		name = min(max(name, ansi.StringWidth(f.name)), mostStartName)
		group = min(max(group, ansi.StringWidth(m.projectIndex.Group(f.placed))), mostStartGroup)
	}
	edge := pen.width - 2*cardListInset - cardListEdge - ageCells - cellGap
	at := startColumns{group: startNameColumn + name + cellGap}
	at.folder = at.group + group + cellGap
	switch {
	case edge-at.folder >= leastStartFolder:
		return at
	case edge-group-cellGap-startNameColumn >= leastStartName:
		return startColumns{group: edge - group}
	}
	return startColumns{}
}

func (m Model) drawStart(row *rowCells, f startFolder, at startColumns) {
	name, group, folder, end := plain(textTertiary), plain(textMuted), plain(textSubtle), m.startEnd(f, at.folder == 0)
	if row.chosen {
		name, group, folder = bold(textPrimary), plain(textTertiary), plain(textTertiary)
		if m.newSession.looks[f.dir] != FolderGone {
			end.ink = plain(textTertiary)
		}
	}
	last := row.width - cardListEdge
	edge := last - max(ageCells, ansi.StringWidth(end.text)) - cellGap
	// before is where what comes before column ends, one there is no room for
	// leaving the row to the end's.
	before := func(column int) int {
		if column == 0 {
			return edge
		}
		return min(column-cellGap, edge)
	}

	label := f.name
	if at.folder == 0 && m.nameShared(f) {
		label = filepath.Base(filepath.Dir(f.dir)) + "/" + label
	}
	row.to(startNameColumn)
	row.putWithin(before(at.group), name, label)
	if at.group > 0 && at.group < edge {
		row.to(at.group)
		row.putWithin(before(at.folder), group, m.projectIndex.Group(f.placed))
	}
	if at.folder > 0 && at.folder < edge {
		row.to(at.folder)
		row.put(folder, cutAtStart(m.shortDir(f.dir), edge-row.at))
	}
	row.endBy(last, end)
}

// startEnd is what a folder's row ends in: that Portal was run from it, that it
// isn't there, or when a session was last started in it.
func (m Model) startEnd(f startFolder, short bool) inkedText {
	here, gone := hereLabel, goneLabel
	if short {
		here, gone = hereShort, goneShort
	}
	switch {
	case m.newSession.looks[f.dir] == FolderGone:
		return inkedText{plain(stateDestructive), gone}
	case f.here:
		return inkedText{plain(textMuted), here}
	}
	return inkedText{plain(textMuted), agoLabel(f.project.LastUsed, m.newSession.asOf)}
}

// nameShared reports whether another folder the card offers goes by f's name.
func (m Model) nameShared(f startFolder) bool {
	return slices.ContainsFunc(m.catalog.Projects, func(p project.Project) bool {
		return p.Name == f.name && m.keyOf(p.Path) != m.keyOf(f.dir)
	})
}

// cutAtStart is text in no more than room cells, its end kept: that is what tells
// a folder from those beside it.
func cutAtStart(text string, room int) string {
	over := ansi.StringWidth(text) - room
	if over <= 0 {
		return text
	}
	if room <= 0 {
		return ""
	}
	return ansi.TruncateLeft(text, over+1, "…")
}
