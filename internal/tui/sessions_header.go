package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/prefs"
)

// headerGap parts the wordmark from what stands beside it.
const headerGap = 2

// namedOrder is an order and what the header calls it, the zero one being none.
type namedOrder struct {
	order prefs.SessionListMode
	name  string
}

// orderNames are the orders as the header names them, in the order s and Tab step
// through them.
var orderNames = [...]namedOrder{
	{prefs.ModeAll, "all"},
	{prefs.ModeByState, "by state"},
	{prefs.ModeByGroup, "by group"},
	{prefs.ModeMostRecent, "most recent"},
}

// nextOrder is the order s and Tab step to from order, and orderBefore the one
// Shift+Tab does.
func nextOrder(order prefs.SessionListMode) prefs.SessionListMode { return orderFrom(order, 1) }

func orderBefore(order prefs.SessionListMode) prefs.SessionListMode {
	return orderFrom(order, len(orderNames)-1)
}

func orderFrom(order prefs.SessionListMode, steps int) prefs.SessionListMode {
	for i, o := range orderNames {
		if o.order == order {
			return orderNames[(i+steps)%len(orderNames)].order
		}
	}
	return prefs.ModeAll
}

// sessionsHeader is the list's header row: the wordmark, then what the
// list shows, and how many sessions there are where there is room.
func (m Model) sessionsHeader() string {
	th, w := m.themeState.active, m.contentWidth()
	if h, ok := m.withCurrent(); ok {
		return headerRow(h.lead+h.shown, m.inHeader(h.note), w, th, m.colourless)
	}
	left := m.headerLead()
	room, note, hidden := w-lipgloss.Width(left), m.sessionsNote(), m.hiddenNote()
	switch beside := room - noteGap - cellsOf(note); {
	case m.finding() && len(note) > 0 && beside >= leastFindCells:
		room = beside
	case len(hidden) > 0:
		room -= 1 + cellsOf(hidden)
	case m.finding():
		note = nil
	}
	left += m.shownInHeader(room)
	beside := w - lipgloss.Width(left) - 1
	if len(hidden) > 0 && beside < cellsOf(note) {
		note = hidden
	}
	return headerRow(left, m.inHeader(note), w, th, m.colourless)
}

const (
	currentPrefix = "current: "
	// leastCurrentCells is what the name of the session the picker runs inside is cut to
	// before anything gives way to it that is of more use.
	leastCurrentCells = 8
)

// headerWithCurrent is what the header holds with the session the picker runs inside
// named in it: the wordmark, the orders named, and what stands at the right.
type headerWithCurrent struct {
	lead   string
	orders []placedOrder
	shown  string
	note   []inkedText
}

// withCurrent is the header naming the session the picker runs inside, ok false outside
// one and where there is no room. What gives way to that name, in turn: how many
// sessions there are, the wide wordmark, the end of the name, and the orders not in use.
func (m Model) withCurrent() (h headerWithCurrent, ok bool) {
	current := m.currentShown()
	if current == "" || m.finding() {
		return headerWithCurrent{}, false
	}
	w, hidden := m.contentWidth(), m.hiddenNote()
	wide, short := m.headerLeadIn(w), m.headerLeadIn(0)
	whole := len(currentPrefix) + ansi.StringWidth(current)
	least := len(currentPrefix) + min(leastCurrentCells, ansi.StringWidth(current))
	for _, try := range []struct {
		lead  string
		inUse bool
		note  []inkedText
		least int
	}{{wide, false, m.sessionsNote(), whole}, {wide, false, hidden, whole}, {short, false, hidden, whole}, {short, false, hidden, least}, {short, true, hidden, least}} {
		h = headerWithCurrent{lead: try.lead, orders: m.ordersFrom(lipgloss.Width(try.lead), try.inUse)}
		h.shown = m.drawnOrders(h.orders)
		if !m.namesOrders() {
			h.shown = m.shownInHeader(w)
		}
		gap := ""
		if len(try.note) > 0 {
			gap = spaces(noteGap)
		}
		room := w - lipgloss.Width(h.lead) - lipgloss.Width(h.shown) - 1 - cellsOf(try.note) - len(gap)
		if room >= try.least {
			h.note = append([]inkedText{{plain(textMuted), cutCells(currentPrefix+current, room, "…") + gap}}, try.note...)
			return h, true
		}
	}
	return headerWithCurrent{}, false
}

// currentShown is what the session the picker runs inside is called, empty outside one
// and until the sessions have been read.
func (m Model) currentShown() string {
	if m.currentSession == "" || !m.listReady() {
		return ""
	}
	for _, s := range m.sessions {
		if s.Name == m.currentSession {
			return s.DisplayName()
		}
	}
	return m.currentSession
}

// inHeader draws parts on the header's row.
func (m Model) inHeader(parts []inkedText) string {
	th := m.themeState.active
	var drawn strings.Builder
	for _, p := range parts {
		drawn.WriteString(headerStyle(p.ink.token(th), th, m.colourless).Bold(p.ink.bold).Render(p.text))
	}
	return drawn.String()
}

// headerLead is the wordmark, and the gap after it. With no room beside it for how many
// sessions are hidden, it is the wordmark's short form.
func (m Model) headerLead() string {
	room := m.contentWidth()
	if hidden := m.hiddenNote(); len(hidden) > 0 {
		room -= headerGap + 1 + cellsOf(hidden)
	}
	return m.headerLeadIn(room)
}

// headerLeadIn is the wordmark that room has the cells for, and the gap after it.
func (m Model) headerLeadIn(room int) string {
	th := m.themeState.active
	wordmark := headerWordmark(room, headerStyle(th.AccentPrimary, th, m.colourless).Bold(true), th, m.colourless)
	return wordmark + headerCanvasBg(th, m.colourless).Render(spaces(headerGap))
}

// namesOrders is whether the header names the orders, and nothing in their place.
func (m Model) namesOrders() bool {
	return !m.finding() && !m.multiSelectMode && !m.opensWindows()
}

// opensWindows is whether the header says how many windows have opened.
func (m Model) opensWindows() bool { return m.burstPending && m.burstTotal > 0 }

// shownInHeader says what the list shows, in room cells: how many are picked,
// what is filtered for, or the order it is in.
func (m Model) shownInHeader(room int) string {
	th := m.themeState.active
	accent := headerStyle(th.AccentPrimary, th, m.colourless).Bold(true)
	switch {
	case m.namesOrders():
		return m.drawnOrders(m.placedOrders())
	case m.sessionList.SettingFilter():
		return m.findBox(room)
	case m.opensWindows():
		return cutCells(accent.Render(fmt.Sprintf(" Opening %d/%d…", m.burstDone, m.burstTotal)), room, "…")
	case m.multiSelectMode:
		return cutCells(accent.Render(" "+m.pickedNote()), room, "…")
	}
	return m.foundText(room)
}

// pickedNote is how many sessions are marked, and how many of those the list has no
// row for, since Enter opens them all the same.
func (m Model) pickedNote() string {
	missing := 0
	for name := range m.selectedSessions {
		if indexOf(lineID{lineSession, name}, m.sessionList.VisibleItems()) < 0 {
			missing++
		}
	}
	note := fmt.Sprintf("%d selected", len(m.selectedSessions))
	if missing > 0 {
		note += fmt.Sprintf(", %d not shown", missing)
	}
	return note
}

// placedOrder is an order where the header names it, its chip's ends included, from
// from up to to.
type placedOrder struct {
	namedOrder
	from, to int
}

// placedOrders are the orders the header names: every one, or where they don't fit
// beside how many sessions are hidden the one in use alone, or none. With none hidden the
// one in use is cut to the room there is.
func (m Model) placedOrders() []placedOrder {
	if !m.namesOrders() {
		return nil
	}
	if h, ok := m.withCurrent(); ok {
		return h.orders
	}
	lead, end := lipgloss.Width(m.headerLead()), Hinset+m.contentWidth()
	hidden := m.hiddenNote()
	if len(hidden) > 0 {
		end -= 1 + cellsOf(hidden)
	}
	if all := m.ordersFrom(lead, false); all[len(all)-1].to <= end {
		return all
	}
	inUse := m.ordersFrom(lead, true)
	if len(hidden) > 0 && inUse[0].to > end {
		return nil
	}
	inUse[0].to = min(inUse[0].to, max(inUse[0].from, end))
	return inUse
}

// ordersFrom is where the header names the orders after a lead so many cells wide: every
// one, or the one in use alone.
func (m Model) ordersFrom(lead int, inUse bool) []placedOrder {
	at := Hinset + lead
	var placed []placedOrder
	for _, o := range orderNames {
		if inUse && o.order != m.sessionListMode {
			continue
		}
		cells := lipgloss.Width(m.orderInHeader(o))
		placed = append(placed, placedOrder{o, at, at + cells})
		at += cells
	}
	return placed
}

// drawnOrders is orders as the header names them, the one in use as a chip.
func (m Model) drawnOrders(orders []placedOrder) string {
	var drawn strings.Builder
	for _, o := range orders {
		drawn.WriteString(cutCells(m.orderInHeader(o.namedOrder), o.to-o.from, ""))
	}
	return drawn.String()
}

// Without colour the order in use is told by its brackets, in the cells the
// chip's own ends take.
func (m Model) orderInHeader(o namedOrder) string {
	th := m.themeState.active
	switch {
	case o.order != m.sessionListMode:
		return headerStyle(th.TextMuted, th, m.colourless).Render(" " + o.name + " ")
	case m.colourless:
		return lipgloss.NewStyle().Bold(true).Render("[" + o.name + "]")
	}
	return rowTokenStyle(lipgloss.NewStyle().Bold(true), th.TextOnSelection, th, true, false).Render(" " + o.name + " ")
}

// sessionsNote is how many sessions run and how many are asleep, or of the group shown
// alone, and how many are hidden: empty with none, and those hidden alone under the
// width that has room for the rest. While finding, it is how many are found, those
// hidden among them.
func (m Model) sessionsNote() []inkedText {
	if m.sessionList.searching() {
		return []inkedText{{plain(textMuted), m.sessionList.matchesNote()}}
	}
	hidden := m.hiddenNote()
	running, asleep := 0, 0
	for _, row := range m.sessionList.all {
		switch {
		case m.alone.on && !m.alone.is(row.Place.Group), !m.alone.on && m.sessionList.hides(row):
		case row.Session.Asleep:
			asleep++
		default:
			running++
		}
	}
	var counts []string
	if running > 0 {
		counts = append(counts, fmt.Sprintf("%d running", running))
	}
	if asleep > 0 || running > 0 {
		counts = append(counts, fmt.Sprintf("%d asleep", asleep))
	}
	if w, _ := m.termDims(); w < wordWidth || len(counts) == 0 {
		return hidden
	}
	if len(hidden) > 0 {
		counts = append(counts, "")
	}
	return append([]inkedText{{plain(textMuted), strings.Join(counts, " · ")}}, hidden...)
}

// hiddenNote is how many sessions the groups hidden leave off the list, empty for none
// and where that isn't so: with one group shown alone, or matches in the list's place.
func (m Model) hiddenNote() []inkedText {
	if m.alone.on || m.sessionList.searching() {
		return nil
	}
	n := 0
	for _, row := range m.sessionList.all {
		if m.sessionList.hides(row) {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	return []inkedText{{bold(accentAttention), fmt.Sprintf("%d hidden", n)}}
}

func (m Model) filterStyles(styles textinput.Styles) textinput.Styles {
	th := m.themeState.active
	styles.Focused.Text = headerStyle(th.AccentAttention, th, m.colourless)
	styles.Cursor.Blink = false
	styles.Cursor.Color = lipgloss.NoColor{}
	if !m.colourless {
		styles.Cursor.Color = th.AccentAttention.Color()
	}
	return styles
}
