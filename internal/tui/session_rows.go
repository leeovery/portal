package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/theme"
)

// Where a row's cells start, from the list's left edge.
const (
	pickedColumn = 1
	markColumn   = 2
	nameColumn   = 4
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
	pickedGlyph = "●"
	goneBadge   = "session gone"
	foldedGlyph = "▸"
	openGlyph   = "▾"
	noGroup     = "no group"
)

// sessionRows draws the list's lines. A zero Theme draws them colourless.
type sessionRows struct {
	theme theme.Theme
	// colourless is the NO_COLOR carve-out: bold and glyphs alone tell anything.
	colourless bool
	// now is when ages are told as of.
	now time.Time
	// picked are the sessions marked to open together, and gone those a
	// pre-flight found gone, by name.
	picked, gone map[string]struct{}
	// stop is the sessions' last stop.
	stop Stop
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
	for i := v.from; i < v.to; i++ {
		line := lines[i]
		row := r.row(l.width, line.item >= 0 && line.item == l.cursor)
		switch line.lineKind {
		case lineSection:
			row.sectionHeading(line)
		case lineHidden:
			row.hiddenGroups(l.hidden)
		case lineSession:
			item := items[line.item].(SessionItem)
			byState := l.order == prefs.ModeByState && !l.searching()
			row.session(item, l.groupSaid(), rowLookOf(item.Session, byState))
		case lineGroup:
			row.group(items[line.item].(GroupItem))
		case lineAsleep:
			row.asleep(items[line.item].(AsleepItem))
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
	if chosen {
		row.put(bold(accentPrimary), selectorBar)
	}
	return row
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

// ageCells is the room every row keeps for its age, so a short one and a long
// one leave the cells before them the same.
const ageCells = 4

// rowLook is how a session's row is drawn: its mark, what inks its name and
// what else it says, and the word on its state, empty where a heading says it.
type rowLook struct {
	mark, word   inkedText
	name, detail ink
	// saysWord is that the word is said whatever the width, in place of where the
	// session lives where there isn't room for both.
	saysWord bool
}

// rowLookOf is how s's row is drawn. byState is under a heading that says its
// state, so it says only what that doesn't: the name of the program it runs, or
// what it was doing when a stop ended it.
func rowLookOf(s Session, byState bool) rowLook {
	look := s.state().look()
	row := rowLook{mark: inkedText{look.ink, look.glyph}, name: look.nameInk, detail: plain(textMuted)}
	until := s.wasDoing()
	switch {
	case byState && s.stopped() && until != stateAsleep:
		row.mark.ink, row.name = plain(textTertiary), until.look().nameInk
		row.word, row.saysWord = inkedText{until.look().ink, until.was()}, true
	case !byState || s.state() == stateRunning:
		row.word = inkedText{look.ink, s.word()}
	case s.Asleep:
		row.detail = plain(textSubtle)
	}
	return row
}

// chosen is the look on the row under the cursor.
func (l rowLook) chosen() rowLook {
	l.name, l.detail = bold(textPrimary), plain(textTertiary)
	if !l.word.ink.bold {
		l.word.ink = l.detail
	}
	return l
}

// session draws a session's row as look has it, without its group where groupSaid.
func (r *rowCells) session(item SessionItem, groupSaid bool, look rowLook) {
	s := item.Session
	if r.chosen {
		look = look.chosen()
	}
	name, detail := look.name, look.detail
	age := inkedText{detail, ageLabel(s, r.now)}
	if isSelected(r.gone, s.Name) {
		look.mark = inkedText{bold(stateDestructive), flashWarningGlyph}
		age, look.word, look.saysWord = inkedText{plain(stateDestructive), goneBadge}, inkedText{}, false
	}

	if isSelected(r.picked, s.Name) {
		r.to(pickedColumn)
		r.put(bold(accentPrimary), pickedGlyph)
	}
	r.to(markColumn)
	r.put(look.mark.ink, look.mark.text)
	r.to(nameColumn)

	at := r.columnsFor(look, r.width-edgeCells-max(ageCells, ansi.StringWidth(age.text))-cellGap)
	r.putWithin(at.nameEnd, name, s.DisplayName())
	if at.place > 0 {
		place := item.Place
		if groupSaid {
			place.Group = ""
		}
		r.to(at.place)
		r.putWithin(at.placeEnd, detail, place.String())
	}
	if at.word > 0 {
		r.to(at.word)
		r.putWithin(at.end, look.word.ink, look.word.text)
	}
	r.end(age)
}

// rowColumns are where a row's cells start and end, zero for one it leaves out.
type rowColumns struct {
	nameEnd, place, placeEnd, word, end int
}

// wasCells is the room the longest word on what a session was doing takes.
const wasCells = len("was finished")

// columnsFor is where a row drawn as look has its cells, all of them ending
// before end.
func (r *rowCells) columnsFor(look rowLook, end int) rowColumns {
	at := rowColumns{nameEnd: end, end: end}
	across := r.width + 2*Hinset
	placed := nameColumn + max(leastNameCells, r.width*38/100)
	switch beside := end - wasCells; {
	case look.word.text != "" && across >= wordWidth:
		at.word = r.width * 72 / 100
		at.place, at.placeEnd = placed, at.word-cellGap
	case look.saysWord && beside-cellGap-nameColumn >= leastCutName:
		at.word = min(placed, beside)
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

func (r *rowCells) sectionHeading(line listLine) {
	heading := line.section.heading(r.stop)
	r.to(markColumn)
	r.put(heading.ink, heading.text)
	r.put(plain(textMuted), headingCount(line.count))
}

func headingCount(n int) string { return fmt.Sprintf("  %d", n) }

// headingCells is the room a section's heading takes, a stop's said the longer
// of its two ways.
func (l listLine) headingCells() int {
	return ansi.StringWidth(l.section.heading(Stop{}).text + headingCount(l.count))
}

// leastGroupCells is what a group's name keeps however many states its counts
// have to say.
const leastGroupCells = 12

func (r *rowCells) group(item GroupItem) {
	glyph, name, nameInk := openGlyph, item.Group, bold(accentPrimary)
	if item.Folded {
		glyph = foldedGlyph
	}
	if name == "" {
		name, nameInk = noGroup, plain(textMuted)
	}
	r.to(markColumn)
	r.put(plain(textMuted), glyph+" ")
	counts := stateCounts(item.Counts)
	keep := r.at + min(ansi.StringWidth(name), leastGroupCells)
	counts = countsWithin(r.width-edgeCells-keep, counts)
	r.putWithin(r.width-edgeCells-cellsOf(counts), nameInk, name)
	r.end(counts...)
}

// countsWithin is counts, less the last of them where they outgrow room.
func countsWithin(room int, counts []inkedText) []inkedText {
	for len(counts) > 0 && cellsOf(counts) > room {
		counts = counts[:len(counts)-2]
	}
	return counts
}

// stateCounts are the states counts holds any of, each by its mark.
func stateCounts(counts [stateCount]int) []inkedText {
	var parts []inkedText
	for state, n := range counts {
		if n > 0 {
			look := sessionState(state).look()
			parts = append(parts, inkedText{look.ink, "  " + look.glyph}, inkedText{plain(textMuted), " " + strconv.Itoa(n)})
		}
	}
	return parts
}

func (r *rowCells) asleep(item AsleepItem) {
	text, glyph := plain(textSubtle), foldedGlyph
	if r.chosen {
		text = plain(textTertiary)
	}
	if item.Open {
		glyph = openGlyph
	}
	look := stateAsleep.look()
	r.to(markColumn)
	r.put(text, fmt.Sprintf("%s %d %s", look.glyph, item.Count, look.word))
	r.end(inkedText{text, glyph})
}

// hiddenGroups says which groups are left off the list, and the key of the card
// that puts them back.
func (r *rowCells) hiddenGroups(names []string) {
	what := "1 group hidden: "
	if len(names) != 1 {
		what = fmt.Sprintf("%d groups hidden: ", len(names))
	}
	hint := []inkedText{{bold(accentKey), "   " + groupsKey}, {plain(textSubtle), " groups"}}
	r.to(markColumn)
	r.putWithin(r.width-edgeCells-cellsOf(hint), plain(textSubtle), what+strings.Join(names, ", "))
	for _, p := range hint {
		r.put(p.ink, p.text)
	}
}

// below says how many sessions are out of view under the list's last lines.
func (r *rowCells) below(n int) { r.end(inkedText{plain(textSubtle), belowNote(n)}) }

func belowNote(n int) string { return fmt.Sprintf("▼ %d more", n) }

func noteCells(n int) int { return ansi.StringWidth(belowNote(n)) }
