package tui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

// cardList is the list of a card: which of its rows is highlighted, held by what
// the row stands for however the rows come and go, and what a key or a tap means
// as they do. Each row is told by a key of its own, empty for one the highlight
// doesn't rest on, such as a heading.
type cardList struct {
	// at is the key of the row highlighted, empty for none, and offset the first
	// row in view.
	at     string
	offset int
	// asked is that the user has just asked for the rows there are, so the first of
	// them is what they asked for.
	asked bool
	// drawn is the rows as they are on screen, and replaced what they were before
	// each change that was none of the user's. changed is when such a change last
	// was of the rows there are or the one highlighted, and resting until when Enter
	// waits, since it may have been meant for the row highlighted before, restBegan
	// being when that began.
	drawn                       picture
	replaced                    []picture
	changed, restBegan, resting time.Time
	// pressed is the key of the row a press landed on, awaiting its release, and
	// pressedOn the rows as they were drawn there.
	pressed   string
	pressedOn picture
	// uncovered is that what was open over the card has just closed, so its rows may
	// have changed unseen.
	uncovered bool
}

// ask has the first of the rows to come highlighted as what the user asked for, and
// forgets those there were.
func (l *cardList) ask() { *l = cardList{asked: true, drawn: l.drawn} }

// row is where the row highlighted is among keys, -1 for none.
func (l cardList) row(keys []string) int {
	if l.at == "" {
		return -1
	}
	return slices.Index(keys, l.at)
}

// rests reports whether Enter waits.
func (l cardList) rests(now time.Time) bool { return now.Before(l.resting) }

func (l *cardList) rest(now time.Time) { l.restBegan, l.resting = now, now.Add(moveSettle) }

// hold keeps the highlight on its row for as long as keys has it. Where it no
// longer does, or nothing was highlighted, the first row is, once ready; Enter
// then waits unless the user asked for these rows, since they haven't seen it
// there.
func (l *cardList) hold(keys []string, ready bool, now time.Time) {
	if l.row(keys) < 0 {
		l.at = ""
		if stops := stopsOf(keys); ready && len(stops) > 0 {
			if l.at = stops[0]; !l.asked {
				l.put(stops[0], now)
			}
		}
	}
	l.asked = false
}

// near puts the highlight on the row now where the one it was on stood, that having
// gone: beside what the user was at, not back at the first. Enter waits unless it
// went by their own doing as they looked at it.
func (l *cardList) near(keys []string, own bool, now time.Time) {
	stood := slices.Index(l.drawn.lines, lineID{key: l.at})
	if l.at == "" || stood < 0 || len(keys) == 0 || l.row(keys) >= 0 {
		return
	}
	at := keys[min(l.offset+stood, len(keys)-1)]
	if own && !l.uncovered {
		l.at = at
		return
	}
	l.put(at, now)
}

// put has the row of key highlighted by none of the user's doing, so Enter waits.
func (l *cardList) put(key string, now time.Time) {
	l.at, l.changed = key, now
	l.rest(now)
}

// saw notes the rows as they are drawn now, own being that the user's own doing
// changed them.
func (l *cardList) saw(drawn picture, own bool, now time.Time) {
	own, l.uncovered = own && !l.uncovered, false
	others := !slices.Equal(drawn.lines, l.drawn.lines)
	switch {
	case own && others:
		l.replaced = nil
	case !own && len(l.drawn.lines) > 0 && !drawn.same(l.drawn):
		was := l.drawn
		was.at = now
		l.replaced = append(replacedSince(now.Add(-moveSettle), l.replaced), was)
	}
	if !own && others {
		l.changed = now
	}
	l.drawn = drawn
}

// stopsOf is those of keys the highlight rests on.
func stopsOf(keys []string) []string {
	return slices.DeleteFunc(slices.Clone(keys), func(key string) bool { return key == "" })
}

// step moves the highlight, past either end to the other. One soon after the rows
// changed may be on its way to another than it finds, so Enter waits. It ends no
// wait there is, as on the page's list.
func (l *cardList) step(keys []string, by move, now time.Time) {
	stops := stopsOf(keys)
	if len(stops) == 0 {
		return
	}
	at, last, page := l.row(stops), len(stops)-1, max(len(l.drawn.stops()), 1)
	switch by {
	case lineUp:
		if at--; at < 0 {
			at = last
		}
	case lineDown:
		at = (at + 1) % len(stops)
	case pageUp:
		at = max(at-page, 0)
	case pageDown:
		at = min(at+page, last)
	}
	l.at, l.asked = stops[at], false
	switch {
	case l.rests(now):
		l.resting = restedOn(l.restBegan, now)
	case now.Before(l.changed.Add(moveSettle)):
		l.rest(now)
	}
}

func (l *cardList) press(msg tea.MouseClickMsg, now time.Time) {
	l.pressed = ""
	if msg.Button == tea.MouseLeft {
		l.pressed, l.pressedOn = l.on(msg.X, msg.Y, now), l.drawn
	}
}

// release ends a press, reporting whether it was a tap, on the row now
// highlighted. The press may itself have moved the rows, answering what the card says
// over them.
func (l *cardList) release(msg tea.MouseReleaseMsg) bool {
	pressed := l.pressed
	l.pressed = ""
	if pressed == "" || l.pressedOn.on(msg.X, msg.Y).id.key != pressed || !slices.Contains(l.drawn.lines, lineID{key: pressed}) {
		return false
	}
	l.at, l.asked, l.resting = pressed, false, time.Time{}
	return true
}

// on is the key of the row drawn at x, y of the screen, empty for none, and where
// another was a moment ago, since the finger may have been on its way to that.
func (l cardList) on(x, y int, now time.Time) string {
	row := l.drawn.on(x, y)
	for _, was := range replacedSince(now.Add(-moveSettle), l.replaced) {
		if was.on(x, y) != row {
			return ""
		}
	}
	return row.id.key
}

// lists has the card's body be the rows of l, whose keys are keys, each drawn by
// row. The highlight brings into view with it, as far as there is room, the rows next
// to it that it doesn't rest on: a heading over it, or what ends the list.
func (c *card) lists(l cardList, keys []string, row func(i int) string) {
	at := max(l.row(keys), 0)
	over, under := at, at+1
	for over > 0 && keys[over-1] == "" {
		over--
	}
	for under < len(keys) && keys[under] == "" {
		under++
	}
	c.offset, c.from, c.to = min(l.offset, over), at, under
	c.rows, c.row = len(keys), row
}

// settleList settles l under what msg brought. keys are its rows as they are now,
// ready whether one of them may be highlighted where none is, and view the card
// with them in it.
func (m Model) settleList(l *cardList, keys []string, ready bool, view func() cardView, msg tea.Msg) {
	now := m.clock()
	l.hold(keys, ready, now)
	v := view()
	l.offset = v.from
	w, h := m.termDims()
	drawn := picture{top: m.cardTop(v), edge: w}
	if kind, _ := cardOf(m.modal); kind.over != nil {
		left, _, _, _ := gutterPadding(w, h, m.contentWidth(), m.contentHeight())
		at := m.placedCard(v)
		drawn.left, drawn.edge = left+at.x, left+at.x+at.w
	}
	for _, k := range keys[min(v.from, len(keys)):min(v.to, len(keys))] {
		drawn.lines = append(drawn.lines, lineID{key: k})
	}
	drawn.to = len(drawn.lines)
	l.saw(drawn, usersOwn(msg), now)
}
