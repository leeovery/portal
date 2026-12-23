package tui

import (
	"charm.land/bubbles/v2/list"
)

// relist gives l its items again, any filter applied to them at once, and
// keeps the cursor on the row held picks out, wherever it now is. With no such
// row the cursor keeps its place, or takes the last row where there are fewer.
func relist(l *list.Model, items []list.Item, held func(list.Item) bool) {
	was := l.Index()
	setFiltered(l, items)
	focusUnmatchedFilter(l)
	if row := rowToHold(l.VisibleItems(), was, held); row >= 0 {
		l.Select(row)
	}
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

// rowToHold is the row held picks out nearest the row was, since a session with
// several tags has a row under each; with none, was itself or the last row; -1
// where there are no rows.
func rowToHold(rows []list.Item, was int, held func(list.Item) bool) int {
	nearest := -1
	for i, row := range rows {
		if held(row) && (nearest < 0 || distance(i, was) < distance(nearest, was)) {
			nearest = i
		}
	}
	if nearest >= 0 {
		return nearest
	}
	return min(was, len(rows)-1)
}

func distance(a, b int) int {
	return max(a-b, b-a)
}

func isSessionRow(name string) func(list.Item) bool {
	return func(row list.Item) bool {
		si, ok := row.(SessionItem)
		return ok && si.Session.Name == name
	}
}

func isProjectRow(path string) func(list.Item) bool {
	return func(row list.Item) bool {
		pi, ok := row.(ProjectItem)
		return ok && pi.Project.Path == path
	}
}

// heldSession is the session a re-list keeps the cursor on, "" for none. Until
// the picker has settled on its opening page, a cursor on the first row was put
// there by no one, so it stays on the first row whatever that comes to show,
// unless a prompt opened on its session.
func (m Model) heldSession() string {
	si, ok := m.selectedSessionItem()
	if !ok {
		return ""
	}
	if !m.defaultPageEvaluated && m.modal == modalNone && m.cursorOnFirstSession() {
		return ""
	}
	return si.Session.Name
}

func (m Model) cursorOnFirstSession() bool {
	for _, row := range m.sessionList.VisibleItems()[:m.sessionList.Index()] {
		if _, ok := row.(SessionItem); ok {
			return false
		}
	}
	return true
}

func (m Model) heldProject() string {
	pi, _ := m.selectedProjectItem()
	return pi.Project.Path
}

// moveSessionCursor puts the cursor on the session name, leaving it where it is
// when no row shows it.
func (m *Model) moveSessionCursor(name string) {
	rows := m.sessionList.VisibleItems()
	if i := rowToHold(rows, m.sessionList.Index(), isSessionRow(name)); i >= 0 {
		m.sessionList.Select(i)
	}
}
