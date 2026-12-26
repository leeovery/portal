package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
)

// sessionList is the picker's list: the sessions as arranged, a cursor on one of
// them or on a line that folds, and the lines in view (session_list_view.go).
// It scrolls by lines and has no pages. Every change to what it holds keeps the
// cursor on its session, wherever that comes to stand.
type sessionList struct {
	arrangement
	// matches is what a filter found, in place of the items while it has text.
	matches []list.Item
	input   textinput.Model
	state   list.FilterState
	// began is what the cursor was on as the filter began, and chosen the match the
	// user last left it on, none for none: in the filter's box only an arrow leaves it
	// anywhere, and a change of the list's never does. The cursor goes back to chosen,
	// else to began, once the filter is taken away.
	began, chosen lineID
	cursor        int
	// away is the session the cursor is on the line of only because it is folded
	// into it, which it goes back to once that is in view, until the user moves.
	away lineID
	// offset is the first line in view.
	offset        int
	width, height int
	keys          list.KeyMap
}

func newSessionList(items []list.Item) sessionList {
	l := sessionList{input: stillInput(), keys: list.DefaultKeyMap()}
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

// lineID is what a line of the list stands for however the list moves: a
// session, by name, or the line that folds a group or its asleep sessions.
type lineID struct {
	kind lineKind
	key  string
}

type lineIDer interface{ lineID() lineID }

func (i SessionItem) lineID() lineID { return lineID{lineSession, i.Session.Name} }
func (i GroupItem) lineID() lineID   { return lineID{lineGroup, foldKey(i.Group)} }
func (i AsleepItem) lineID() lineID  { return lineID{lineAsleep, foldKey(i.Group)} }

// renamed is id, a line of the group n names being that group's under its new name.
func (id lineID) renamed(n naming) lineID {
	if (id.kind == lineGroup || id.kind == lineAsleep) && id.key == foldKey(n.was) {
		id.key = foldKey(n.now)
	}
	return id
}

// renameGroup has the cursor stay on the line it is on as its group's name changes,
// the list still to be arranged again.
func (l *sessionList) renameGroup(n naming) {
	l.items = slices.Clone(l.items)
	for i, item := range l.items {
		if id := idOf(item); id == id.renamed(n) {
			continue
		}
		switch line := item.(type) {
		case GroupItem:
			line.Group = n.now
			l.items[i] = line
		case AsleepItem:
			line.Group = n.now
			l.items[i] = line
		}
	}
	l.began, l.chosen = l.began.renamed(n), l.chosen.renamed(n)
}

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

// query is what the filter finds by: its text, the spaces about it no part.
func (l sessionList) query() string { return strings.TrimSpace(l.input.Value()) }

// searching is whether the filter has a query, so its matches show in place of
// the list.
func (l sessionList) searching() bool { return l.state != list.Unfiltered && l.query() != "" }

func (l sessionList) byGroup() bool { return l.order == prefs.ModeByGroup && !l.searching() }

// groupSaid is whether something over a session says its group already.
func (l sessionList) groupSaid() bool { return l.byGroup() || l.alone.on && !l.searching() }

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

// Select puts the cursor on the item at i, in view, for the user: relist keeps chosen
// as it was.
func (l *sessionList) Select(i int) {
	l.away = lineID{}
	l.cursor = max(min(i, len(l.VisibleItems())-1), 0)
	l.scrollToCursor()
	if l.state == list.FilterApplied {
		l.noteChosen()
	}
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

// lineOf is the line id stands for, or has folded into, none where it has gone.
func (l sessionList) lineOf(id lineID) lineID {
	i := l.find(id)
	if i < 0 {
		return lineID{}
	}
	return idOf(l.VisibleItems()[i])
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
// else the last. Without hold, or from an empty list, no one has chosen a row,
// so the cursor goes to the first.
func (l *sessionList) relist(next arrangement, hold bool) {
	was, held, chosen := l.lines(), l.fromCursor(), l.chosen
	defer func() { l.chosen = chosen }()
	reordered := next.order != l.order
	l.arrangement = next
	l.runFilter()
	if !hold || len(held) == 0 {
		l.selectFirst()
		return
	}
	if reordered {
		l.offset = 0
	} else {
		l.offset += l.drift(was)
	}
	switch at := slices.IndexFunc(held, l.moveTo); {
	case at < 0:
		l.Select(len(l.VisibleItems()) - 1)
	case at > 0: // Only its neighbour's line, so not to follow that off it.
		l.away = lineID{}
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
		l.matches = sessionItems(findIn(l.all, l.query()))
	}
}

func (l *sessionList) focusFilter() {
	l.state = list.Filtering
	l.input.CursorEnd()
	l.input.Focus()
}

// filterTo filters the list to text, in the state given.
func (l *sessionList) filterTo(text string, state list.FilterState) {
	l.began = l.held()
	l.input.SetValue(text)
	if state == list.Filtering {
		l.focusFilter()
	} else {
		l.applyFilter()
	}
	l.runFilter()
	l.selectFirst()
	l.chosen = lineID{} // The first match is nobody's choice.
}

// applyFilter hands the keys back to the list, filtered to the query; with
// none, it is not filtered at all.
func (l *sessionList) applyFilter() {
	l.input.Blur()
	l.state = list.FilterApplied
	if l.query() == "" {
		l.input.Reset()
		l.state = list.Unfiltered
	}
}

// ResetFilter shows the whole list again.
func (l *sessionList) ResetFilter() {
	l.chosen = l.leftOn()
	l.input.Reset()
	l.input.Blur()
	l.state, l.matches = list.Unfiltered, nil
	l.offset = 0
	l.goBack()
}

// leftOn is the match the user left the cursor on, none where they have only typed:
// with the keys the list's, the one it is on, as long as there is any.
func (l sessionList) leftOn() lineID {
	if item := l.SelectedItem(); l.state == list.FilterApplied && item != nil {
		return idOf(item)
	}
	return l.chosen
}

// goBack puts the cursor, the filter taken away, where the user last had it.
func (l *sessionList) goBack() {
	if !l.moveTo(l.chosen) && !l.moveTo(l.began) {
		l.selectFirst()
	}
}

// noteChosen notes the match the cursor is on as the one the user left it on.
func (l *sessionList) noteChosen() {
	if l.state != list.Unfiltered && l.SelectedItem() != nil {
		l.chosen = l.held()
	}
}

// Update takes a key the page has no meaning of its own for: one that opens or
// clears the filter, or types in its box.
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
	case key.Matches(pressed, l.keys.Filter):
		l.chosen = l.leftOn()
		if l.state == list.Unfiltered {
			l.began, l.chosen = l.held(), lineID{}
		}
		l.focusFilter()
	}
	return l, nil
}
