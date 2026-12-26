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

// folds is what the list has folded, each group by its foldKey, so it follows
// a group wherever that comes to stand.
type folds struct {
	folded, asleepOpen map[string]bool
}

func foldsFrom(p prefs.Folds) folds {
	return folds{folded: foldSet(p.Folded), asleepOpen: foldSet(p.AsleepOpen)}
}

func foldSet(groups []string) map[string]bool {
	set := make(map[string]bool, len(groups))
	for _, g := range groups {
		set[foldKey(g)] = true
	}
	return set
}

func (f folds) saved() prefs.Folds {
	return prefs.Folds{Folded: slices.Sorted(maps.Keys(f.folded)), AsleepOpen: slices.Sorted(maps.Keys(f.asleepOpen))}
}

// with is set with group in it, or out of it. The one given stays as it is,
// since earlier models share it.
func with(set map[string]bool, group string, in bool) map[string]bool {
	next := maps.Clone(set)
	if next == nil {
		next = map[string]bool{}
	}
	if in {
		next[foldKey(group)] = true
	} else {
		delete(next, foldKey(group))
	}
	return next
}

// withFolded is f with group folded, or open.
func (f folds) withFolded(group string, folded bool) folds {
	f.folded = with(f.folded, group, folded)
	return f
}

// withAsleepOpen is f with group's asleep sessions listed, or in their line.
func (f folds) withAsleepOpen(group string, open bool) folds {
	f.asleepOpen = with(f.asleepOpen, group, open)
	return f
}

// without is f with nothing of group.
func (f folds) without(group string) folds {
	return f.withFolded(group, false).withAsleepOpen(group, false)
}

// renamed is f with what it has of the group n names under its new name. One made
// has nothing of an old one's of the name.
func (f folds) renamed(n naming) folds {
	if n.was == "" {
		return f.without(n.now)
	}
	folded, open := f.folded[foldKey(n.was)], f.asleepOpen[foldKey(n.was)]
	return f.without(n.was).withFolded(n.now, folded).withAsleepOpen(n.now, open)
}

// notIn is what f remembers of that names no group of c, so a group made later
// under an old one's name opens as any new one does.
func (f folds) notIn(c project.Catalog) []string {
	known := map[string]bool{"": true}
	for _, g := range c.Groups {
		known[foldKey(g.Name)] = true
	}
	var gone []string
	for _, set := range []map[string]bool{f.folded, f.asleepOpen} {
		for group := range set {
			if !known[group] {
				gone = append(gone, group)
			}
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

// fold is one fold made, or one opened: a group's, or its asleep sessions'.
type fold struct {
	group         string
	asleep, opens bool
}

// foldOf is what the fold key does on item: to the group's asleep sessions, on their
// line or under it, and to the group anywhere else. It does nothing on no item, nor in
// a list that doesn't go by group.
func (m Model) foldOf(item list.Item) (f fold, ok bool) {
	switch item := item.(type) {
	case GroupItem:
		f.group = item.Group
	case AsleepItem:
		f.group, f.asleep = item.Group, true
	case SessionItem:
		f.group, f.asleep = item.Place.Group, item.Session.state() == stateAsleep
	default:
		return fold{}, false
	}
	f.opens = m.folds.folded[foldKey(f.group)]
	if f.asleep {
		f.opens = !m.folds.asleepOpen[foldKey(f.group)]
	}
	return f, m.sessionList.byGroup()
}

// word is what the footer calls making f.
func (f fold) word() string {
	switch {
	case f.asleep && f.opens:
		return "open asleep"
	case f.asleep:
		return "fold asleep"
	case f.opens:
		return "open group"
	}
	return "fold"
}

// handleFoldKey folds or opens what the cursor is on, or in. The cursor goes to the
// line that folded.
func (m Model) handleFoldKey() (tea.Model, tea.Cmd) {
	f, ok := m.foldOf(m.chosenItem())
	if !ok {
		return m, nil
	}
	m.makeFold(f)
	return m, nil
}

func (m *Model) makeFold(f fold) {
	m.changeFolds(func(all folds) folds {
		if f.asleep {
			return all.withAsleepOpen(f.group, f.opens)
		}
		return all.withFolded(f.group, !f.opens)
	})
	m.rebuildSessionList()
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
			f = f.without(group)
		}
		return f
	})
}

// hiddenGroups are the names of the groups left off the list.
func (m Model) hiddenGroups() []string {
	var hidden []string
	for _, g := range m.catalog.Groups {
		if g.Hidden {
			hidden = append(hidden, g.Name)
		}
	}
	return hidden
}

// hides is the group the hide key hides on item, empty for none. The sessions in none
// are no group, so there is nothing to hide.
func (m Model) hides(item list.Item) string {
	if m.groupEditor == nil || !m.sessionList.byGroup() {
		return ""
	}
	return groupOf(item)
}

func (m Model) handleHideKey() (tea.Model, tea.Cmd) {
	group := m.hides(m.chosenItem())
	if group == "" {
		return m, nil
	}
	cmd := m.hideGroup(group, true)
	return m, cmd
}

// groupOf is the group item is of, empty for none.
func groupOf(item any) string {
	switch item := item.(type) {
	case GroupItem:
		return item.Group
	case AsleepItem:
		return item.Group
	case SessionItem:
		return item.Place.Group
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
