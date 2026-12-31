package tui

import (
	"strings"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

const (
	emptySessionsGlyph     = "▌ ▌ ▌"
	emptySessionsMessage   = "No sessions yet"
	noOtherSessionsMessage = "No other sessions"
)

// emptyMessageRows is the most rows a message with a query in it takes.
const emptyMessageRows = 3

// renderEmptyStateBody centres what stands in a list's place, its message and
// hint wrapped to the list's width and the glyph over them left out where they
// are all it has the height for.
func renderEmptyStateBody(glyph, message, hint string, width, height int, th theme.Theme, colourless bool) string {
	w := headerWidthOrFallback(width)
	bold, muted := headerStyle(th.TextPrimary, th, colourless).Bold(true), headerStyle(th.TextMuted, th, colourless)
	var rows []string
	for _, row := range capRows(wrappedRows(message, w), w, emptyMessageRows, "…") {
		rows = append(rows, bold.Render(row))
	}
	for _, row := range hintRows(hint, w) {
		rows = append(rows, muted.Render(row))
	}
	if over := []string{headerStyle(th.TextFaint, th, colourless).Render(glyph), ""}; len(over)+len(rows) <= height {
		rows = append(over, rows...)
	}
	return lipgloss.Place(
		w, height,
		lipgloss.Center, lipgloss.Center,
		lipgloss.JoinVertical(lipgloss.Center, rows[:max(min(len(rows), height), 0)]...),
		lipgloss.WithWhitespaceStyle(headerCanvasBg(th, colourless)),
	)
}

// hintRows is hint, none where it is empty, on one row where it fits, and otherwise a row for each of the
// parts a dot sets apart.
func hintRows(hint string, width int) []string {
	if hint == "" {
		return nil
	}
	if ansi.StringWidth(hint) <= width {
		return []string{hint}
	}
	var rows []string
	for part := range strings.SplitSeq(hint, " · ") {
		rows = append(rows, wrappedLines(part, width)...)
	}
	return rows
}

// sessionListEmpty is whether there is no session to list at all, killed ones among
// them. Those of hidden groups are there, whether or not any of them shows.
func (m Model) sessionListEmpty() bool {
	return m.sessionList.FilterState() == list.Unfiltered && m.sessionList.empty()
}
