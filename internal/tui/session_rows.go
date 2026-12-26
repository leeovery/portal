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
	// cellGap parts a cut cell from the next, and edgeCells is what a row keeps
	// clear at its right.
	cellGap   = 2
	edgeCells = 1
)

// The least widths of the terminal at which a row says where its session lives,
// and gives its state a word.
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
	// terminal is the terminal's width, which decides what a row has room to
	// say.
	terminal int
	// now is when ages are told as of.
	now time.Time
	// picked are the sessions marked to open together, and gone those a
	// pre-flight found gone, by name.
	picked, gone map[string]struct{}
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
		row := r.row(l.width, line.item >= 0 && line.item == l.cursor && !l.SettingFilter())
		switch line.lineKind {
		case lineState:
			row.stateHeading(line)
		case lineHidden:
			row.hiddenGroups(l.hidden)
		case lineSession:
			row.session(items[line.item].(SessionItem), l.byGroup(), l.order != prefs.ModeByState || l.searching())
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
		r.put(i, ansi.Truncate(text, room, "…"))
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
	return ansi.Truncate(r.cells.String(), r.width, "")
}

// ageCells is the room every row keeps for its age, so a short one and a long
// one leave the cells before them the same.
const ageCells = 4

// session draws a session's row: underGroup leaves out the group its heading
// names, and worded says its state, which no heading does.
func (r *rowCells) session(item SessionItem, underGroup, worded bool) {
	s := item.Session
	look := s.state().look()
	mark, name, detail, word := inkedText{look.ink, look.glyph}, look.nameInk, plain(textMuted), look.ink
	if s.Asleep && !worded {
		detail = plain(textSubtle)
	}
	if r.chosen {
		name, detail = bold(textPrimary), plain(textTertiary)
		if !word.bold {
			word = detail
		}
	}
	age := inkedText{detail, ageLabel(s, r.now)}
	if isSelected(r.gone, s.Name) {
		mark = inkedText{bold(stateDestructive), flashWarningGlyph}
		age, worded = inkedText{plain(stateDestructive), goneBadge}, false
	}

	if isSelected(r.picked, s.Name) {
		r.to(pickedColumn)
		r.put(bold(accentPrimary), pickedGlyph)
	}
	r.to(markColumn)
	r.put(mark.ink, mark.text)
	r.to(nameColumn)

	edge := r.width - edgeCells - max(ageCells, ansi.StringWidth(age.text)) - cellGap
	wordColumn := r.width * 72 / 100
	worded = worded && r.terminal >= wordWidth
	detailEdge := edge
	if worded {
		detailEdge = wordColumn - cellGap
	}
	if r.terminal < placeWidth {
		r.putWithin(detailEdge, name, s.DisplayName())
	} else {
		placeColumn := nameColumn + max(leastNameCells, r.width*38/100)
		r.putWithin(min(placeColumn-cellGap, detailEdge), name, s.DisplayName())
		r.to(placeColumn)
		place := item.Place
		if underGroup {
			place.Group = ""
		}
		r.putWithin(detailEdge, detail, place.String())
	}
	if worded {
		r.to(wordColumn)
		r.putWithin(edge, word, look.word)
	}
	r.end(age)
}

func (r *rowCells) stateHeading(line listLine) {
	look := line.state.look()
	r.to(markColumn)
	r.put(look.headingInk, look.heading)
	r.put(plain(textMuted), fmt.Sprintf("  %d", line.count))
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
func (r *rowCells) below(n int) { r.end(inkedText{plain(textSubtle), fmt.Sprintf("▼ %d more", n)}) }
