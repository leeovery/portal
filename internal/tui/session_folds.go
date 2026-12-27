package tui

import (
	"maps"
	"slices"
	"strings"
	"time"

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
		f[lineID{lineSection, state}] = true
	}
	return f
}

func (f folds) saved() prefs.Folds {
	return prefs.Folds{Folded: f.keys(lineGroup), States: f.keys(lineSection)}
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

// at is f as it is after stop: what ran until then folded only if it was since, and those
// asleep before as any asleep are.
func (f folds) at(stop Stop) folds {
	now := f.forgetStops(section{state: stateAsleep, slept: SleptAtStop}.line())
	for _, slept := range []Slept{SleptAtStop, SleptBefore} {
		line := section{state: stateAsleep, slept: slept}.line()
		now = now.with(line, f[stop.foldLine(line)])
	}
	return now
}

// foldLine is what the fold of heading is kept by. What a stop ended is that stop's, so
// the next opens it, and what was asleep already is asleep still.
func (s Stop) foldLine(heading lineID) lineID {
	switch heading {
	case section{state: stateAsleep, slept: SleptAtStop}.line():
		if !s.At.IsZero() {
			heading.key += " " + s.At.UTC().Format(time.RFC3339)
		}
	case section{state: stateAsleep, slept: SleptBefore}.line():
		return section{state: stateAsleep}.line()
	}
	return heading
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

// forgetStops is f without the folds of what any stop ended, where line is of one: only
// the last has a heading.
func (f folds) forgetStops(line lineID) folds {
	stopped := section{state: stateAsleep, slept: SleptAtStop}.line()
	ofStop := func(id lineID) bool { return id.kind == stopped.kind && strings.HasPrefix(id.key, stopped.key) }
	if !ofStop(line) {
		return f
	}
	kept := folds{}
	maps.Copy(kept, f)
	maps.DeleteFunc(kept, func(id lineID, _ bool) bool { return ofStop(id) })
	return kept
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

// foldHeading folds away what is under h, or opens it, the highlight on it.
func (m Model) foldHeading(h HeadingItem) Model {
	m.highlight(h.id)
	m.setFolded(h.id, !h.folded)
	return m
}

func (m *Model) setFolded(heading lineID, folded bool) {
	line := m.stop.foldLine(heading)
	m.changeFolds(func(all folds) folds { return all.forgetStops(line).with(line, folded) })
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
			f = f.with(group, false)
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
	case HeadingItem:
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
