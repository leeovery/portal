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
	// whole is the text a filter finds only held whole, empty for none: a session
	// search's. Any other is found fuzzily.
	whole string
	// search is whether a session search opened the picker, whole being its term.
	search bool
	input  textinput.Model
	state  list.FilterState
	// began is what the cursor was on as the filter began, and chosen the match the
	// user last left it on, none for none: a change of the list's never leaves it
	// anywhere. The cursor goes back to chosen, else to began, once the filter is taken
	// away.
	began, chosen lineID
	// cursor is the item the cursor is on, -1 while the filter's box is open: what
	// is typed and a chosen row never show at once.
	cursor int
	// away is the session the cursor is on the heading of only because it is folded
	// away under it, which it goes back to once that is in view, until the user moves.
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
// session, by name, or a heading.
type lineID struct {
	kind lineKind
	key  string
}

type lineIDer interface{ lineID() lineID }

// line is s's own. One killed since has another: what the user meant for a session that
// was there does nothing to what is kept of it.
func (s Session) line() lineID {
	if s.killed() {
		return lineID{lineKilledSession, s.Name}
	}
	return lineID{lineSession, s.Name}
}

func (i SessionItem) lineID() lineID { return i.Session.line() }
func (i HeadingItem) lineID() lineID { return i.id }

// renamed is id, the heading of the group n names being that group's under its new name.
func (id lineID) renamed(n naming) lineID {
	if id == groupLine(n.was) {
		return groupLine(n.now)
	}
	return id
}

// renameGroup has the cursor stay on the line it is on as its group's name changes,
// the list still to be arranged again.
func (l *sessionList) renameGroup(n naming) {
	l.items = slices.Clone(l.items)
	for i, item := range l.items {
		if heading, ok := item.(HeadingItem); ok && heading.id == groupLine(n.was) {
			heading.id, heading.Group = groupLine(n.now), n.now
			l.items[i] = heading
		}
	}
	into := make(map[lineID]lineID, len(l.into))
	for row, heading := range l.into {
		into[row] = heading.renamed(n)
	}
	l.into = into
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

func (l sessionList) byState() bool { return l.order == prefs.ModeByState && !l.searching() }

// placeKind is what the rows say of where their sessions live.
type placeKind int

const (
	groupAndProject placeKind = iota
	// projectAlone is under something that says the group already.
	projectAlone
	// folderMade is that of a picker a session search opened, for as long as it is open.
	folderMade
)

func (l sessionList) places() placeKind {
	switch {
	case l.search:
		return folderMade
	case l.byGroup() || l.alone.on && !l.searching():
		return projectAlone
	}
	return groupAndProject
}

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
// as it was. With the filter's box open the cursor is on nothing.
func (l *sessionList) Select(i int) {
	if l.SettingFilter() {
		return
	}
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

// isSessionItem is whether item is a session's, and no killed one's.
func isSessionItem(item list.Item) bool { return idOf(item).kind == lineSession }

func (l *sessionList) setSize(width, height int) {
	l.width, l.height = width, height
	l.scrollToCursor()
}

// moveTo puts the cursor on what id stands for, or, with that folded away, on
// its heading. It reports whether either is there.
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

// lineOf is the line id stands for, or its heading where it is folded away, none where
// it has gone.
func (l sessionList) lineOf(id lineID) lineID {
	i := l.find(id)
	if i < 0 {
		return lineID{}
	}
	return idOf(l.VisibleItems()[i])
}

func (l sessionList) find(id lineID) int {
	items := l.VisibleItems()
	if i := indexOf(id, items); i >= 0 || l.searching() {
		return i
	}
	return indexOf(l.into[id], items)
}

// relist gives the list its sessions arranged again. Rows that were in view stay
// where they were on screen, as far as they can, and hold keeps the cursor on
// what it was on, or, once that has gone, on the nearest after it still there, a
// session's row for a session, else the last, and never on what is killed for what wasn't
// while there is anything else. In another order one on a line that
// isn't there, a heading or a session of a hidden group, goes to the first session, as it does without hold, or from an empty list,
// where no one has chosen a row.
func (l *sessionList) relist(next arrangement, hold bool) {
	was, held, chosen := l.lines(), l.fromCursor(), l.chosen
	defer func() { l.chosen = chosen }()
	reordered := next.order != l.order
	l.arrangement = next
	l.runFilter()
	if l.searching() && len(l.matches) == 0 {
		l.focusFilter()
	}
	if l.SettingFilter() {
		return // Its list is at its top.
	}
	if !hold || len(held) == 0 {
		l.selectFirst()
		return
	}
	if reordered {
		l.offset = 0
	} else {
		l.offset += l.drift(was)
	}
	if l.moveTo(held[0]) {
		return
	}
	if reordered {
		l.selectFirst()
		return
	}
	// A neighbour folded away has no line of its own to go to.
	for _, id := range held[1:] {
		if at := indexOf(id, l.VisibleItems()); at >= 0 {
			l.Select(at)
			return
		}
	}
	l.Select(l.lastFor(held[0]) - 1)
}

// lastFor is how many of the items there are for a cursor that was on id to end on.
func (l sessionList) lastFor(id lineID) int {
	items := l.VisibleItems()
	if at := indexOf(killedLine, items); at >= 0 && !id.kind.killed() {
		return max(at, 1)
	}
	return len(items)
}

// fromCursor is what the cursor stays with, and what it goes to in turn once that has
// gone: for a session, the others like it after it before anything else there.
func (l sessionList) fromCursor() []lineID {
	items := l.VisibleItems()
	var ids, alike []lineID
	if l.away != (lineID{}) {
		ids = append(ids, l.away)
	}
	for _, item := range items[clampInt(l.cursor, 0, len(items)):] {
		id := idOf(item)
		if len(ids) > 0 && id.kind.killed() && !ids[0].kind.killed() {
			break
		}
		ids = append(ids, id)
		if id.kind == ids[0].kind {
			alike = append(alike, id)
		}
	}
	if len(ids) > 0 && ids[0].kind.session() && l.away == (lineID{}) {
		return slices.Concat(alike, ids)
	}
	return ids
}

func (l *sessionList) runFilter() {
	l.matches = nil
	if l.searching() {
		l.matches = sessionItems(l.sought().find(l.all))
	}
}

// sought is what the filter finds by, nothing without one.
func (l sessionList) sought() sought {
	if !l.searching() {
		return sought{}
	}
	return sought{text: l.query(), whole: l.query() == strings.TrimSpace(l.whole), places: l.places()}
}

// focusFilter opens the filter's box, the list at its top and the cursor on nothing.
func (l *sessionList) focusFilter() {
	l.state, l.cursor, l.away, l.offset = list.Filtering, -1, lineID{}, 0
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
	if l.searching() && len(l.matches) == 0 {
		l.focusFilter() // For what to be typed on, there being nothing to act on.
	}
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

// leftOn is the match the user left the cursor on, none where they have only typed.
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
