package tui

import (
	"slices"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/resolver"
)

// sessionList is the sessions page's list: the sessions as arranged, a cursor
// on one of them or on a line that folds, and the lines in view (session_list_view.go).
// It scrolls by lines and has no pages. Every change to what it holds keeps the
// cursor on its session, wherever that comes to stand.
type sessionList struct {
	arrangement
	// matches is what a filter found, in place of the items while it has text.
	matches []list.Item
	filter  sessionFilter
	input   textinput.Model
	state   list.FilterState
	// resting is what the cursor was on as the filter's box opened, which it
	// goes back to if nothing comes of it.
	resting lineID
	cursor  int
	// away is the session the cursor is on the line of only because it is folded
	// into it, which it goes back to once that is in view, until the user moves.
	away lineID
	// offset is the first line in view.
	offset        int
	width, height int
	keys          list.KeyMap
}

// sessionFilter is those of rows that query finds, in the order they are in.
type sessionFilter func(query string, rows []SessionItem) []SessionItem

func newSessionList(items []list.Item) sessionList {
	l := sessionList{filter: fuzzyFilter, input: stillInput(), keys: list.DefaultKeyMap()}
	pinArrowOnlyNav(&l.keys)
	for _, item := range items {
		if row, ok := item.(SessionItem); ok {
			l.all = append(l.all, row)
		}
	}
	l.items = items
	return l
}

// stillInput is a text box whose cursor doesn't blink, so one left open costs
// nothing.
func stillInput() textinput.Model {
	input := textinput.New()
	styles := input.Styles()
	styles.Cursor.Blink = false
	input.SetStyles(styles)
	return input
}

func fuzzyFilter(query string, rows []SessionItem) []SessionItem {
	targets := make([]string, len(rows))
	for i, row := range rows {
		targets[i] = row.FilterValue()
	}
	var found []SessionItem
	for _, rank := range list.UnsortedFilter(query, targets) {
		found = append(found, rows[rank.Index])
	}
	return found
}

// containing finds the sessions whose label, name or recorded directory holds
// term, for as long as the query is still term. Any other is fuzzyFilter's.
func containing(term string) sessionFilter {
	return func(query string, rows []SessionItem) []SessionItem {
		if query != term {
			return fuzzyFilter(query, rows)
		}
		var found []SessionItem
		for _, row := range rows {
			if resolver.MatchesSearchTerm(row.Home, term, row.Session.SearchSubject()) {
				found = append(found, row)
			}
		}
		return found
	}
}

// lineID is what a line of the list stands for however the list moves: a
// session, by name, or the line that folds a group or its asleep sessions.
type lineID struct {
	kind lineKind
	key  string
}

type lineIDer interface{ lineID() lineID }

// lineID is a project by its path, on the projects' own list.
func (i ProjectItem) lineID() lineID { return lineID{lineProject, i.Project.Path} }

func (i SessionItem) lineID() lineID { return lineID{lineSession, i.Session.Name} }
func (i GroupItem) lineID() lineID   { return lineID{lineGroup, foldKey(i.Group)} }
func (i AsleepItem) lineID() lineID  { return lineID{lineAsleep, foldKey(i.Group)} }

func idOf(item list.Item) lineID {
	if item, ok := item.(lineIDer); ok {
		return item.lineID()
	}
	return lineID{}
}

// indexOf is where what id stands for is among items, -1 where it isn't.
func indexOf(id lineID, items []list.Item) int {
	return slices.IndexFunc(items, func(item list.Item) bool { return idOf(item) == id })
}

func (l sessionList) Items() []list.Item { return l.items }

// VisibleItems is what the cursor moves over: the items, or what a filter
// found.
func (l sessionList) VisibleItems() []list.Item {
	if l.searching() {
		return l.matches
	}
	return l.items
}

// searching is whether the filter has text, so its matches show in place of
// the list.
func (l sessionList) searching() bool { return l.state != list.Unfiltered && l.input.Value() != "" }

func (l sessionList) byGroup() bool { return l.order == prefs.ModeByGroup && !l.searching() }

func (l sessionList) Index() int                    { return l.cursor }
func (l sessionList) Width() int                    { return l.width }
func (l sessionList) Height() int                   { return l.height }
func (l sessionList) FilterState() list.FilterState { return l.state }
func (l sessionList) FilterValue() string           { return l.input.Value() }
func (l sessionList) SettingFilter() bool           { return l.state == list.Filtering }

func (l sessionList) SelectedItem() list.Item {
	items := l.VisibleItems()
	if l.cursor < 0 || l.cursor >= len(items) {
		return nil
	}
	return items[l.cursor]
}

// held is what the cursor stays with as the list moves.
func (l sessionList) held() lineID {
	if l.away != (lineID{}) {
		return l.away
	}
	return idOf(l.SelectedItem())
}

// Select puts the cursor on the item at i, in view.
func (l *sessionList) Select(i int) {
	l.away = lineID{}
	l.cursor = max(min(i, len(l.VisibleItems())-1), 0)
	l.scrollToCursor()
}

// selectFirst puts the cursor on the first session, the list at its top.
func (l *sessionList) selectFirst() {
	l.offset = 0
	l.Select(max(slices.IndexFunc(l.VisibleItems(), isSessionItem), 0))
}

func isSessionItem(item list.Item) bool {
	_, ok := item.(SessionItem)
	return ok
}

func (l *sessionList) setSize(width, height int) {
	l.width, l.height = width, height
	l.scrollToCursor()
}

// moveTo puts the cursor on what id stands for, or, with that folded away, on
// the line it folded into. It reports whether either is there.
func (l *sessionList) moveTo(id lineID) bool {
	i := l.find(id)
	if i < 0 {
		return false
	}
	l.Select(i)
	if idOf(l.SelectedItem()) != id {
		l.away = id
	}
	return true
}

// standing is what id stands for, in view or not, nil when it has gone.
func (l sessionList) standing(id lineID) list.Item {
	for _, row := range l.all {
		if row.lineID() == id {
			return row
		}
	}
	if i := indexOf(id, l.VisibleItems()); i >= 0 {
		return l.VisibleItems()[i]
	}
	return nil
}

func (l sessionList) find(id lineID) int {
	items := l.VisibleItems()
	if i := indexOf(id, items); i >= 0 || !l.byGroup() {
		return i
	}
	row := slices.IndexFunc(l.all, func(row SessionItem) bool { return row.lineID() == id })
	if row < 0 {
		return -1
	}
	group := foldKey(l.all[row].Place.Group)
	if i := indexOf(lineID{lineAsleep, group}, items); i >= 0 && l.all[row].Session.state() == stateAsleep {
		return i
	}
	return indexOf(lineID{lineGroup, group}, items)
}

// relist gives the list its sessions arranged again. Rows that were in view stay
// where they were on screen, as far as they can, and hold keeps the cursor on
// what it was on, or, once that has gone, on the nearest after it still there,
// else the last. Without hold, from an empty list, or with a filter still being
// typed, no one has chosen a row, so the cursor goes to the first.
func (l *sessionList) relist(next arrangement, hold bool) {
	was, held := l.lines(), l.fromCursor()
	reordered := next.order != l.order
	l.arrangement = next
	l.runFilter()
	l.focusUnmatched()
	if !hold || len(held) == 0 || l.SettingFilter() && l.searching() {
		l.selectFirst()
		return
	}
	if reordered {
		l.offset = 0
	} else {
		l.offset += l.drift(was)
	}
	if !slices.ContainsFunc(held, l.moveTo) {
		l.Select(len(l.VisibleItems()) - 1)
	}
}

// fromCursor is what the cursor stays with and what comes after it.
func (l sessionList) fromCursor() []lineID {
	items := l.VisibleItems()
	ids := make([]lineID, 0, len(items)+1)
	if l.away != (lineID{}) {
		ids = append(ids, l.away)
	}
	for _, item := range items[min(l.cursor, len(items)):] {
		ids = append(ids, idOf(item))
	}
	return ids
}

func (l *sessionList) runFilter() {
	l.matches = nil
	if l.searching() {
		l.matches = sessionItems(l.filter(l.input.Value(), l.all))
	}
}

// focusUnmatched puts an applied filter matching nothing back in its box, so
// the keys type into it, as the no-match screen says they do.
func (l *sessionList) focusUnmatched() {
	if l.state == list.FilterApplied && len(l.matches) == 0 {
		l.focusFilter()
	}
}

func (l *sessionList) focusFilter() {
	l.state = list.Filtering
	l.input.CursorEnd()
	l.input.Focus()
}

// filterTo filters the list to text, in the state given.
func (l *sessionList) filterTo(text string, state list.FilterState) {
	l.resting = l.held()
	l.input.SetValue(text)
	if state == list.Filtering {
		l.focusFilter()
	} else {
		l.applyFilter()
	}
	l.runFilter()
	l.selectFirst()
}

// applyFilter hands the keys back to the list, filtered to the box's text; to
// no text, it is not filtered at all.
func (l *sessionList) applyFilter() {
	l.input.Blur()
	l.state = list.FilterApplied
	if l.input.Value() == "" {
		l.state = list.Unfiltered
	}
}

// ResetFilter shows the whole list again, the cursor on the match it was on, or
// where it was before the box opened when none had been chosen.
func (l *sessionList) ResetFilter() {
	back := l.resting
	if l.state == list.FilterApplied {
		back = idOf(l.SelectedItem())
	}
	l.input.Reset()
	l.input.Blur()
	l.state, l.matches, l.resting = list.Unfiltered, nil, lineID{}
	l.offset = 0
	if !l.moveTo(back) {
		l.selectFirst()
	}
}

// Update takes a key the page has no meaning of its own for: one that moves the
// cursor, or types in the filter's box.
func (l sessionList) Update(msg tea.Msg) (sessionList, tea.Cmd) {
	if l.SettingFilter() {
		return l.updateFilter(msg)
	}
	pressed, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return l, nil
	}
	switch {
	case key.Matches(pressed, l.keys.ClearFilter):
		if l.state == list.FilterApplied {
			l.ResetFilter()
		}
	case key.Matches(pressed, l.keys.CursorUp):
		l.step(-1)
	case key.Matches(pressed, l.keys.CursorDown):
		l.step(+1)
	case key.Matches(pressed, l.keys.PrevPage):
		l.page(-1)
	case key.Matches(pressed, l.keys.NextPage):
		l.page(+1)
	case key.Matches(pressed, l.keys.Filter):
		l.resting = l.held()
		l.focusFilter()
	}
	return l, nil
}

func (l sessionList) updateFilter(msg tea.Msg) (sessionList, tea.Cmd) {
	if pressed, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case key.Matches(pressed, l.keys.CancelWhileFiltering):
			l.ResetFilter()
			return l, nil
		case key.Matches(pressed, l.keys.AcceptWhileFiltering) && l.input.Value() != "":
			if len(l.matches) == 0 {
				l.ResetFilter()
			} else {
				l.applyFilter()
			}
			return l, nil
		}
	}
	was := l.input.Value()
	var cmd tea.Cmd
	l.input, cmd = l.input.Update(msg)
	if l.input.Value() == was {
		return l, cmd
	}
	l.runFilter()
	if l.searching() {
		l.selectFirst()
	} else if !l.moveTo(l.resting) {
		l.selectFirst()
	}
	return l, cmd
}

// selectPast moves the cursor to the next session below; with none below, it
// stays.
func (l *sessionList) selectPast() {
	rows := l.VisibleItems()
	below := min(l.cursor+1, len(rows))
	if i := slices.IndexFunc(rows[below:], isSessionItem); i >= 0 {
		l.Select(below + i)
	}
}

// stepSession moves the cursor to the next session in the direction of delta,
// wrapping past either end and over the lines that are none.
func (l *sessionList) stepSession(delta int) {
	rows := l.VisibleItems()
	for i := range rows {
		at := ((l.cursor+delta*(i+1))%len(rows) + len(rows)) % len(rows)
		if isSessionItem(rows[at]) {
			l.Select(at)
			return
		}
	}
}

// step moves the cursor by delta, wrapping past either end.
func (l *sessionList) step(delta int) {
	if n := len(l.VisibleItems()); n > 0 {
		l.Select(((l.cursor+delta)%n + n) % n)
	}
}
