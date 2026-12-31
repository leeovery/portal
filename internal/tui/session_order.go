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
	// through: those folded away and those of hidden groups among them, but none killed.
	all []SessionItem
	// killed is every one that is, the last first.
	killed []SessionItem
	// hidden are the groups left off the list but where it goes by group, by name, and
	// alone the one it shows in place of all of them.
	hidden []string
	alone  groupAlone
}

// arrange puts rows in the order given, folded as folds has it, less the groups hidden
// but where it goes by group, or those of the group alone where there is one. Those killed
// stand under a heading of their own after them all, whatever group they are of, but for
// that one alone.
func arrange(rows []SessionItem, order prefs.SessionListMode, folds folds, hidden []string, alone groupAlone) arrangement {
	a := arrangement{order: order, into: map[lineID]lineID{}, hidden: hidden, alone: alone}
	off := func(row SessionItem) bool {
		if alone.on {
			return !alone.is(row.Place.Group)
		}
		return order != prefs.ModeByGroup && a.hides(row)
	}
	killed := func(row SessionItem) bool { return row.Session.killed() }
	a.all = slices.DeleteFunc(slices.SortedFunc(slices.Values(rows), comparing(order)), killed)
	shown := slices.DeleteFunc(slices.Clone(a.all), off)
	switch order {
	case prefs.ModeByGroup:
		a.putUnderHeadings(shown, a.groupHeading, folds)
	case prefs.ModeByState:
		a.putUnderHeadings(shown, stateHeading, folds)
	default:
		a.items = sessionItems(shown)
	}
	if !alone.on {
		a.killed = slices.SortedFunc(slices.Values(rows), byKilled)
		a.killed = slices.DeleteFunc(a.killed, func(row SessionItem) bool { return !killed(row) })
		a.putUnderHeadings(a.killed, killedHeading, folds)
	}
	return a
}

// empty is whether there is no session in it at all, whether or not the list shows it.
func (a arrangement) empty() bool { return len(a.all) == 0 && len(a.killed) == 0 }

// comparing is how two sessions stand in order. Under a heading they stand by name, as
// with none, so one is where somebody looks for it whatever becomes of its state.
func comparing(order prefs.SessionListMode) func(a, b SessionItem) int {
	switch order {
	case prefs.ModeByGroup:
		return func(a, b SessionItem) int {
			return cmp.Or(noGroupLast(foldKey(a.Place.Group), foldKey(b.Place.Group)), byName(a, b))
		}
	case prefs.ModeByState:
		return func(a, b SessionItem) int {
			return cmp.Or(cmp.Compare(a.Session.state(), b.Session.state()), byName(a, b))
		}
	case prefs.ModeMostRecent:
		return byRecency
	}
	return byName
}

func byName(a, b SessionItem) int { return compareShown(a.Session, b.Session) }

// hides reports whether row is of a hidden group.
func (a arrangement) hides(row SessionItem) bool {
	return row.Place.Group != "" && slices.Contains(a.hidden, row.Place.Group)
}

func (a arrangement) groupHeading(row SessionItem) HeadingItem {
	return HeadingItem{id: groupLine(row.Place.Group), Group: row.Place.Group, hidden: a.hides(row)}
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

func byRecency(a, b SessionItem) int { return CompareRecent(a.Session, b.Session) }

// CompareRecent puts the session whose state changed last first, and one that
// can't be told after them all.
func CompareRecent(a, b Session) int {
	return cmp.Or(b.since().Compare(a.since()), compareShown(a, b))
}

func sessionItems(rows []SessionItem) []list.Item {
	items := make([]list.Item, len(rows))
	for i, row := range rows {
		items[i] = row
	}
	return items
}

// noGroupLast puts groups by name, and then none.
func noGroupLast(a, b string) int {
	if (a == "") != (b == "") {
		return cmp.Compare(len(b), len(a))
	}
	return cmp.Compare(a, b)
}
