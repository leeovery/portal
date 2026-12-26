package tui

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/theme"
)

const (
	projectsSectionLabel = "Projects"
	sectionFilterHint    = "/ to filter"
)

func renderProjectsSectionHeader(count, width int, th theme.Theme, colourless bool) string {
	left := projectsLeftCluster(count, th, colourless)
	return renderSectionHeaderRow(left, width, th, colourless)
}

func renderSectionHeaderRow(left string, width int, th theme.Theme, colourless bool) string {
	hint := headerStyle(th.TextMuted, th, colourless).Render(sectionFilterHint)
	return renderRightAnchoredSectionRow(left, hint, width, th, colourless)
}

// Always exactly width cells, so section-header variants cannot drift in
// alignment or narrow degrade.
func renderRightAnchoredSectionRow(left, hint string, width int, th theme.Theme, colourless bool) string {
	w := headerWidthOrFallback(width)
	leftWidth := lipgloss.Width(left)
	hintWidth := lipgloss.Width(hint)

	if leftWidth >= w || leftWidth+1+hintWidth > w {
		return headerPadRight(left, leftWidth, w, th, colourless)
	}

	spacerWidth := w - leftWidth - hintWidth
	spacer := headerCanvasBg(th, colourless).Render(strings.Repeat(" ", spacerWidth))
	return lipgloss.JoinHorizontal(lipgloss.Top, left, spacer, hint)
}

func projectsLeftCluster(count int, th theme.Theme, colourless bool) string {
	label := headerStyle(th.StatePositive, th, colourless).Render(projectsSectionLabel)
	gap := headerCanvasBg(th, colourless).Render(" ")
	countRun := headerStyle(th.TextMuted, th, colourless).Render(strconv.Itoa(count))
	return lipgloss.JoinHorizontal(lipgloss.Top, label, gap, countRun)
}

// Shared with the live filter input so the two modes read identically.
const filterPromptPrefix = "/ "

// The FilterApplied frame: no cursor, signalling the list rather than the input
// is focused. The input-active frame belongs to bubbles/list's own FilterInput.
func renderFilterQueryHeader(query string, width int, th theme.Theme, colourless bool) string {
	w := headerWidthOrFallback(width)
	run := headerStyle(th.AccentAttention, th, colourless).Render(filterPromptPrefix + query)
	runWidth := lipgloss.Width(run)
	return headerPadRight(run, runWidth, w, th, colourless)
}

// A no-newline listView has no tail, so header is returned bare.
func replaceHeaderLine(listView, header string) string {
	idx := strings.IndexByte(listView, '\n')
	if idx < 0 {
		return header
	}
	return header + listView[idx:]
}
