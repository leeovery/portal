package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// card is a panel over the list, cleared for all but the themes', that takes every key
// until it closes: a title, what holds still under that, the rows it is for, and its
// keys. The list takes it for a prompt. Its rows are drawn by a cardPen, each as wide as that is.
type card struct {
	title []inkedText
	// why stands under the title, saying why the card is up, empty for one the user
	// opened. It goes before the card's rows do.
	why string
	// badge stands at the title's right end, empty for none.
	badge string
	// head holds still between the title and the body: a box typed into. The
	// body scrolls: it is as many rows as rows, each drawn by row once in view.
	head []string
	rows int
	row  func(i int) string
	// most is how many rows of body show at once: the card keeps the room for
	// them, and a row under them says how many more there are, or its note. Zero
	// gives the card all its rows, as far as the screen has room, and the bottom
	// border says which way there are more.
	most int
	// airy has a blank row close the body, where the screen has room for all of it,
	// and led one open it too.
	airy, led bool
	// offset is the first row of the body in view as it was last left, and from up
	// to to are those that must be.
	offset, from, to int
	note             cardNote
	// keys are the footer's, the way out last. That one stays, and those before it
	// go from the right where they don't fit.
	keys []keymapEntry
}

// cardNote is what a card says of what was asked of it: why it wasn't done, or,
// where nothing is amiss, what it waits on.
type cardNote struct {
	text  string
	amiss bool
}

// cardNoteRows is the most rows a note takes. The log has the whole of a longer
// one.
const cardNoteRows = 4

const (
	// cardInset parts what a card says from its borders. A row of a list comes a
	// cell nearer, since the highlight is drawn wider than what is on it.
	cardInset     = 2
	cardListInset = 1
)

// cardPen draws a card's rows, width cells between its borders.
type cardPen struct {
	sessionRows
	width int
}

// cardPen is for a card as wide as wanted, or as the page where that is
// narrower.
func (m Model) cardPen(wanted int) cardPen {
	return cardPen{sessionRows: m.sessionRows(), width: max(min(wanted, m.contentWidth())-2, 1)}
}

// room is the cells between the insets.
func (p cardPen) room() int { return max(p.width-2*cardInset, 1) }

// says is a row of what a card says.
func (p cardPen) says(parts ...inkedText) string {
	row := p.row(p.width, false)
	row.to(cardInset)
	for _, part := range parts {
		row.putWithin(p.width-cardInset, part.ink, part.text)
	}
	return row.String()
}

// holds is a row of what is drawn already, no wider than room.
func (p cardPen) holds(drawn string) string {
	row := p.row(p.width, false)
	row.to(cardInset)
	row.cells.WriteString(drawn)
	row.at += lipgloss.Width(drawn)
	return row.String()
}

// listed is a row of a card's list, drawn by draw over the highlight's width.
func (p cardPen) listed(chosen bool, draw func(*rowCells)) string {
	row := p.row(max(p.width-2*cardListInset, 1), chosen)
	draw(row)
	side := headerCanvasBg(p.theme, p.colourless).Render(spaces(cardListInset))
	return cutCells(side+row.String()+side, p.width, "")
}

func (p cardPen) titleRow(c card) string {
	row := p.row(p.width, false)
	row.to(cardInset)
	edge := p.width - cardInset
	if c.badge != "" {
		edge -= ansi.StringWidth(c.badge) + cellGap
	}
	for _, part := range c.title {
		row.putWithin(edge, part.ink, part.text)
	}
	if c.badge != "" {
		row.endBy(p.width-cardInset, inkedText{bold(accentAttention), c.badge})
	}
	return row.String()
}

// noteRows are n's text wrapped to the card, none where it says nothing.
func (p cardPen) noteRows(n cardNote) []string {
	lines := n.lines(p.room())
	rows := make([]string, len(lines))
	for i, line := range lines {
		rows[i] = p.says(line)
	}
	return rows
}

// lines are n's text wrapped to width, none where it says nothing.
func (n cardNote) lines(width int) []inkedText {
	if n.text == "" {
		return nil
	}
	lead, i := "", plain(textMuted)
	if n.amiss {
		lead, i = flashWarningGlyph+" ", plain(accentAttention)
	}
	indent := lipgloss.Width(lead)
	var lines []inkedText
	for _, line := range wrapCappedAtSpaces(n.text, max(width-indent, 1), cardNoteRows, "…") {
		lines = append(lines, inkedText{i, lead + line})
		lead = spaces(indent)
	}
	return lines
}

// keysWidth is the cells a card's keys take, the gaps between them counted.
func keysWidth(keys []keymapEntry) int {
	n := footerKeyGap * (len(keys) - 1)
	for _, k := range keys {
		n += lipgloss.Width(k.Key) + 1 + lipgloss.Width(k.Action)
	}
	return n
}

func (p cardPen) keysRow(keys []keymapEntry) string {
	for len(keys) > 1 && keysWidth(keys) > p.room() {
		keys = slices.Delete(slices.Clone(keys), len(keys)-2, len(keys)-1)
	}
	hints := make([]string, len(keys))
	for i, k := range keys {
		hints[i] = boldKeyHint(k, p.theme, p.colourless)
	}
	return p.holds(strings.Join(hints, headerCanvasBg(p.theme, p.colourless).Render(spaces(footerKeyGap))))
}

// moreRow says how many rows of a card's list are out of view under it.
func (p cardPen) moreRow(below int) string {
	return p.listed(false, func(row *rowCells) {
		if below > 0 {
			row.endBy(row.width-cardListEdge, inkedText{plain(textMuted), fmt.Sprintf("▼ %d more", below)})
		}
	})
}

// cardListEdge is what a row of a card's list keeps clear at its right, inside
// the highlight.
const cardListEdge = 2

// cardView is a card as a screen has room for it: its rows, the first of its
// body's at bodyAt, being those of the body from from up to to.
type cardView struct {
	rows             []string
	bodyAt, from, to int
}

// view fits c in height rows. Its body scrolls first. Where that leaves it no
// row, its title goes, then its keys.
func (p cardPen) view(c card, height int) cardView {
	note := p.noteRows(c.note)
	above, below := [][]string{{p.titleRow(c)}}, [][]string{{p.keysRow(c.keys)}}
	if len(c.head) > 0 {
		above = append(above, c.head)
	}
	if c.most == 0 && len(note) > 0 {
		below[0] = append(note, below[0]...)
	}
	if why := p.noteRows(cardNote{text: c.why}); height-rowsAround(above, below)-len(why) >= cardMoreFloor {
		above[0] = append(above[0], why...)
	}
	if height-rowsAround(above, below) < 1 {
		above = above[1:]
	}
	if height-rowsAround(above, below) < 1 {
		below = nil
	}
	room := max(height-rowsAround(above, below), 1)
	if c.most > 0 {
		return p.listView(c, note, min(room, c.most+1), above, below)
	}
	return p.fieldsView(c, room, above, below)
}

// rowsAround is how many rows a card has but for its body's.
func rowsAround(compartments ...[][]string) int {
	n := 2
	for _, some := range compartments {
		for _, rows := range some {
			n += len(rows) + 1
		}
	}
	return n
}

// cardMoreFloor is the least rows a card's list has where one of them says how
// many more there are.
const cardMoreFloor = 3

// listView has a list's rows over its note, or over how many more there are,
// room rows in all however few it lists.
func (p cardPen) listView(c card, note []string, room int, above, below [][]string) cardView {
	under := note[:min(len(note), room-1)]
	counts := len(under) == 0 && room >= cardMoreFloor
	shown := room - len(under)
	if counts {
		shown--
	}
	from := c.scrolledTo(shown)
	to := min(from+shown, c.rows)
	rows := c.drawn(from, to)
	for len(rows) < shown {
		rows = append(rows, p.says())
	}
	if counts {
		under = []string{p.moreRow(c.rows - to)}
	}
	return p.framed(cardView{from: from, to: to}, slices.Concat(rows, under), "", above, below)
}

func (p cardPen) fieldsView(c card, spare int, above, below [][]string) cardView {
	room := min(spare, c.rows)
	from := c.scrolledTo(room)
	to := from + room
	rows, over := c.drawn(from, to), 0
	if c.airy && spare > c.rows {
		rows = append(rows, p.says())
	}
	if c.led && spare > c.rows+1 {
		rows, over = append([]string{p.says()}, rows...), 1
	}
	v := p.framed(cardView{from: from, to: to}, rows, moreSign(from > 0, to < c.rows), above, below)
	v.bodyAt += over
	return v
}

// scrolledTo is the first row of c's body in view where shown of them are: no
// further from where it was than brings the rows that must be into view.
func (c card) scrolledTo(shown int) int {
	from := min(c.offset, c.from)
	from = max(from, min(c.to-shown, c.from))
	return max(min(from, c.rows-shown), 0)
}

func (c card) drawn(from, to int) []string {
	rows := make([]string, 0, to-from)
	for i := from; i < to; i++ {
		rows = append(rows, c.row(i))
	}
	return rows
}

// framed is v's rows: body between the compartments above and below it, in the
// card's borders.
func (p cardPen) framed(v cardView, body []string, sign string, above, below [][]string) cardView {
	th, border := p.theme, p.theme.Border
	v.rows = []string{panelFrameTop(p.width, border, th, p.colourless)}
	for i, rows := range slices.Concat(above, [][]string{body}, below) {
		if i > 0 {
			v.rows = append(v.rows, panelFrameDivider(p.width, border, th, p.colourless))
		}
		if i == len(above) {
			v.bodyAt = len(v.rows)
		}
		for _, row := range rows {
			v.rows = append(v.rows, panelFrameContentLine(row, border, th, p.colourless))
		}
	}
	v.rows = append(v.rows, panelFrameBottomSigned(p.width, sign, border, th, p.colourless))
	return v
}

// viewCard is the page with v over it.
func (m Model) viewCard(v cardView) string {
	return placeModalOnClearedCanvas(strings.Join(v.rows, "\n"), m.contentWidth(), m.contentHeight())
}

// cardTop is the row of the screen the first of v's body rows is on.
func (m Model) cardTop(v cardView) int {
	w, h := m.termDims()
	_, _, gutter, _ := gutterPadding(w, h, m.contentWidth(), m.contentHeight())
	// Centred as lipgloss centres, the odd row under it.
	return gutter + max(m.contentHeight()-len(v.rows), 0)/2 + v.bodyAt
}
