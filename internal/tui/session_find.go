package tui

import (
	"fmt"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Finding: / opens a box where the orders were, and the sessions whose label,
// name, folder, project or group has what is typed take the list's place, those asleep or
// of a hidden group among them (session_match.go).

// updateFilter takes a key while the box is open, but for those that hand the keys to
// what it found (browseMatches).
func (l sessionList) updateFilter(msg tea.Msg) (sessionList, tea.Cmd) {
	if pressed, ok := msg.(tea.KeyPressMsg); ok && key.Matches(pressed, l.keys.CancelWhileFiltering) {
		l.ResetFilter()
		return l, nil
	}
	was := l.query()
	var cmd tea.Cmd
	l.input, cmd = l.input.Update(msg)
	if l.query() != was {
		l.runFilter()
		l.offset = 0
	}
	return l, cmd
}

// typeInFindBox takes a key while the find box is open. Every one that types goes in it.
func (m Model) typeInFindBox(pressed tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if _, moves := moveOf(pressed); moves || key.Matches(pressed, m.sessionList.keys.AcceptWhileFiltering) {
		m.browseMatches()
		return m, nil
	}
	var cmd tea.Cmd
	if m.sessionList, cmd = m.sessionList.Update(pressed); !m.sessionList.SettingFilter() {
		m.forgetPictures()
	}
	return m, cmd
}

// browseMatches hands the keys from the find box to what it found, the highlight on the
// first of them, as the user saw them. With nothing typed, and with no match, it does
// nothing.
func (m *Model) browseMatches() {
	if !m.sessionList.searching() || m.sessionListNoMatches() {
		return
	}
	now := m.look().picture
	to, meant := now.first(), m.seen().first()
	m.sessionList.applyFilter()
	m.resting = time.Time{}
	if now.holds(meant) {
		to = meant
	} else {
		m.restKeys()
	}
	m.highlight(to)
}

// matchesNote is how many of the sessions are found, of how many there are.
func (l sessionList) matchesNote() string {
	return fmt.Sprintf("%d of %d", len(l.matches), len(l.all))
}

const (
	findPrompt = " / "
	findCursor = "█"
	// noteGap parts what is typed from how many it finds.
	noteGap = 2
	// leastFindCells is what the box keeps before the note gives way to it.
	leastFindCells = len(findPrompt) + 8
)

// findBox is the box and what is typed in it, in room cells: its end, where it
// outgrows them.
func (m Model) findBox(room int) string {
	input := m.sessionList.input
	room -= len(findPrompt)
	if input.Position() < len([]rune(input.Value())) {
		input.Prompt = ""
		input.SetStyles(m.filterStyles(input.Styles()))
		// The box draws its cursor in a cell past its width.
		input.SetWidth(max(min(room-1, ansi.StringWidth(input.Value())), 1))
		// The box scrolls only as its cursor is set, not as its width is.
		input.SetCursor(input.Position())
		return m.findPrompt() + cutCells(input.View(), max(room, 0), "")
	}
	th := m.themeState.active
	box := m.findPrompt() +
		headerStyle(th.AccentAttention, th, m.colourless).Render(endOf(input.Value(), room-ansi.StringWidth(findCursor))) +
		headerStyle(th.AccentAttention, th, m.colourless).Render(findCursor)
	return cutCells(box, len(findPrompt)+room, "")
}

// endOf is the end of text that fits cells, marked where it is cut and there is
// room to say so.
func endOf(text string, cells int) string {
	mark := "…"
	if ansi.StringWidth(text) <= cells {
		return text
	}
	if cells < 4 {
		mark = ""
	}
	for text != "" && ansi.StringWidth(mark+text) > cells {
		_, first := utf8.DecodeRuneInString(text)
		text = text[first:]
	}
	return mark + text
}

func (m Model) findPrompt() string {
	th := m.themeState.active
	return headerStyle(th.AccentAttention, th, m.colourless).Render(findPrompt)
}

// foundText is what an applied filter is for, no cursor on it, since the keys
// are the list's.
func (m Model) foundText(room int) string {
	th := m.themeState.active
	text := headerStyle(th.AccentAttention, th, m.colourless).Render(m.sessionList.FilterValue())
	return cutCells(m.findPrompt()+text, room, "…")
}

// finding reports whether what the header shows is what the list is found by.
func (m Model) finding() bool { return m.sessionList.FilterState() != list.Unfiltered }
