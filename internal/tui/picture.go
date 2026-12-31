package tui

import (
	"slices"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// picture is a list as it was drawn. It is only ever read: nothing is
// acted on through it but by what a line stood for, looked up on the list as it
// is now.
type picture struct {
	// lines is what every line of the list stood for, on screen or not, none for
	// one the highlight can't rest on. Those from from up to to were on screen,
	// the first of them on the row top.
	lines         []lineID
	from, to, top int
	// asleep are the sessions among them that were.
	asleep []string
	// cursor is the line the list's own was on, highlighted but where a session watched has
	// no line.
	cursor lineID
	// headings are how those among them stood.
	headings []headingSeen
	// left is the column the list began at, edge the one it ended at, and form how the
	// preview stood by it.
	left, edge int
	form       previewForm
	// shown is the session a preview over the whole screen showed in the list's
	// place, and foot the keys it named on the screen's last row, all a tap can reach
	// of it.
	shown lineID
	foot  []placedKey
	// orders are those the header named, on the row head, none where the list wasn't
	// drawn. They are no part of whether two pictures are the same: only the user's own
	// doing changes them, but for a resize.
	orders []placedOrder
	head   int
	// screenful is how many lines a page of it is.
	screenful int
	// width and height are the screen's, and at when the list was replaced.
	width, height int
	at            time.Time
	// scrolled is whether the user has moved what is in view since, after which its
	// rows say nothing.
	scrolled bool
}

// headingSeen is how a heading stood: whether its group was hidden, and whether it was
// folded.
type headingSeen struct {
	id             lineID
	hidden, folded bool
}

// asSeen is h as p has it, or as it is where p has no such heading.
func (p picture) asSeen(h HeadingItem) HeadingItem {
	if i := slices.IndexFunc(p.headings, func(seen headingSeen) bool { return seen.id == h.id }); i >= 0 {
		h.hidden, h.folded = p.headings[i].hidden, p.headings[i].folded
	}
	return h
}

// sameLines is whether each has the same lines, their headings standing alike.
func (p picture) sameLines(o picture) bool {
	return slices.Equal(p.lines, o.lines) && slices.Equal(p.headings, o.headings)
}

func (p picture) same(o picture) bool {
	return p.from == o.from && p.to == o.to && p.top == o.top && p.left == o.left && p.edge == o.edge && p.sameLines(o) && slices.Equal(p.asleep, o.asleep) &&
		p.form == o.form && p.shown == o.shown && slices.Equal(p.foot, o.foot) && (p.form != previewWhole || p.height == o.height)
}

// place is what a place on the screen stood for: a line of the list, an order the
// header named, or a key the whole-screen preview named beside the session it showed.
type place struct {
	id    lineID
	order namedOrder
	press tea.KeyPressMsg
}

// on is what x, y stood for. A key of the footer's is reached from beside it and
// from the border over it too, a finger being no finer than that.
func (p picture) on(x, y int) place {
	if p.form == previewWhole {
		for _, k := range p.foot {
			if x >= k.from-1 && x <= k.to && y >= p.height-2 && y < p.height {
				return place{id: p.shown, press: k.press}
			}
		}
		return place{}
	}
	if y == p.head {
		for _, o := range p.orders {
			if x >= o.from && x < o.to {
				return place{order: o.namedOrder}
			}
		}
	}
	if i := p.from + y - p.top; x >= p.left && x < p.edge && i >= p.from && i < p.to {
		return place{id: p.lines[i]}
	}
	return place{}
}

// first is the first of what the highlight can rest on, none for none.
func (p picture) first() lineID {
	stops := p.stops()
	if len(stops) == 0 {
		return lineID{}
	}
	return stops[0]
}

func (p picture) holds(id lineID) bool { return id != lineID{} && slices.Contains(p.lines, id) }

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
	// onward is the move off a session on its way out.
	onward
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
	}
	return p.paged(stops, at, +1)
}

// past is where a step off from, one of the sessions going, goes: the next below that isn't
// one, a killed session for a killed one alone, or else, where it may go back, the last
// above, or nowhere.
func (p picture) past(from lineID, going []string, back bool) lineID {
	if !p.holds(from) {
		return lineID{}
	}
	stops := p.stops()
	at := slices.Index(stops, from)
	stays := func(id lineID) bool { return id.kind == from.kind && !slices.Contains(going, id.key) }
	if i := slices.IndexFunc(stops[at:], stays); i >= 0 {
		return stops[at+i]
	}
	for _, id := range slices.Backward(stops[:at]) {
		if back && stays(id) {
			return id
		}
	}
	return from
}

// nextSession is the session next to the stop at at in the direction of delta,
// past either end, that stop itself where there is no other.
func nextSession(stops []lineID, at, delta int) lineID {
	for i := range stops {
		if next := stops[((at+delta*(i+1))%len(stops)+len(stops))%len(stops)]; next.kind.session() {
			return next
		}
	}
	return stops[at]
}

// stops is what the highlight can rest on.
func (p picture) stops() []lineID {
	return slices.DeleteFunc(slices.Clone(p.lines), func(id lineID) bool { return id == lineID{} })
}

// paged is the stop a page up or down from the one at at: the furthest within a
// screenful.
func (p picture) paged(stops []lineID, at, delta int) lineID {
	line, to := slices.Index(p.lines, stops[at]), stops[at]
	for i := 1; i <= p.screenful; i++ {
		if next := line + delta*i; next >= 0 && next < len(p.lines) && p.lines[next] != (lineID{}) {
			to = p.lines[next]
		}
	}
	return to
}
