package tui

import (
	"slices"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// picture is a page's list as it was drawn. It is only ever read: nothing is
// acted on through it but by what a line stood for, looked up on the list as it
// is now.
type picture struct {
	// lines is what every line of the list stood for, on screen or not, none for
	// one the highlight can't rest on. Those from from up to to were on screen,
	// the first of them on the row top.
	lines         []lineID
	from, to, top int
	// edge is the column the list ended at, and form how the preview stood by it.
	edge int
	form previewForm
	// shown is the session a preview over the whole screen showed in the list's
	// place, and foot the keys it named on the screen's last row, all a tap can reach
	// of it.
	shown lineID
	foot  []placedKey
	// screenful is how many lines a page is on the sessions' list, which scrolls,
	// and perPage how many projects one is on theirs, which has pages.
	screenful, perPage int
	// width and height are the screen's, and at when the list was replaced.
	width, height int
	at            time.Time
	// scrolled is whether the user has moved what is in view since, after which its
	// rows say nothing.
	scrolled bool
}

func (p picture) same(o picture) bool {
	return p.from == o.from && p.to == o.to && p.top == o.top && p.edge == o.edge && slices.Equal(p.lines, o.lines) &&
		p.form == o.form && p.shown == o.shown && slices.Equal(p.foot, o.foot) && (p.form != previewWhole || p.height == o.height)
}

// place is what a place on the screen stood for: a line of the list, or a key the
// whole-screen preview named beside the session it showed.
type place struct {
	id    lineID
	press tea.KeyPressMsg
}

// on is what x, y stood for. A key of the footer's is reached from beside it and
// from the border over it too, a finger being no finer than that.
func (p picture) on(x, y int) place {
	if p.form == previewWhole {
		for _, k := range p.foot {
			if x >= k.from-1 && x <= k.to && y >= p.height-2 && y < p.height {
				return place{p.shown, k.press}
			}
		}
		return place{}
	}
	if i := p.from + y - p.top; x < p.edge && i >= p.from && i < p.to {
		return place{id: p.lines[i]}
	}
	return place{}
}

func (p picture) holds(id lineID) bool { return id != lineID{} && slices.Contains(p.lines, id) }

// projectPicture is the projects' list as it is drawn, but for where on the
// screen that is.
func projectPicture(l list.Model) picture {
	d := ProjectDelegate{}
	rows := d.Height() + d.Spacing()
	from, to := l.Paginator.GetSliceBounds(len(l.VisibleItems()))
	p := picture{from: from * rows, to: to * rows, perPage: l.Paginator.PerPage}
	for _, item := range l.VisibleItems() {
		p.lines = append(p.lines, slices.Repeat([]lineID{idOf(item)}, d.Height())...)
		p.lines = append(p.lines, make([]lineID, d.Spacing())...)
	}
	return p
}

// move is a way the user moves the highlight.
type move int

const (
	lineUp move = iota
	lineDown
	pageUp
	pageDown
	// sessionAbove and sessionBelow are the preview's over the whole screen, over
	// the lines that are none.
	sessionAbove
	sessionBelow
	// pastSnoozed is the move a snooze makes, to the next session below.
	pastSnoozed
)

// moveKeys are the keys of each move. A list's own bindings won't do: bubbles
// turns off those with nowhere to go, and one pressed may have had somewhere on
// the list the user saw.
var moveKeys = func() map[move]key.Binding {
	keys := list.DefaultKeyMap()
	pinArrowOnlyNav(&keys)
	return map[move]key.Binding{lineUp: keys.CursorUp, lineDown: keys.CursorDown, pageUp: keys.PrevPage, pageDown: keys.NextPage}
}()

// moveOf is the move msg asks for, false where it is anything else.
func moveOf(msg tea.Msg) (move, bool) {
	if pressed, ok := msg.(tea.KeyPressMsg); ok {
		for by, binding := range moveKeys {
			if key.Matches(pressed, binding) {
				return by, true
			}
		}
	}
	return 0, false
}

func (by move) paged() bool { return by == pageUp || by == pageDown }

// after is what by goes to from the line from, none where p has no such line.
func (p picture) after(from lineID, by move) lineID {
	if !p.holds(from) {
		return lineID{}
	}
	stops := p.stops()
	at := slices.Index(stops, from)
	switch by {
	case lineUp:
		return stops[(at+len(stops)-1)%len(stops)]
	case lineDown:
		return stops[(at+1)%len(stops)]
	case sessionAbove:
		return nextSession(stops, at, -1)
	case sessionBelow:
		return nextSession(stops, at, +1)
	case pageUp:
		return p.paged(stops, at, -1)
	case pageDown:
		return p.paged(stops, at, +1)
	}
	below := stops[at+1:]
	if i := slices.IndexFunc(below, func(id lineID) bool { return id.kind == lineSession }); i >= 0 {
		return below[i]
	}
	return from
}

// nextSession is the session next to the stop at at in the direction of delta,
// past either end, that stop itself where there is no other.
func nextSession(stops []lineID, at, delta int) lineID {
	for i := range stops {
		if next := stops[((at+delta*(i+1))%len(stops)+len(stops))%len(stops)]; next.kind == lineSession {
			return next
		}
	}
	return stops[at]
}

// stops is what the highlight can rest on, once each, a project taking two lines.
func (p picture) stops() []lineID {
	stops := slices.DeleteFunc(slices.Clone(p.lines), func(id lineID) bool { return id == lineID{} })
	return slices.Compact(stops)
}

// paged is the stop a page up or down from the one at at: on a list of pages, as
// far down the next, where there is one; on one that scrolls, the furthest within
// a screenful.
func (p picture) paged(stops []lineID, at, delta int) lineID {
	if p.perPage > 0 {
		if page := at/p.perPage + delta; page < 0 || page*p.perPage >= len(stops) {
			return stops[at]
		}
		return stops[min(at+delta*p.perPage, len(stops)-1)]
	}
	line, to := slices.Index(p.lines, stops[at]), stops[at]
	for i := 1; i <= p.screenful; i++ {
		if next := line + delta*i; next >= 0 && next < len(p.lines) && p.lines[next] != (lineID{}) {
			to = p.lines[next]
		}
	}
	return to
}
