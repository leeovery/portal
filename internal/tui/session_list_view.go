package tui

import (
	"github.com/leeovery/portal/internal/prefs"
)

// lineKind is what a line of the list is.
type lineKind int

const (
	lineBlank lineKind = iota
	lineSession
	lineGroup
	lineAsleep
	// lineSection is a section's heading, and lineHidden what is said of the groups
	// left off. The cursor rests on neither, nor on a blank.
	lineSection
	lineHidden
	// lineProject is a project's row, on the projects' own list.
	lineProject
)

type listLine struct {
	lineKind
	// item is the visible item the line draws, and id what that stands for: -1
	// and none for a line that draws no item.
	item int
	id   lineID
	// section is what a lineSection heads, and count how many sessions the line
	// stands for: those under a section's heading or folded into it, one for a
	// session's own.
	section section
	count   int
}

// lines is the whole list, a line an item with the headings and blanks between
// them. Every line is one row on screen.
func (l sessionList) lines() []listLine {
	items := l.VisibleItems()
	lines := make([]listLine, 0, len(items)+2*int(stateCount))
	byState := l.order == prefs.ModeByState && !l.searching()
	heading := -1
	for i, item := range items {
		line := listLine{item: i, id: idOf(item), count: 1}
		line.lineKind = line.id.kind
		switch item := item.(type) {
		case SessionItem:
			if !byState {
				break
			}
			in := sectionOf(item.Session, l.sinceStop)
			if heading < 0 || lines[heading].section != in {
				lines = appendBlank(lines)
				heading = len(lines)
				lines = append(lines, listLine{lineKind: lineSection, item: -1, section: in})
			}
			lines[heading].count++
		case GroupItem:
			lines = appendBlank(lines)
			line.count = foldedInto(item)
		case AsleepItem:
			line.count = item.Count
			if item.Open {
				line.count = 0
			}
		}
		lines = append(lines, line)
	}
	if len(l.hidden) > 0 && !l.searching() {
		lines = append(appendBlank(lines), listLine{lineKind: lineHidden, item: -1})
	}
	return lines
}

// foldedInto is how many sessions the group's heading stands for.
func foldedInto(g GroupItem) int {
	if !g.Folded {
		return 0
	}
	n := 0
	for _, count := range g.Counts {
		n += count
	}
	return n
}

// appendBlank parts lines from what follows them, where there are any.
func appendBlank(lines []listLine) []listLine {
	if len(lines) == 0 {
		return lines
	}
	return append(lines, listLine{item: -1})
}

// view is the lines in view, from from up to to, and what is said of those
// below: how many sessions they hold, on the line at note, a heading with room
// for it, or, with note -1, on a row of its own under them.
type view struct {
	from, to int
	below    int
	note     int
}

// noteFloor is the least height that keeps a row for the note of what's below.
const noteFloor = 3

func (l sessionList) view(lines []listLine) view {
	v := view{from: l.offset, to: min(l.offset+l.height, len(lines)), note: -1}
	v.below = sessionsIn(lines[v.to:])
	if v.below == 0 {
		return v
	}
	for i := v.from; i < v.to; i++ {
		if lines[i].lineKind == lineSection {
			v.note = i
		}
	}
	if v.note >= 0 && markColumn+lines[v.note].headingCells()+cellGap+noteCells(v.below)+edgeCells > l.width {
		v.note = -1
	}
	switch {
	case v.note >= 0:
	case l.height < noteFloor:
		v.below = 0
	default:
		v.to--
		v.below = sessionsIn(lines[v.to:])
	}
	return v
}

// rows is what the cursor can rest on of each line in view, nothing for a
// heading or a blank.
func (l sessionList) rows() []lineID {
	lines := l.lines()
	v := l.view(lines)
	rows := make([]lineID, 0, v.to-v.from)
	for _, line := range lines[v.from:v.to] {
		rows = append(rows, line.id)
	}
	return rows
}

func sessionsIn(lines []listLine) int {
	n := 0
	for _, line := range lines {
		if line.lineKind != lineSection {
			n += line.count
		}
	}
	return n
}

// scrollToCursor brings the cursor's line into view, moving the list no more
// than that takes. The first session under a heading brings its heading with it,
// and the last item what follows it.
func (l *sessionList) scrollToCursor() {
	lines := l.lines()
	l.offset = max(min(l.offset, len(lines)-l.height), 0)
	at := lineOf(lines, l.cursor)
	if at < 0 || l.height <= 0 {
		return
	}
	first := at
	if at > 0 && lines[at-1].lineKind == lineSection {
		first--
	}
	l.offset = min(l.offset, first)
	if last := lineOf(lines, len(l.VisibleItems())-1); at == last {
		l.offset = max(l.offset, min(len(lines)-l.height, first))
	}
	l.offset = max(l.offset, at-l.height+1)
	for l.view(lines).to <= at {
		l.offset++
	}
}

func lineOf(lines []listLine, item int) int {
	for i, line := range lines {
		if line.item == item && item >= 0 {
			return i
		}
	}
	return -1
}

// drift is how far the rows in view have moved down the list since it was, as
// most of them have: the few that changed places among them say nothing of the
// rest. A list at its top stays there, so what comes to its head is seen.
func (l sessionList) drift(was []listLine) int {
	if l.offset == 0 {
		return 0
	}
	now := map[lineID]int{}
	for i, line := range l.lines() {
		if line.item >= 0 {
			now[line.id] = i
		}
	}
	moved := map[int]int{}
	most := 0
	for i := l.offset; i < min(l.offset+l.height, len(was)); i++ {
		to, still := now[was[i].id]
		if was[i].item < 0 || !still {
			continue
		}
		by := to - i
		moved[by]++
		if moved[by] > moved[most] {
			most = by
		}
	}
	return most
}

// page moves the cursor a screenful in the direction given, the list with it,
// stopping at either end.
func (l *sessionList) page(direction int) {
	lines := l.lines()
	at := lineOf(lines, l.cursor)
	if at < 0 {
		return
	}
	l.away = lineID{}
	screenful := max(l.height-1, 1)
	for i := 1; i <= screenful; i++ {
		to := at + direction*i
		if to < 0 || to >= len(lines) {
			break
		}
		if lines[to].item >= 0 {
			l.cursor = lines[to].item
		}
	}
	l.offset += direction * screenful
	l.scrollToCursor()
}
