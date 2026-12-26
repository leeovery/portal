package tui

import (
	"fmt"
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

// GroupHider takes a group's sessions off the list, and puts every hidden
// group's back.
type GroupHider interface {
	HideGroup(group string, hidden bool, via string) error
	ShowEveryGroup(via string) error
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

// WithGroupHider hides groups through h. Without it, none can be.
func WithGroupHider(h GroupHider) Option {
	return func(m *Model) { m.groupHider = h }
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

// changeFolds makes one change to the folds, here and as they are kept. Keeping
// it is best-effort, as keeping the order is.
func (m *Model) changeFolds(change func(folds) folds) {
	m.folds = change(m.folds)
	if m.foldPersister != nil {
		_ = m.foldPersister.ChangeFolds(func(kept prefs.Folds) prefs.Folds { return change(foldsFrom(kept)).saved() })
	}
}

// forgetFoldsGone drops the folds of groups the projects no longer name.
func (m *Model) forgetFoldsGone() {
	gone := m.folds.notIn(m.catalog)
	if len(gone) == 0 {
		return
	}
	m.changeFolds(func(f folds) folds {
		for _, group := range gone {
			f = f.withFolded(group, false).withAsleepOpen(group, false)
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
	if m.groupHider == nil || !m.sessionList.byGroup() || group == "" {
		return m, nil
	}
	hider := m.groupHider
	cmd := m.saveProjects(act{group, "hiding", "hidden"},
		func(c project.Catalog, _ func(string) string) project.Catalog { return c.GroupHidden(group, true) },
		func() error {
			if err := hider.HideGroup(group, true, "tui"); err != nil {
				return fmt.Errorf("couldn't hide %s: %w", group, err)
			}
			return nil
		})
	return m, cmd
}

const noGroupHidden = "No group is hidden"

// handleGroupsKey puts back every group hidden, until the groups have a card of
// their own to be shown from.
func (m Model) handleGroupsKey() (tea.Model, tea.Cmd) {
	switch {
	case m.groupHider == nil, m.sessionList.searching():
		return m, nil
	case len(m.hiddenGroups()) == 0:
		cmd := m.setDoneFlash(notice{text: noGroupHidden})
		return m, cmd
	}
	hider := m.groupHider
	cmd := m.saveProjects(act{"every group", "showing", "shown"},
		func(c project.Catalog, _ func(string) string) project.Catalog { return c.EveryGroupShown() },
		func() error {
			if err := hider.ShowEveryGroup("tui"); err != nil {
				return fmt.Errorf("couldn't show every group: %w", err)
			}
			return nil
		})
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
