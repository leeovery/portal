package tui

import (
	"slices"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// relist gives l its items again, any filter applied to them at once. hold
// keeps the cursor on the row it was on, wherever that now is, or, with that
// row gone, on the nearest after it still there, else the last. Without hold,
// or with the filter still being typed, no one has chosen a row, so the cursor
// goes to the first.
func relist(l *list.Model, items []list.Item, hold bool) {
	var held []list.Item
	if hold && !l.SettingFilter() {
		rows := l.VisibleItems()
		held = rows[min(l.Index(), len(rows)):]
	}
	setFiltered(l, items)
	focusUnmatchedFilter(l)
	l.Select(max(rowToHold(held, l.VisibleItems()), 0))
}

// updateList hands msg to l. Where that changes the filter's text, l's matches
// follow there and then, the cursor on the first; but an applied filter cleared
// leaves the cursor on the row it was on.
func updateList(l *list.Model, msg tea.Msg) tea.Cmd {
	query, typing, row := l.FilterValue(), l.SettingFilter(), l.GlobalIndex()
	updated, cmd := l.Update(msg)
	*l = updated
	if l.FilterValue() == query {
		syncPagination(l)
		return cmd
	}
	setFiltered(l, l.Items())
	if typing {
		row = 0
	}
	l.Select(row)
	return cmd
}

// setFiltered gives l items and runs its filter over them there and then.
// bubbles/list empties the matches as it takes items, and hands the pass that
// finds them back as a command: its message would reach whatever was then on
// screen, a modal, a preview or the other list, and until it reached l nothing
// would match.
func setFiltered(l *list.Model, items []list.Item) {
	if pass := l.SetItems(items); pass != nil {
		*l, _ = l.Update(pass())
	}
	syncPagination(l)
}

// focusUnmatchedFilter puts an applied filter matching nothing back in its
// input, so the keys type into it, as the no-match screen says they do.
func focusUnmatchedFilter(l *list.Model) {
	if l.FilterState() == list.FilterApplied && len(l.VisibleItems()) == 0 {
		l.SetFilterState(list.Filtering)
		syncPagination(l)
	}
}

// rowToHold is where the first of held still among rows is, else the last of
// rows; -1 with nothing held, or no rows.
func rowToHold(held, rows []list.Item) int {
	if len(held) == 0 {
		return -1
	}
	for _, row := range held {
		if i := rowOf(row, rows); i >= 0 {
			return i
		}
	}
	return len(rows) - 1
}

// rowOf is where row is among rows, -1 where it isn't. A session with several
// tags has a row under each, so its own row comes before its others.
func rowOf(row list.Item, rows []list.Item) int {
	id, ok := rowIDOf(row)
	if !ok {
		return -1
	}
	if i := slices.IndexFunc(rows, func(r list.Item) bool { rid, _ := rowIDOf(r); return rid == id }); i >= 0 {
		return i
	}
	return slices.IndexFunc(rows, func(r list.Item) bool { rid, _ := rowIDOf(r); return rid.subject == id.subject })
}

// rowID is what a row stands for across re-lists: a session, by name, under
// its group, or a project, by path.
type rowID struct{ subject, group string }

// rowIDOf reports false for a group's heading, which the cursor never rests on.
func rowIDOf(row list.Item) (rowID, bool) {
	switch row := row.(type) {
	case SessionItem:
		return rowID{subject: row.Session.Name, group: row.GroupKey}, true
	case ProjectItem:
		return rowID{subject: row.Project.Path}, true
	}
	return rowID{}, false
}

// cursorHeld reports whether a re-list keeps the sessions' cursor on its
// session. Until the picker has settled on its opening page, a cursor was put on
// the first row by no one, so it stays there whatever that comes to show, unless
// the user has begun or a prompt has opened on its session.
func (m Model) cursorHeld() bool {
	return m.defaultPageEvaluated || m.begun || m.modal != modalNone
}

// moveSessionCursor puts the cursor on the session name, leaving it where it is
// when it is there already, on whichever of its rows, or no row shows it.
func (m *Model) moveSessionCursor(name string) {
	if si, ok := m.selectedSessionItem(); ok && si.Session.Name == name {
		return
	}
	if i := rowOf(SessionItem{Session: Session{Name: name}}, m.sessionList.VisibleItems()); i >= 0 {
		m.sessionList.Select(i)
	}
}

// sizeList sizes l so its page count, and with it whether the pagination row
// shows, follows from its items and size alone, as a fresh draw's does.
// bubbles/list budgets that row by the page count it had before the size: one
// page budgets none, so a resize into paging would keep a row too many and
// push whatever is under the list off the foot. Sized as one page, then again
// by the page count that gives, the budget holds the row exactly when it shows.
func sizeList(l *list.Model, width, height int) {
	l.Paginator.TotalPages = 1
	l.SetSize(width, height)
	l.SetSize(width, height)
}

// syncPagination re-runs l's pagination at the size it has, so it follows
// the items l now shows, as a fresh sizeList's would. bubbles/list counts a
// change of items against the page count it had before, and takes a
// filter's matches without counting them at all.
func syncPagination(l *list.Model) {
	sizeList(l, l.Width(), l.Height())
}

// filterList filters l to text in the state given, its pagination following
// the matches.
func filterList(l *list.Model, text string, state list.FilterState) {
	l.SetFilterText(text)
	l.SetFilterState(state)
	syncPagination(l)
}
