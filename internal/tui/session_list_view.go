package tui

// lineKind is what a line of the list is.
type lineKind int

const (
	lineBlank lineKind = iota
	lineSession
	// lineKilled is the heading of those killed, and lineKilledSession one of them.
	lineKilled
	lineKilledSession
	// lineGroup is a group's heading, and lineState a state's.
	lineGroup
	lineState
	// lineHidden is what is said of the groups left off. The cursor doesn't rest on it,
	// nor on a blank.
	lineHidden
)

func (k lineKind) heading() bool { return k == lineGroup || k == lineState || k == lineKilled }

// session is whether a line of the kind is a session's, a killed one's among them.
func (k lineKind) session() bool { return k == lineSession || k == lineKilledSession }

func (k lineKind) killed() bool { return k == lineKilled || k == lineKilledSession }

type listLine struct {
	lineKind
	// item is the visible item the line draws, and id what that stands for: -1
	// and none for a line that draws no item.
	item int
	id   lineID
	// count is how many sessions the line stands for: those folded into a heading,
	// one for a session's own.
	count int
}

// lines is the whole list, a line an item with a blank before each heading but the
// first line, and what is said of the groups left off after every group. Every line is one
// row on screen.
func (l sessionList) lines() []listLine {
	items := l.VisibleItems()
	lines := make([]listLine, 0, len(items)+2*int(stateCount))
	for i, item := range items {
		line := listLine{item: i, id: idOf(item), count: 1}
		line.lineKind = line.id.kind
		if line.id == killedLine {
			lines = l.appendHidden(lines)
		}
		if heading, ok := item.(HeadingItem); ok {
			lines = appendBlank(lines)
			line.count = heading.away()
		}
		lines = append(lines, line)
	}
	if len(l.killed) == 0 {
		lines = l.appendHidden(lines)
	}
	return lines
}

func (l sessionList) appendHidden(lines []listLine) []listLine {
	if len(l.hidden) == 0 || l.alone.on || l.searching() {
		return lines
	}
	return append(appendBlank(lines), listLine{lineKind: lineHidden, item: -1})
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
		if lines[i].heading() {
			v.note = i
		}
	}
	if v.note >= 0 {
		heading := l.VisibleItems()[lines[v.note].item].(HeadingItem)
		if markColumn+heading.cells()+cellGap+noteCells(v.below)+edgeCells > l.width {
			v.note = -1
		}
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

// picture is the list as it is drawn, but for where on the screen that is.
func (l sessionList) picture() picture {
	lines := l.lines()
	v := l.view(lines)
	p := picture{lines: make([]lineID, len(lines)), from: v.from, to: v.to, screenful: l.screenful()}
	items := l.VisibleItems()
	for i, line := range lines {
		p.lines[i] = line.id
		if line.lineKind != lineSession {
			continue
		}
		if s := items[line.item].(SessionItem).Session; s.Asleep {
			p.asleep = append(p.asleep, s.Name)
		}
	}
	return p
}

func (l sessionList) screenful() int { return max(l.height-1, 1) }

func sessionsIn(lines []listLine) int {
	n := 0
	for _, line := range lines {
		n += line.count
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
	if at > 0 && lines[at-1].heading() {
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

// page puts the cursor on to, a page from where it was, and scrolls the list as
// far.
func (l *sessionList) page(to lineID, by move) {
	scroll := l.screenful()
	if by == pageUp {
		scroll = -scroll
	}
	l.offset += scroll
	l.Select(max(indexOf(to, l.VisibleItems()), 0))
}
