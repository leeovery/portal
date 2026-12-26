package tui

import (
	"cmp"
	"maps"
	"slices"

	"charm.land/bubbles/v2/list"
	"github.com/leeovery/portal/internal/prefs"
)

// arrangement is the sessions as the list shows them: the items its cursor can
// rest on, in one of the three orders.
type arrangement struct {
	order prefs.SessionListMode
	items []list.Item
	// all is every session, one flat list in state order, which a filter looks
	// through: those folded away and those of hidden groups among them.
	all []SessionItem
	// hidden are the groups left off the list, by name, and alone the one it shows
	// in place of all of them.
	hidden []string
	alone  groupAlone
	// sinceStop is whether any session listed ran until the sessions' last stop
	// and has slept since.
	sinceStop bool
}

// arrange puts rows in the order given, folded as folds has it, less the groups
// hidden, or those of the group alone where there is one.
func arrange(rows []SessionItem, order prefs.SessionListMode, folds folds, hidden []string, alone groupAlone) arrangement {
	a := arrangement{order: order, all: slices.SortedFunc(slices.Values(rows), byState), hidden: hidden, alone: alone}
	shown := slices.DeleteFunc(slices.Clone(a.all), func(row SessionItem) bool {
		if alone.on {
			return !alone.is(row.Place.Group)
		}
		return row.Place.Group != "" && slices.Contains(hidden, row.Place.Group)
	})
	switch order {
	case prefs.ModeByGroup:
		a.items = groupItems(shown, folds)
	case prefs.ModeMostRecent:
		slices.SortStableFunc(shown, byRecency)
		a.items = sessionItems(shown)
	default:
		if a.sinceStop = anyStopped(shown); a.sinceStop {
			slices.SortStableFunc(shown, bySection)
		}
		a.items = sessionItems(shown)
	}
	return a
}

// byState puts the state that most wants the user first and, in one state, the
// session that came to it last.
func byState(a, b SessionItem) int {
	return cmp.Or(cmp.Compare(a.Session.state(), b.Session.state()), byRecency(a, b))
}

// byRecency puts the session whose state changed last first, and one that can't
// be told after them all.
func byRecency(a, b SessionItem) int {
	return cmp.Or(b.Session.since().Compare(a.Session.since()), compareShown(a.Session, b.Session))
}

func sessionItems(rows []SessionItem) []list.Item {
	items := make([]list.Item, len(rows))
	for i, row := range rows {
		items[i] = row
	}
	return items
}

// groupItems puts rows, in state order already, under their groups' headings:
// the groups by name, then the sessions in none.
func groupItems(rows []SessionItem, folds folds) []list.Item {
	byGroup := map[string][]SessionItem{}
	for _, row := range rows {
		key := foldKey(row.Place.Group)
		byGroup[key] = append(byGroup[key], row)
	}
	var items []list.Item
	for _, key := range slices.SortedFunc(maps.Keys(byGroup), noGroupLast) {
		items = append(items, oneGroupsItems(byGroup[key], folds)...)
	}
	return items
}

func noGroupLast(a, b string) int {
	if (a == "") != (b == "") {
		return cmp.Compare(len(b), len(a))
	}
	return cmp.Compare(a, b)
}

func oneGroupsItems(rows []SessionItem, folds folds) []list.Item {
	group := rows[0].Place.Group
	heading := GroupItem{Group: group, Folded: folds.folded[foldKey(group)]}
	var asleep []SessionItem
	var items []list.Item
	for _, row := range rows {
		heading.Counts[row.Session.state()]++
		if row.Session.state() == stateAsleep {
			asleep = append(asleep, row)
			continue
		}
		items = append(items, row)
	}
	items = append([]list.Item{heading}, items...)
	if heading.Folded {
		return items[:1]
	}
	if len(asleep) == 0 {
		return items
	}
	line := AsleepItem{Group: group, Count: len(asleep), Open: folds.asleepOpen[foldKey(group)]}
	items = append(items, line)
	if line.Open {
		items = append(items, sessionItems(asleep)...)
	}
	return items
}
