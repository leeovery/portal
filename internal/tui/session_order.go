package tui

import (
	"cmp"
	"slices"

	"charm.land/bubbles/v2/list"
	"github.com/leeovery/portal/internal/prefs"
)

// arrangement is the sessions as the list shows them: the items its cursor can
// rest on, in one of the orders.
type arrangement struct {
	order prefs.SessionListMode
	items []list.Item
	// into is the heading each session folded away is under, by the session's own line.
	into map[lineID]lineID
	// all is every session in the order given, with no headings, which a filter looks
	// through: those folded away and those of hidden groups among them.
	all []SessionItem
	// hidden are the groups left off the list, by name, and alone the one it shows
	// in place of all of them.
	hidden []string
	alone  groupAlone
}

// arrange puts rows in the order given, folded as folds has it, less the groups
// hidden, or those of the group alone where there is one.
func arrange(rows []SessionItem, order prefs.SessionListMode, folds folds, hidden []string, alone groupAlone) arrangement {
	a := arrangement{order: order, into: map[lineID]lineID{}, hidden: hidden, alone: alone}
	off := func(row SessionItem) bool {
		if alone.on {
			return !alone.is(row.Place.Group)
		}
		return a.hides(row)
	}
	since := anyStopped(slices.DeleteFunc(slices.Clone(rows), off))
	a.all = slices.SortedFunc(slices.Values(rows), comparing(order, since))
	shown := slices.DeleteFunc(slices.Clone(a.all), off)
	switch order {
	case prefs.ModeByGroup:
		a.putUnderHeadings(shown, groupHeading, folds)
	case prefs.ModeByState:
		a.putUnderHeadings(shown, func(row SessionItem) HeadingItem { return sectionHeading(sectionOf(row.Session, since)) }, folds)
	default:
		a.items = sessionItems(shown)
	}
	return a
}

// comparing is how two sessions stand in order. since is whether any listed was ended by
// a stop and sleeps still.
func comparing(order prefs.SessionListMode, since bool) func(a, b SessionItem) int {
	switch {
	case order == prefs.ModeByGroup:
		return inGroups
	case order == prefs.ModeByState && since:
		return bySection
	case order == prefs.ModeByState:
		return byState
	case order == prefs.ModeMostRecent:
		return byRecency
	}
	return func(a, b SessionItem) int { return compareShown(a.Session, b.Session) }
}

// hides reports whether row is of a group left off the list.
func (a arrangement) hides(row SessionItem) bool {
	return row.Place.Group != "" && slices.Contains(a.hidden, row.Place.Group)
}

// putUnderHeadings has the items be rows, those of one heading together already, under
// their headings, those a heading has folded away left out.
func (a *arrangement) putUnderHeadings(rows []SessionItem, headingOf func(SessionItem) HeadingItem, folds folds) {
	at, over := -1, HeadingItem{}
	for _, row := range rows {
		if heading := headingOf(row); at < 0 || heading.id != over.id {
			at, over = len(a.items), heading
			over.folded = folds[over.id]
			a.items = append(a.items, over)
		}
		over = over.holding(row.Session)
		a.items[at] = over
		if over.folded {
			a.into[row.lineID()] = over.id
			continue
		}
		a.items = append(a.items, row)
	}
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

// inGroups puts the sessions of a group together, the groups by name and then those in
// none, and the asleep ones of each after its others.
func inGroups(a, b SessionItem) int {
	return cmp.Or(noGroupLast(foldKey(a.Place.Group), foldKey(b.Place.Group)), awakeFirst(a.Session, b.Session), byState(a, b))
}

func noGroupLast(a, b string) int {
	if (a == "") != (b == "") {
		return cmp.Compare(len(b), len(a))
	}
	return cmp.Compare(a, b)
}

func awakeFirst(a, b Session) int {
	switch asleep := a.state() == stateAsleep; {
	case asleep == (b.state() == stateAsleep):
		return 0
	case asleep:
		return 1
	}
	return -1
}
