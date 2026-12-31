package tui

import (
	"maps"
	"slices"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// FoldPersister keeps what the list has folded, changing it as it is
// kept now, which another picker may have changed since this one opened.
type FoldPersister interface {
	ChangeFolds(change func(prefs.Folds) prefs.Folds) error
}

// folds are the headings folded away, each by its line, so a fold follows a group or a
// state wherever that comes to stand. One is never changed: earlier models share it.
type folds map[lineID]bool

func foldsFrom(p prefs.Folds) folds {
	f := folds{}
	for _, group := range p.Folded {
		f[groupLine(group)] = true
	}
	for _, state := range p.States {
		f[lineID{lineState, state}] = true
	}
	return f
}

func (f folds) saved() prefs.Folds {
	return prefs.Folds{Folded: f.keys(lineGroup), States: f.keys(lineState)}
}

// keys are those of the headings of kind folded.
func (f folds) keys(kind lineKind) []string {
	var keys []string
	for id := range f {
		if id.kind == kind {
			keys = append(keys, id.key)
		}
	}
	slices.Sort(keys)
	return keys
}

// with is f with heading folded, or open.
func (f folds) with(heading lineID, folded bool) folds {
	next := folds{}
	maps.Copy(next, f)
	if folded {
		next[heading] = true
	} else {
		delete(next, heading)
	}
	return next
}

// renamed is f with the group n names folded as it was, under its new name. One made
// has nothing of an old one's of the name.
func (f folds) renamed(n naming) folds {
	folded := n.was != "" && f[groupLine(n.was)]
	if n.was != "" {
		f = f.with(groupLine(n.was), false)
	}
	return f.with(groupLine(n.now), folded)
}

// notIn are the groups f has folded that c doesn't name, so one made later under an old
// one's name opens as any new one does.
func (f folds) notIn(c project.Catalog) []lineID {
	known := map[lineID]bool{groupLine(""): true}
	for _, g := range c.Groups {
		known[groupLine(g.Name)] = true
	}
	var gone []lineID
	for id := range f {
		if id.kind == lineGroup && !known[id] {
			gone = append(gone, id)
		}
	}
	return gone
}

// WithFolds opens the list folded as saved has it.
func WithFolds(saved prefs.Folds) Option {
	return func(m *Model) { m.folds = foldsFrom(saved) }
}

// WithFoldPersister keeps what is folded through p. Without it, a fold lasts
// as long as the picker.
func WithFoldPersister(p FoldPersister) Option {
	return func(m *Model) { m.foldPersister = p }
}

// foldHeading folds away what is under h, or opens it, whichever it was for as h stood in
// seen, the highlight on it. Where that is so by now it only forgets the pictures, as a
// change would, so the next key is for the heading as it is.
func (m Model) foldHeading(h HeadingItem, seen picture) Model {
	m.highlight(h.id)
	fold := !seen.asSeen(h).folded
	if fold == h.folded {
		m.forgetPictures()
		return m
	}
	m.setFolded(h.id, fold)
	return m
}

// setFolded folds heading away, or opens it: for this picker alone where it stands over
// those killed or a hidden group, which the next opens with shut.
func (m *Model) setFolded(heading lineID, folded bool) {
	m.shutHidden(heading)
	switch {
	case heading == killedLine:
		m.killedOpen = !folded
	case !slices.Contains(hiddenLines(m.catalog), heading):
		m.changeFolds(func(all folds) folds { return all.with(heading, folded) })
	case !folded:
		m.hiddenOpen = slices.Concat(m.hiddenOpen, []lineID{heading})
	}
	m.rebuildSessionList()
}

// foldsShown are the folds as the list has them: those kept, those killed and every
// hidden group being folded away besides but where this picker has them open.
func (m Model) foldsShown() folds {
	shown := m.folds.with(killedLine, !m.killedOpen)
	for _, heading := range hiddenLines(m.catalog) {
		shown[heading] = true
	}
	for _, heading := range m.hiddenOpen {
		delete(shown, heading)
	}
	return shown
}

// shutHidden has heading open no more as a hidden group's.
func (m *Model) shutHidden(heading lineID) {
	m.hiddenOpen = slices.DeleteFunc(slices.Clone(m.hiddenOpen), func(id lineID) bool { return id == heading })
}

// shutNewlyHidden folds away each group that stored, about to be taken in, has as hidden
// where none was, and forgets those it no longer has.
func (m *Model) shutNewlyHidden(stored project.Catalog) {
	hiddenBefore := slices.Concat(hiddenLines(m.storedCatalog), hiddenLines(m.catalog))
	m.hiddenOpen = slices.DeleteFunc(slices.Clone(m.hiddenOpen), func(id lineID) bool {
		i := slices.IndexFunc(stored.Groups, func(g project.Group) bool { return groupLine(g.Name) == id })
		return i < 0 || stored.Groups[i].Hidden && !slices.Contains(hiddenBefore, id)
	})
}

// stayingOpen is what becomes of the folds once the groups headings are of are shown again,
// those this picker has open to stay so, nil where it has none.
func (m Model) stayingOpen(headings []lineID) func(folds) folds {
	open := slices.DeleteFunc(slices.Clone(headings), func(id lineID) bool { return !slices.Contains(m.hiddenOpen, id) })
	if len(open) == 0 {
		return nil
	}
	return func(f folds) folds {
		for _, heading := range open {
			f = f.with(heading, false)
		}
		return f
	}
}

// changeFolds makes one change to the folds, here and as they are kept.
func (m *Model) changeFolds(change func(folds) folds) {
	m.folds = change(m.folds)
	keepFolds(m.foldPersister, change)
}

// keepFolds makes change to the folds as p keeps them, nil keeping none. It is
// best-effort, as keeping the order is.
func keepFolds(p FoldPersister, change func(folds) folds) {
	if p != nil {
		_ = p.ChangeFolds(func(kept prefs.Folds) prefs.Folds { return change(foldsFrom(kept)).saved() })
	}
}

// forgetFoldsGone drops the folds of groups the projects no longer name. One being
// deleted here is there until that is stored.
func (m *Model) forgetFoldsGone() {
	gone := m.folds.notIn(m.storedCatalog)
	if len(gone) == 0 {
		return
	}
	m.changeFolds(func(f folds) folds {
		for _, group := range gone {
			f = f.with(group, false)
		}
		return f
	})
}

// hiddenGroups are the names of the groups hidden.
func (m Model) hiddenGroups() []string { return hiddenIn(m.catalog) }

func hiddenIn(c project.Catalog) []string {
	var hidden []string
	for _, g := range c.Groups {
		if g.Hidden {
			hidden = append(hidden, g.Name)
		}
	}
	return hidden
}

// hiddenLines are the lines of the headings of the groups c hides.
func hiddenLines(c project.Catalog) []lineID {
	var lines []lineID
	for _, group := range hiddenIn(c) {
		lines = append(lines, groupLine(group))
	}
	return lines
}

// hides is the group the hide key hides on item, or shows again where it is hidden,
// empty for none. The sessions in none are no group, so there is nothing to hide.
func (m Model) hides(item list.Item) (group string, hidden bool) {
	if m.groupEditor == nil || !m.sessionList.byGroup() {
		return "", false
	}
	group = groupOf(item)
	return group, slices.Contains(m.hiddenGroups(), group)
}

// handleHideKey hides the group highlighted, or shows it again, whichever it was for as the
// user saw the group, the highlight on its heading. Where that is so by now it only forgets
// the pictures, as foldHeading does.
func (m Model) handleHideKey() (tea.Model, tea.Cmd) {
	group, hidden := m.hides(m.chosenItem())
	if group == "" || m.refusedForName() {
		return m, nil
	}
	heading := HeadingItem{id: groupLine(group), hidden: hidden}
	hide := !m.seen().asSeen(heading).hidden
	m.highlight(heading.id)
	if hide == hidden {
		m.forgetPictures()
		return m, nil
	}
	cmd := m.hideGroup(group, hide)
	return m, cmd
}

// groupOf is the group item is of, empty for none, as of a session killed.
func groupOf(item any) string {
	switch item := item.(type) {
	case HeadingItem:
		return item.Group
	case SessionItem:
		if !item.Session.killed() {
			return item.Place.Group
		}
	}
	return ""
}

// noGroupsYet is whether the list goes by group with no group to go by. While finding
// it goes by none.
func (m Model) noGroupsYet() bool {
	return m.sessionListMode == prefs.ModeByGroup && !m.finding() && m.projectsLoaded && m.projectsErr == nil && !anyGroupsExist(m.catalog)
}

// anyGroupsExist is whether any project could be in a group, whatever sessions
// there are.
func anyGroupsExist(c project.Catalog) bool {
	return len(c.Groups) > 0 || slices.ContainsFunc(c.Projects, func(p project.Project) bool { return p.Group != "" })
}
