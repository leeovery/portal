package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/prefs"
)

// headerGap parts the wordmark from what stands beside it.
const headerGap = 2

// orderNames are the orders as the header names them, in the order s steps
// through them.
var orderNames = [...]struct {
	order prefs.SessionListMode
	name  string
}{
	{prefs.ModeByState, "by state"},
	{prefs.ModeByGroup, "by group"},
	{prefs.ModeMostRecent, "most recent"},
}

// nextOrder is the order s steps to from order.
func nextOrder(order prefs.SessionListMode) prefs.SessionListMode {
	for i, o := range orderNames {
		if o.order == order {
			return orderNames[(i+1)%len(orderNames)].order
		}
	}
	return prefs.ModeByState
}

// sessionsHeader is the sessions page's header row: the wordmark, then what the
// list shows, and how many sessions there are where there is room.
func (m Model) sessionsHeader() string {
	th, w := m.themeState.active, m.contentWidth()
	wordmark := headerWordmark(w, headerStyle(th.AccentPrimary, th, m.colourless).Bold(true), th, m.colourless)
	left := wordmark + headerCanvasBg(th, m.colourless).Render(spaces(headerGap))
	left += m.shownInHeader(w - lipgloss.Width(left))
	note := headerStyle(th.TextMuted, th, m.colourless).Render(m.sessionsNote())
	return renderRightAnchoredSectionRow(left, note, w, th, m.colourless)
}

// shownInHeader says what the list shows, in room cells: how many are picked,
// what is filtered for, or the order it is in.
func (m Model) shownInHeader(room int) string {
	th := m.themeState.active
	accent := headerStyle(th.AccentPrimary, th, m.colourless).Bold(true)
	switch {
	case m.sessionList.SettingFilter():
		return m.filterBox(room)
	case m.burstPending && m.burstTotal > 0:
		return ansi.Truncate(accent.Render(fmt.Sprintf(" Opening %d of %d…", m.burstDone, m.burstTotal)), room, "…")
	case m.multiSelectMode:
		return ansi.Truncate(accent.Render(fmt.Sprintf(" %d selected", len(m.selectedSessions))), room, "…")
	case m.sessionList.FilterState() == list.FilterApplied:
		return m.filterText(room)
	}
	return m.ordersInHeader(room)
}

// ordersInHeader is the three orders, the one in use as a chip, which stands
// alone where the three don't fit.
func (m Model) ordersInHeader(room int) string {
	var all, inUse strings.Builder
	for _, o := range orderNames {
		drawn := m.orderInHeader(o.name, o.order == m.sessionListMode)
		all.WriteString(drawn)
		if o.order == m.sessionListMode {
			inUse.WriteString(drawn)
		}
	}
	if lipgloss.Width(all.String()) <= room {
		return all.String()
	}
	return ansi.Truncate(inUse.String(), room, "")
}

// Without colour the order in use is told by its brackets, in the cells the
// chip's own ends take.
func (m Model) orderInHeader(name string, inUse bool) string {
	th := m.themeState.active
	switch {
	case !inUse:
		return headerStyle(th.TextMuted, th, m.colourless).Render(" " + name + " ")
	case m.colourless:
		return lipgloss.NewStyle().Bold(true).Render("[" + name + "]")
	}
	return rowTokenStyle(lipgloss.NewStyle().Bold(true), th.TextOnSelection, th, true, false).Render(" " + name + " ")
}

// sessionsNote is how many sessions run and how many are asleep, hidden ones
// included: empty with none, and under the width that has room for it.
func (m Model) sessionsNote() string {
	w, _ := m.termDims()
	rows := m.filteredSessions()
	if w < wordWidth || len(rows) == 0 {
		return ""
	}
	asleep := 0
	for _, s := range rows {
		if s.Asleep {
			asleep++
		}
	}
	return fmt.Sprintf("%d running · %d asleep", len(rows)-asleep, asleep)
}

// filterBox is the filter's box while it is typed in, scrolled to its cursor
// where the text outgrows it.
func (m Model) filterBox(room int) string {
	input := m.sessionList.input
	input.Prompt = filterPromptPrefix
	input.SetStyles(m.filterStyles(input.Styles()))
	// The box draws its cursor in a cell past its width.
	input.SetWidth(max(min(room-len(filterPromptPrefix)-1, max(ansi.StringWidth(input.Value()), 1)), 1))
	// The box scrolls only as its cursor is set, not as its width is.
	input.SetCursor(input.Position())
	return ansi.Truncate(input.View(), room, "")
}

// filterText is what an applied filter is for, no cursor on it, since the keys
// are the list's.
func (m Model) filterText(room int) string {
	th := m.themeState.active
	prompt := headerStyle(th.AccentKey, th, m.colourless).Bold(true).Render(filterPromptPrefix)
	text := headerStyle(th.TextPrimary, th, m.colourless).Bold(true).Render(m.sessionList.FilterValue())
	return ansi.Truncate(prompt+text, room, "…")
}

func (m Model) filterStyles(styles textinput.Styles) textinput.Styles {
	th := m.themeState.active
	styles.Focused.Prompt = headerStyle(th.AccentKey, th, m.colourless).Bold(true)
	styles.Focused.Text = headerStyle(th.TextPrimary, th, m.colourless).Bold(true)
	styles.Cursor.Blink = false
	styles.Cursor.Color = lipgloss.NoColor{}
	if !m.colourless {
		styles.Cursor.Color = th.AccentPrimary.Color()
	}
	return styles
}
