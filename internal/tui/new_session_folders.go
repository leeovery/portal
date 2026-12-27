package tui

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
)

// startFolder is a folder the new-session card offers to start a session in.
type startFolder struct {
	dir string
	// name is empty for one only the disk knows of, until told says it: there can
	// be thousands beside a path being typed.
	name string
	// key tells it from the others however it is spelled, placed is the folder of
	// the project it is in, and used when a session was last started in that.
	key, placed string
	used        time.Time
	// here is that Portal was run from it, and typed that it is the path typed.
	here, typed bool
	// named is that only an alias leads to it, so it is offered only by one.
	named bool
}

// offeredFolders are the folders the card offers, dirs being where each is, and
// name and group the widest name and group of those it knows of, whatever is typed.
type offeredFolders struct {
	folders     []startFolder
	dirs        []string
	name, group int
	workedOut   bool
}

// offeredOf is folders as a card offers them.
func offeredOf(folders []startFolder) offeredFolders {
	o := offeredFolders{folders: folders, dirs: make([]string, len(folders)), workedOut: true}
	for i, f := range folders {
		o.dirs[i] = f.dir
	}
	return o
}

// offers are the folders the card offers, as they were last worked out.
func (m Model) offers() offeredFolders {
	if o := m.newSession.offered; o.workedOut {
		return o
	}
	return m.workOutOffered()
}

func (m Model) workOutOffered() offeredFolders {
	known := m.knownFolders()
	name, group := 0, 0
	for _, f := range known {
		name = max(name, ansi.StringWidth(f.name))
		group = max(group, ansi.StringWidth(m.places.index.Group(f.placed)))
	}
	o := offeredOf(m.startFolders(known))
	o.name, o.group = name, group
	return o
}

// projectsToCome reports whether something is typed that a project may be meant
// by, the projects still to be read.
func (m Model) projectsToCome() bool {
	return m.projectStore != nil && !m.projectsLoaded && strings.TrimSpace(m.newSession.input.Value()) != ""
}

// startFolders are those of known the card offers, for what is typed in it: the one
// Portal was run from, then the projects by last use, but for those of a hidden
// group, which wait to be typed for. A path typed comes before what else matches, the
// best first after one of that very name, and the folders beside it after.
func (m Model) startFolders(known []startFolder) []startFolder {
	text := strings.TrimSpace(m.newSession.input.Value())
	aliases := m.aliasesByFolder()
	if text == "" {
		hidden := m.hiddenGroups()
		return slices.DeleteFunc(known, func(f startFolder) bool {
			return f.named || !f.here && slices.Contains(hidden, m.places.index.Group(f.placed))
		})
	}
	var exact []startFolder
	var matched []matchedFolder
	for _, f := range known {
		switch names := append(aliases[f.key], f.name); {
		case slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, text) }):
			exact = append(exact, f)
		default:
			if found, ok := m.matches(f, names, text); ok {
				matched = append(matched, matchedFolder{f, found})
			}
		}
	}
	slices.SortStableFunc(matched, func(a, b matchedFolder) int { return byBest(a.match, b.match) })
	found := exact
	for _, f := range matched {
		found = append(found, f.startFolder)
	}
	return m.withBesideTyped(text, onePerFolder(append(m.typedFolder(text), found...)))
}

// matchedFolder is a folder what is typed is found in, and how well.
type matchedFolder struct {
	startFolder
	match
}

// knownFolders are the folders the card has of its own: the one Portal was run
// from, the projects by last use, and those an alias names that are no project.
func (m Model) knownFolders() []startFolder {
	var known []startFolder
	if m.cwd != "" {
		f := m.folderIn(m.cwd, cmp.Or(m.places.found[m.cwd], m.cwd))
		f.here = true
		known = append(known, f)
	}
	for _, p := range m.catalog.Projects {
		known = append(known, startFolder{dir: p.Path, name: p.Name, key: m.keyOf(p.Path), placed: p.Path, used: p.LastUsed})
	}
	for _, name := range slices.Sorted(maps.Keys(m.newSession.aliases)) {
		if dir := m.newSession.aliases[name]; m.reads.looks[dir] == FolderThere {
			f := m.folderIn(dir, dir)
			f.named = true
			known = append(known, f)
		}
	}
	return onePerFolder(known)
}

// told is f with its name.
func (m Model) told(f startFolder) startFolder {
	if f.name != "" {
		return f
	}
	return m.folderIn(f.dir, f.placed)
}

// folderIn is the folder dir, in the project at projectDir.
func (m Model) folderIn(dir, projectDir string) startFolder {
	stored, _, _ := m.places.index.Match(projectDir)
	return startFolder{dir: dir, name: cmp.Or(stored.Name, project.DefaultName(projectDir)), key: m.keyOf(dir), placed: projectDir, used: stored.LastUsed}
}

// onePerFolder keeps the first of folders for each folder, however spelled.
func onePerFolder(folders []startFolder) []startFolder {
	seen := make(map[string]bool, len(folders))
	return slices.DeleteFunc(folders, func(f startFolder) bool {
		again := seen[f.key]
		seen[f.key] = true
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

// matches is how well any of f's names has want, whole or its letters scattered, or its
// folder or its group has it whole: scattered there, a word would find most of them.
func (m Model) matches(f startFolder, names []string, want string) (best match, ok bool) {
	better := func(found match) {
		if !ok || byBest(found, best) < 0 {
			best, ok = found, true
		}
	}
	for _, name := range names {
		if in, has := found(want, name); has {
			better(in)
		}
	}
	for _, text := range []string{m.shortDir(f.dir), m.places.index.Group(f.placed)} {
		if in, _ := found(want, text); in.whole {
			better(in)
		}
	}
	return best, ok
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
	return slices.IndexFunc(folders, func(f startFolder) bool { return f.key == key })
}

// askFolders asks the disk what is still to be known of what the card shows:
// whether each project's folder is there, which project Portal was run from, and
// what is at the path typed and beside it.
func (m *Model) askFolders() tea.Cmd {
	if m.folders == nil {
		return m.askPlaceHere()
	}
	return tea.Batch(m.askPlaceHere(), m.askStored(), m.askTyped(m.newSession.input.Value()))
}

func (m *Model) askStored() tea.Cmd {
	dirs := slices.Collect(maps.Values(m.newSession.aliases))
	for _, p := range m.catalog.Projects {
		dirs = append(dirs, p.Path)
	}
	dirs = slices.DeleteFunc(dirs, func(dir string) bool { return m.reads.looks[dir] != "" })
	dirs, m.reads.asking = unasked(dirs, m.reads.asking)
	if len(dirs) == 0 {
		return nil
	}
	folders := m.folders
	return func() tea.Msg {
		return folderLooksMsg{askEach(dirs, func(dir string) string { return string(folders.Look(dir)) })}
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

// columns fits the columns to the names and groups there are, and to pen:
// the folders go first where it has no room for every one, then the groups.
func (o offeredFolders) columns(pen cardPen) startColumns {
	name, group := clampInt(o.name, leastStartName, mostStartName), clampInt(o.group, leastStartGroup, mostStartGroup)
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
		name, group, folder = highlightedName(), plain(textTertiary), plain(textTertiary)
		if m.reads.looks[f.dir] != FolderGone {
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
	row.putWithin(before(at.group), name, oneLine(label))
	if at.group > 0 && at.group < edge {
		row.to(at.group)
		row.putWithin(before(at.folder), group, m.places.index.Group(f.placed))
	}
	if at.folder > 0 && at.folder < edge {
		row.to(at.folder)
		row.put(folder, endOf(oneLine(m.shortDir(f.dir)), edge-row.at))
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
	case m.reads.looks[f.dir] == FolderGone:
		return inkedText{plain(stateDestructive), gone}
	case f.here:
		return inkedText{plain(textMuted), here}
	}
	return inkedText{plain(textMuted), agoLabel(f.used, m.newSession.asOf)}
}

// nameShared reports whether another folder the card offers goes by f's name.
func (m Model) nameShared(f startFolder) bool {
	return slices.ContainsFunc(m.catalog.Projects, func(p project.Project) bool {
		return p.Name == f.name && m.keyOf(p.Path) != m.keyOf(f.dir)
	})
}
