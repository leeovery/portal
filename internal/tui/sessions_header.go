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
	return prefs.ModeByState
}

// sessionsHeader is the list's header row: the wordmark, then what the
// list shows, and how many sessions there are where there is room.
func (m Model) sessionsHeader() string {
	th, w := m.themeState.active, m.contentWidth()
	left := m.headerLead()
	room, note := w-lipgloss.Width(left), m.sessionsNote()
	if m.finding() && note != "" {
		if beside := room - noteGap - ansi.StringWidth(note); beside >= leastFindCells {
			room = beside
		} else {
			note = ""
		}
	}
	left += m.shownInHeader(room)
	return headerRow(left, headerStyle(th.TextMuted, th, m.colourless).Render(note), w, th, m.colourless)
}

// headerLead is the wordmark, and the gap after it.
func (m Model) headerLead() string {
	th := m.themeState.active
	wordmark := headerWordmark(m.contentWidth(), headerStyle(th.AccentPrimary, th, m.colourless).Bold(true), th, m.colourless)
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
		return m.ordersInHeader()
	case m.sessionList.SettingFilter():
		return m.findBox(room)
	case m.opensWindows():
		return cutCells(accent.Render(fmt.Sprintf(" Opening %d of %d…", m.burstDone, m.burstTotal)), room, "…")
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

// placedOrders are the orders the header names: all three, or where they don't fit the
// one in use alone, cut to the room there is.
func (m Model) placedOrders() []placedOrder {
	if !m.namesOrders() {
		return nil
	}
	start, end := Hinset+lipgloss.Width(m.headerLead()), Hinset+m.contentWidth()
	at := start
	var all, inUse []placedOrder
	for _, o := range orderNames {
		cells := lipgloss.Width(m.orderInHeader(o))
		all = append(all, placedOrder{o, at, at + cells})
		at += cells
		if o.order == m.sessionListMode {
			inUse = append(inUse, placedOrder{o, start, min(start+cells, max(start, end))})
		}
	}
	if at <= end {
		return all
	}
	return inUse
}

// ordersInHeader is the orders the header names, the one in use as a chip.
func (m Model) ordersInHeader() string {
	var drawn strings.Builder
	for _, o := range m.placedOrders() {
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

// sessionsNote is how many sessions run and how many are asleep, hidden ones
// included, or of the group shown alone: empty with none, and under the width that
// has room for it. While finding, it is how many are found.
func (m Model) sessionsNote() string {
	if m.sessionList.searching() {
		return m.sessionList.matchesNote()
	}
	running, asleep := 0, 0
	for _, row := range m.sessionList.all {
		switch {
		case m.alone.on && !m.alone.is(row.Place.Group):
		case row.Session.Asleep:
			asleep++
		default:
			running++
		}
	}
	w, _ := m.termDims()
	switch {
	case w < wordWidth, running+asleep == 0:
		return ""
	case running == 0:
		return fmt.Sprintf("%d asleep", asleep)
	}
	return fmt.Sprintf("%d running · %d asleep", running, asleep)
}

func (m Model) filterStyles(styles textinput.Styles) textinput.Styles {
	th := m.themeState.active
	styles.Focused.Text = headerStyle(th.TextPrimary, th, m.colourless).Bold(true)
	styles.Cursor.Blink = false
	styles.Cursor.Color = lipgloss.NoColor{}
	if !m.colourless {
		styles.Cursor.Color = th.AccentPrimary.Color()
	}
	return styles
}
