package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/theme"
)

// Where a row's cells start, from the list's left edge.
const (
	markColumn = 2
	nameColumn = 4
	// The name keeps at least this many cells wherever the place is shown.
	leastNameCells = 33
	// leastCutName is what it keeps beside a word with no room for the place.
	leastCutName = 16
	// cellGap parts a cut cell from the next, and edgeCells is what a row keeps
	// clear at its right.
	cellGap   = 2
	edgeCells = 1
)

// The least widths of the list, its margins among them, at which a row says where
// its session lives, and gives its state a word.
const (
	placeWidth = 56
	wordWidth  = 100
)

const (
	pickedBox   = "■"
	unpickedBox = "□"
	goneBadge   = "session gone"
	openDot     = "●"
	// openLetter is openDot with no colour.
	openLetter = "A"
	// foldedGlyph is the triangle, openGlyph turned, and not the pointer ►, which many
	// fonts draw at half its height.
	foldedGlyph = "▶"
	openGlyph   = "▼"
	noGroup     = "no group"
)

// sessionRows draws the list's lines. A zero Theme draws them colourless.
type sessionRows struct {
	theme theme.Theme
	// colourless is the NO_COLOR carve-out: bold and glyphs alone tell anything.
	colourless bool
	// faintTint is the theme state's.
	faintTint bool
	// now is when ages are told as of.
	now time.Time
	// picking is whether sessions are being picked, which gives each a box. picked are
	// those picked, and gone those a pre-flight found gone, by name.
	picking      bool
	picked, gone map[string]struct{}
	// spun is the frame the marks that spin are on.
	spun spinnerFrame
	// sought is what the rows were found by, which each marks.
	sought sought
}

func isSelected(set map[string]struct{}, name string) bool {
	_, ok := set[name]
	return ok
}

// draw is the list's lines in view, exactly l.height of them, each no wider
// than l.width.
func (r sessionRows) draw(l sessionList) []string {
	lines := l.lines()
	v := l.view(lines)
	items := l.VisibleItems()
	rows := make([]string, 0, l.height)
	r.sought = l.sought()
	for i := v.from; i < v.to; i++ {
		line := lines[i]
		row := r.row(l.width, line.item >= 0 && line.item == l.cursor)
		switch line.lineKind {
		case lineGroup, lineState, lineKilled:
			row.heading(items[line.item].(HeadingItem))
		case lineSession:
			item := items[line.item].(SessionItem)
			row.box(item.Session.Name)
			row.session(item, l.places(), r.lookOf(item.Session, l.byState()))
		case lineKilledSession:
			item := items[line.item].(SessionItem)
			row.session(item, groupAndProject, r.lookOf(item.Session, true))
		}
		if i == v.note {
			row.below(v.below)
		}
		rows = append(rows, row.String())
	}
	if v.below > 0 && v.note < 0 {
		row := r.row(l.width, false)
		row.below(v.below)
		rows = append(rows, row.String())
	}
	for len(rows) < l.height {
		rows = append(rows, "")
	}
	return rows
}

// rowCells is one row of the list, drawn from its left edge.
type rowCells struct {
	sessionRows
	chosen bool
	width  int
	cells  strings.Builder
	// at is how many cells are drawn.
	at int
}

func (r sessionRows) row(width int, chosen bool) *rowCells {
	row := &rowCells{sessionRows: r, chosen: chosen, width: width}
	if hasBar(chosen, r.colourless, r.faintTint) {
		row.put(bold(accentPrimary), selectorBar)
	}
	return row
}

// box draws the box name's session has while sessions are being picked, filled once it
// is. On the row under the cursor an empty one is inked as the rest that is quiet there.
func (r *rowCells) box(name string) {
	switch {
	case !r.picking:
	case isSelected(r.picked, name):
		r.put(bold(accentPrimary), pickedBox)
	case r.chosen:
		r.put(plain(textTertiary), unpickedBox)
	default:
		r.put(plain(textMuted), unpickedBox)
	}
}

func (r *rowCells) style(i ink) lipgloss.Style {
	return rowTokenStyle(lipgloss.NewStyle().Bold(i.bold), i.token(r.theme), r.theme, r.chosen, r.colourless)
}

func (r *rowCells) put(i ink, text string) {
	if text == "" {
		return
	}
	r.cells.WriteString(r.style(i).Render(text))
	r.at += ansi.StringWidth(text)
}

// to leaves the row blank up to column.
func (r *rowCells) to(column int) {
	if column > r.at {
		r.cells.WriteString(rowBgStyle(r.theme, r.chosen, r.colourless).Render(spaces(column - r.at)))
		r.at = column
	}
}

// putWithin draws text, cut to end before column.
func (r *rowCells) putWithin(column int, i ink, text string) {
	if room := column - r.at; room > 0 {
		r.put(i, cutCells(text, room, "…"))
	}
}

// putFound is putWithin with each part of text found has marked. A character is marked
// whole, whatever it is joined of.
func (r *rowCells) putFound(column int, i ink, text string, found []resolver.Span) {
	if len(found) == 0 {
		r.putWithin(column, i, text)
		return
	}
	if room := column - r.at; room > 0 {
		r.putExcerpt(i, startOf(text, room), found)
	}
}

// putExcerpt draws e, marked where found has it.
func (r *rowCells) putExcerpt(i ink, e excerpt, found []resolver.Span) {
	if e.cutBefore() {
		r.put(i, cutMark)
	}
	for at := e.from; at < e.to; {
		from, marked := at, holdsByte(found, e.text, at)
		for at < e.to && holdsByte(found, e.text, at) == marked {
			at += clusterLen(e.text[at:])
		}
		if text := e.text[from:min(at, e.to)]; marked {
			r.putMarked(i, text)
		} else {
			r.put(i, text)
		}
	}
	if e.cutAfter() {
		r.put(i, cutMark)
	}
}

// holdsByte reports whether any of the character that starts at at in text is in found.
func holdsByte(found []resolver.Span, text string, at int) bool {
	end := at + clusterLen(text[at:])
	return slices.ContainsFunc(found, func(s resolver.Span) bool { return s.From < end && at < s.To })
}

func clusterLen(text string) int {
	cluster, _ := ansi.FirstGraphemeCluster(text, ansi.GraphemeWidth)
	return max(len(cluster), 1)
}

// putMarked draws text as what the row was found by, in a cell inked i. With no colour
// bold alone tells it, and a line under it where the rest of the cell is bold too.
func (r *rowCells) putMarked(i ink, text string) {
	drawn := r.style(bold(accentAttention)).Render(text)
	if r.colourless && i.bold {
		// Lipgloss underlines each code point apart, breaking a character joined of several.
		drawn = ansi.NewStyle().Bold().Underline(true).Styled(text)
	}
	r.cells.WriteString(drawn)
	r.at += ansi.StringWidth(text)
}

// inkedText is text and how it is inked.
type inkedText struct {
	ink  ink
	text string
}

func cellsOf(parts []inkedText) int {
	n := 0
	for _, p := range parts {
		n += ansi.StringWidth(p.text)
	}
	return n
}

// end draws parts at the row's right, where what is drawn leaves them room.
func (r *rowCells) end(parts ...inkedText) { r.endBy(r.width-edgeCells, parts...) }

// endBy is end, the last of parts ending before column.
func (r *rowCells) endBy(column int, parts ...inkedText) {
	from := column - cellsOf(parts)
	if from < r.at {
		return
	}
	r.to(from)
	for _, p := range parts {
		r.put(p.ink, p.text)
	}
}

func (r *rowCells) String() string {
	r.to(r.width)
	return cutCells(r.cells.String(), r.width, "")
}

// ageCells is the room every row keeps for its age, so a short one and a long one leave
// the cells before them the same.
const ageCells = 3

// ageRoom is the room of what a row ends in, and the gap before it, which one of a hundred
// days or more takes a cell of: it moves nothing else, on its row or any other.
func ageRoom(text string) int {
	cells := ansi.StringWidth(text)
	if cells == ageCells+1 {
		return ageCells + cellGap
	}
	return max(ageCells, cells) + cellGap
}

// dotCells is the room every row keeps at its far right for the dot of a session open in
// a terminal, and the cell before it.
const dotCells = 2

// rowLook is how a session's row is drawn: its mark, what inks its name and
// what else it says, and the word on its state, empty where a heading says it.
type rowLook struct {
	mark, word   inkedText
	name, detail ink
}

// lookOf is how s's row is drawn. byState is under a heading that says its
// state, so it says only what that doesn't: the name of the program it runs.
func (r sessionRows) lookOf(s Session, byState bool) rowLook {
	look := s.state().look()
	row := rowLook{mark: inkedText{look.ink, r.spun.glyphOf(s.state())}, name: look.nameInk, detail: plain(textMuted)}
	if !byState || s.state() == stateRunning {
		row.word = inkedText{look.ink, s.word()}
	}
	return row
}

// highlightedName is the name's on the row under the cursor, in the list and the cards'.
func highlightedName() ink { return bold(textOnSelection) }

// chosen is the look on the row under the cursor, whose tint is too near the quiet colours
// for a mark or a word to be read in them.
func (l rowLook) chosen() rowLook {
	l.name, l.detail = highlightedName(), plain(textTertiary)
	if !l.mark.ink.bold {
		l.mark.ink = l.detail
	}
	if !l.word.ink.bold {
		l.word.ink = l.detail
	}
	return l
}

// session draws a session's row as look has it, and as places has where it lives.
func (r *rowCells) session(item SessionItem, places placeKind, look rowLook) {
	s := item.Session
	if r.chosen {
		look = look.chosen()
	}
	if r.picking && !r.colourless && isSelected(r.picked, s.Name) {
		look.name = bold(accentPrimary)
	}
	name, detail := look.name, look.detail
	age, ageEnd := inkedText{detail, ageLabel(s, r.now)}, r.width-dotCells
	if s.killed() && !r.saysLeft() {
		age.text = strings.TrimSuffix(age.text, leftWord)
	}
	if isSelected(r.gone, s.Name) {
		ageEnd = r.width - edgeCells
		look.mark = inkedText{bold(stateDestructive), flashWarningGlyph}
		age, look.word = inkedText{plain(stateDestructive), goneBadge}, inkedText{}
	} else if s.NotAnswering && look.word.text != "" && r.saysUnanswered(look.word.text) {
		ageEnd = r.width - edgeCells
		age, look.word = look.word, inkedText{}
	}

	r.to(markColumn)
	r.put(look.mark.ink, look.mark.text)
	r.to(nameColumn)

	at := r.columnsFor(look, ageEnd-ageRoom(age.text))
	if at.place > 0 && at.placeEnd-at.place < leastFolderCells {
		at.nameEnd, at.place = at.placeEnd, 0
	}
	inName, inPlace := r.sought.marked(item)
	unsaid := places != folderMade && len(inPlace.at) > 0 && inPlace.cell == noCell
	switch {
	case at.place > 0:
	case places == folderMade:
		at = at.pastName(ansi.StringWidth(s.DisplayName()))
	case unsaid:
		at = at.withPlace()
	}
	r.putFound(at.nameEnd, name, s.DisplayName(), inName)
	if at.place > 0 {
		place := item.Place
		if places == projectAlone {
			place.Group = ""
		}
		r.to(at.place)
		switch {
		case unsaid:
			r.putAround(at.placeEnd, detail, inPlace)
		case places == folderMade:
			r.putFolder(at.placeEnd, detail, item.folder(), inPlace)
		default:
			r.putFound(at.placeEnd, detail, place.String(), inPlace.at)
		}
	}
	if at.word > 0 {
		r.to(at.word)
		r.putWithin(at.end, look.word.ink, look.word.text)
	}
	r.endBy(ageEnd, age)
	if s.Attached && !s.NotAnswering && ageEnd == r.width-dotCells {
		r.endBy(r.width, terminalDot(r.colourless))
	}
}

// saysLeft is whether the rows of those killed say that what they end in is left, which
// all of them do or none: wherever the name keeps enough beside the longest.
func (r *rowCells) saysLeft() bool {
	return r.width-dotCells-leftCells-cellGap-nameColumn >= leastCutName
}

// saysUnanswered is whether a row with no column for a state says word, that its session
// isn't answering, where an age would be: anywhere its name keeps enough beside that.
func (r *rowCells) saysUnanswered(word string) bool {
	return r.width+2*Hinset < wordWidth && r.width-edgeCells-ageRoom(word)-nameColumn >= leastCutName
}

// terminalDot marks a session that is open in a terminal.
func terminalDot(colourless bool) inkedText {
	if colourless {
		return inkedText{plain(statePositive), openLetter}
	}
	return inkedText{plain(statePositive), openDot}
}

// putAround draws what f is of, marked, cut to end before column with that in view.
func (r *rowCells) putAround(column int, i ink, f foundIn) {
	if room := column - r.at; room > 0 {
		r.putExcerpt(i, around(f.text, room, resolver.Span{From: f.at[0].From, To: f.at[len(f.at)-1].To}), f.at)
	}
}

// putFolder draws folder, marked where f is of it, cut to end before column from its
// left, since its end is what tells one checkout from another.
func (r *rowCells) putFolder(column int, i ink, folder string, f foundIn) {
	if f.cell != placeCell {
		f.at = nil
	}
	if room := column - r.at; room > 0 {
		r.putExcerpt(i, endingIn(folder, room), f.at)
	}
}

// rowColumns are where a row's cells start and end, zero for one it leaves out.
type rowColumns struct {
	nameEnd, place, placeEnd, word, end int
}

// withPlace is c, which has no room for where a session lives, with half its name's to say
// what it was found by.
func (c rowColumns) withPlace() rowColumns {
	c.place, c.placeEnd = (nameColumn+c.nameEnd+cellGap)/2, c.nameEnd
	c.nameEnd = c.place - cellGap
	return c
}

// leastFolderCells is the least of a folder worth showing.
const leastFolderCells = 6

// pastName is c, which has no room for where a session lives, with what a name of cells
// leaves of it to say that: the name never gives way.
func (c rowColumns) pastName(cells int) rowColumns {
	from := nameColumn + cells + cellGap
	if from+leastFolderCells <= c.nameEnd {
		c.nameEnd, c.place, c.placeEnd = from-cellGap, from, c.nameEnd
	}
	return c
}

// columnsFor is where a row drawn as look has its cells, all of them ending
// before end.
func (r *rowCells) columnsFor(look rowLook, end int) rowColumns {
	at := rowColumns{nameEnd: end, end: end}
	across := r.width + 2*Hinset
	placed := nameColumn + max(leastNameCells, r.width*38/100)
	switch {
	case look.word.text != "" && across >= wordWidth:
		at.word = r.width * 72 / 100
		at.place, at.placeEnd = placed, at.word-cellGap
	case across >= placeWidth:
		at.place, at.placeEnd = placed, end
	}
	for _, next := range []int{at.word, at.place} {
		if next > 0 {
			at.nameEnd = min(next-cellGap, end)
		}
	}
	return at
}

// leastHeadingCells is what a heading's name keeps however much it has to say after it.
const leastHeadingCells = 12

// heading draws h: its arrow in the column of a session's mark, so its name lines up
// with theirs.
func (r *rowCells) heading(h HeadingItem) {
	name, detail := h.name(), plain(textMuted)
	if r.chosen {
		detail = plain(textTertiary)
		if !name.ink.bold {
			name.ink = detail
		}
	}
	r.to(markColumn)
	r.put(name.ink, h.arrow()+" ")
	count, end := inkedText{detail, headingCount(h.sessions)}, r.width-edgeCells
	keep := r.at + min(ansi.StringWidth(name.text), leastHeadingCells) + ansi.StringWidth(count.text)
	said := append([]inkedText{count}, h.sayingWithin(end-keep, detail)...)
	r.putWithin(end-cellsOf(said), name.ink, name.text)
	for _, part := range said {
		r.put(part.ink, part.text)
	}
}

func (h HeadingItem) arrow() string {
	if h.folded {
		return foldedGlyph
	}
	return openGlyph
}

// name is what h says it is over. A group's is only drawn in capitals: it is told
// apart, and named anywhere else, as it is spelled.
func (h HeadingItem) name() inkedText {
	switch {
	case h.id.kind != lineGroup:
		look := h.state.look()
		return inkedText{look.headingInk, look.heading}
	case h.Group == "":
		return inkedText{plain(textMuted), strings.ToUpper(noGroup)}
	case h.hidden:
		return inkedText{plain(textMuted), strings.ToUpper(h.Group)}
	}
	return inkedText{bold(accentPrimary), strings.ToUpper(h.Group)}
}

// saying is what h says after its count, in ink: that its group is hidden, or what is
// folded into it.
func (h HeadingItem) saying(ink ink) []inkedText {
	if h.hidden {
		return []inkedText{{ink, "   " + hiddenLabel}}
	}
	return h.foldedStates(ink)
}

// sayingWithin is saying as far as room has the cells for it.
func (h HeadingItem) sayingWithin(room int, ink ink) []inkedText {
	said := h.saying(ink)
	if !h.hidden {
		return countsWithin(room, said)
	}
	if cellsOf(said) > room {
		return nil
	}
	return said
}

func headingCount(n int) string { return fmt.Sprintf("  %d", n) }

// foldedStates is how many of the sessions folded into h are asking and how many
// are waiting, each by its mark, in ink but for that, and a cell clear of h's count.
func (h HeadingItem) foldedStates(ink ink) []inkedText {
	if !h.folded {
		return nil
	}
	parts := stateCounts([stateCount]int{stateAsking: h.asking, stateWaiting: h.waiting}, ink)
	if len(parts) > 0 {
		parts[0].text = " " + parts[0].text
	}
	return parts
}

// cells is the room h takes past the mark's column.
func (h HeadingItem) cells() int {
	return nameColumn - markColumn + ansi.StringWidth(h.name().text+headingCount(h.sessions)) + cellsOf(h.saying(ink{}))
}

// stateCounts are the states counts holds any of, each by its mark, the rest in ink.
func stateCounts(counts [stateCount]int, ink ink) []inkedText {
	var parts []inkedText
	for state, n := range counts {
		if n > 0 {
			look := sessionState(state).look()
			parts = append(parts, inkedText{look.ink, "  " + look.glyph}, inkedText{ink, " " + strconv.Itoa(n)})
		}
	}
	return parts
}

// countsWithin is counts, less the last of them where they outgrow room.
func countsWithin(room int, counts []inkedText) []inkedText {
	for len(counts) > 0 && cellsOf(counts) > room {
		counts = counts[:len(counts)-2]
	}
	return counts
}

// below says how many sessions are out of view under the list's last lines.
func (r *rowCells) below(n int) {
	ink := plain(textMuted)
	if r.chosen {
		ink = plain(textTertiary)
	}
	r.end(inkedText{ink, belowNote(n)})
}

func belowNote(n int) string { return fmt.Sprintf("▼ %d more", n) }

func noteCells(n int) int { return ansi.StringWidth(belowNote(n)) }
