package tui

import (
	"maps"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// FoldPersister keeps what the sessions page has folded, changing it as it is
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

// handleFoldKey folds or opens what the cursor is on, or in: the group's asleep
// sessions, on their line or under it, and the group anywhere else. The cursor
// goes to the line that folded.
func (m Model) handleFoldKey() (tea.Model, tea.Cmd) {
	if !m.sessionList.byGroup() {
		return m, nil
	}
	switch item := m.chosenItem().(type) {
	case GroupItem:
		m.foldGroup(item.Group)
	case AsleepItem:
		m.foldAsleep(item.Group)
	case SessionItem:
		if item.Session.state() == stateAsleep {
			m.foldAsleep(item.Place.Group)
		} else {
			m.foldGroup(item.Place.Group)
		}
	}
	return m, nil
}

func (m *Model) foldGroup(group string) {
	folded := !m.folds.folded[foldKey(group)]
	m.changeFolds(func(f folds) folds { return f.withFolded(group, folded) })
	m.rebuildSessionList()
}

func (m *Model) foldAsleep(group string) {
	open := !m.folds.asleepOpen[foldKey(group)]
	m.changeFolds(func(f folds) folds { return f.withAsleepOpen(group, open) })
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

// handleHideKey hides the group the cursor is in. The sessions in none are no
// group, so there is nothing to hide.
func (m Model) handleHideKey() (tea.Model, tea.Cmd) {
	group := groupOf(m.chosenItem())
	if m.groupEditor == nil || !m.sessionList.byGroup() || group == "" {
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

// noGroupsYet is whether the list goes by group with no group to go by.
func (m Model) noGroupsYet() bool {
	return m.sessionListMode == prefs.ModeByGroup && m.projectsLoaded && m.projectsErr == nil && !anyGroupsExist(m.catalog)
}

// anyGroupsExist is whether any project could be in a group, whatever sessions
// there are.
func anyGroupsExist(c project.Catalog) bool {
	return len(c.Groups) > 0 || slices.ContainsFunc(c.Projects, func(p project.Project) bool { return p.Group != "" })
}
