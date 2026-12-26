package tui

import (
	"maps"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// FoldPersister keeps what the sessions page has folded.
type FoldPersister interface {
	SaveFolds(prefs.Folds) error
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

// toggled is set with group in it where it wasn't, and out where it was. The
// one given stays as it is, since earlier models share it.
func toggled(set map[string]bool, group string) map[string]bool {
	key, next := foldKey(group), maps.Clone(set)
	if next == nil {
		next = map[string]bool{}
	}
	if next[key] {
		delete(next, key)
	} else {
		next[key] = true
	}
	return next
}

// among is f less whatever names no group of c, so a group made later under an
// old one's name opens as any new one does.
func (f folds) among(c project.Catalog) (kept folds, dropped bool) {
	known := map[string]bool{"": true}
	for _, g := range c.Groups {
		known[foldKey(g.Name)] = true
	}
	keep := func(set map[string]bool) map[string]bool {
		next := maps.Clone(set)
		maps.DeleteFunc(next, func(key string, _ bool) bool { return !known[key] })
		return next
	}
	kept = folds{folded: keep(f.folded), asleepOpen: keep(f.asleepOpen)}
	return kept, len(kept.folded) < len(f.folded) || len(kept.asleepOpen) < len(f.asleepOpen)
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
	m.folds.folded = toggled(m.folds.folded, group)
	m.refold()
}

func (m *Model) foldAsleep(group string) {
	m.folds.asleepOpen = toggled(m.folds.asleepOpen, group)
	m.refold()
}

func (m *Model) refold() {
	m.rebuildSessionList()
	m.saveFolds()
}

// saveFolds is best-effort, as keeping the order is.
func (m Model) saveFolds() {
	if m.foldPersister != nil {
		_ = m.foldPersister.SaveFolds(m.folds.saved())
	}
}

// forgetFoldsGone drops the folds of groups the projects no longer name.
func (m *Model) forgetFoldsGone() {
	kept, dropped := m.folds.among(m.catalog)
	m.folds = kept
	if dropped {
		m.saveFolds()
	}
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
	return m, m.changeGroups(func(h GroupHider) error { return h.HideGroup(group, true, "tui") })
}

const noGroupHidden = "No group is hidden"

// handleGroupsKey puts back every group hidden, until the groups have a card of
// their own to be shown from.
func (m Model) handleGroupsKey() (tea.Model, tea.Cmd) {
	switch {
	case m.groupHider == nil:
		return m, nil
	case len(m.hiddenGroups()) == 0:
		cmd := m.setDoneFlash(notice{text: noGroupHidden})
		return m, cmd
	}
	return m, m.changeGroups(func(h GroupHider) error { return h.ShowEveryGroup("tui") })
}

// changeGroups makes a change to the groups off the update loop, since it
// waits for the projects' lock, and reads them again.
func (m Model) changeGroups(change func(GroupHider) error) tea.Cmd {
	return func() tea.Msg { return m.readProjects(change(m.groupHider)) }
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
