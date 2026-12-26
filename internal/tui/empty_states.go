package tui

import (
	"errors"
	"io/fs"
	"strings"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
)

const emptySessionsMessage = "No sessions. n starts one."

const emptyProjectsGlyph = "▌ ▌ ▌"

const emptyProjectsMessage = "No projects yet"

const emptyProjectsHint = "Press n to start one here · x for sessions"

const projectsUnreadMessage = "Portal can't read projects.json"

const projectsMalformedMessage = "Portal can't make sense of projects.json"

const projectsMalformedHint = "Run portal doctor to see why · it's left alone until it's mended"

// projectsFault words why the projects could not be read. Neither a decoder's
// reason nor a path error's own text, which leads with the path, is sure to fit
// the page: doctor gives the first, and only the second's cause is said.
func projectsFault(err error) (message, hint string) {
	if errors.Is(err, project.ErrMalformed) {
		return projectsMalformedMessage, projectsMalformedHint
	}
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return projectsUnreadMessage, pathErr.Err.Error()
	}
	return projectsUnreadMessage, err.Error()
}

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

// hintRows is hint on one row where it fits, and otherwise a row for each of the
// parts a dot sets apart.
func hintRows(hint string, width int) []string {
	if ansi.StringWidth(hint) <= width {
		return []string{hint}
	}
	var rows []string
	for part := range strings.SplitSeq(hint, " · ") {
		rows = append(rows, wrappedLines(part, width)...)
	}
	return rows
}

// sessionListEmpty is whether there is no session to list at all. Those of
// hidden groups are there, though none of them shows.
func (m Model) sessionListEmpty() bool {
	return m.sessionList.FilterState() == list.Unfiltered && len(m.sessionList.all) == 0
}

func (m Model) projectListEmpty() bool {
	if m.projectList.FilterState() != list.Unfiltered {
		return false
	}
	return len(m.projectList.VisibleItems()) == 0
}

// emptyProjectsText is what a Projects page with no rows says in their place,
// ok false when it says nothing. The guidance is left out while a command is
// pending, when the user is being asked to pick a project; a fault never is.
func (m Model) emptyProjectsText() (message, hint string, ok bool) {
	switch {
	case !m.projectListEmpty():
		return "", "", false
	case m.projectsErr != nil:
		message, hint = projectsFault(m.projectsErr)
		return message, hint, true
	case m.commandPending:
		return "", "", false
	default:
		return emptyProjectsMessage, emptyProjectsHint, true
	}
}

// The body renders at the list body's own height, so the composed view height
// — and the one-row-per-delegate pagination invariant — is unchanged.
func (m Model) replaceListBodyWithEmptyState(listView string, listHeight int, glyph, message, hint string) string {
	bodyHeight := max(listHeight-1, 1)
	body := renderEmptyStateBody(glyph, message, hint, m.contentWidth(), bodyHeight, m.themeState.active, m.colourless)
	idx := strings.IndexByte(listView, '\n')
	if idx < 0 {
		return listView + "\n" + body
	}
	return listView[:idx+1] + body
}

var emptyFooterKeys = []string{"n", "x", "/", "?"}

func emptyFooterDescriptor(keymap []keymapEntry) []keymapEntry {
	byKey := make(map[string]keymapEntry, len(keymap))
	for _, e := range keymap {
		byKey[e.Key] = e
	}
	entries := make([]keymapEntry, 0, len(emptyFooterKeys))
	for _, k := range emptyFooterKeys {
		e, ok := byKey[k]
		if !ok {
			continue
		}
		// Force Core so the condensed footer includes n, which is help-only in
		// the standard footer; RightAligned survives so ? stays the anchor.
		e.Core = true
		entries = append(entries, e)
	}
	return entries
}

func renderEmptyProjectsFooter(width int, th theme.Theme, colourless bool) string {
	return renderCondensedFooter(emptyFooterDescriptor(projectsKeymap()), width, th, colourless)
}
