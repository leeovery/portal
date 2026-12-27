package tui

import (
	"context"
	"fmt"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
)

// Finding: / opens a box where the orders were, and the sessions whose label,
// name, folder, project or group has what is typed take the list's place, those asleep or
// of a hidden group among them (session_match.go).

// holds reports whether one of the texts the session is found by holds term.
func (i SessionItem) holds(term string) bool {
	s := i.Session
	return resolver.MatchesSearchTerm(i.Home, term, resolver.SearchSubject{Label: s.Label, Name: s.Name, Dir: s.Dir, Place: i.Place.String()})
}

// Finder finds sessions as the picker's box does, for a caller with no picker
// open. Home, Catalog, DirRunner and DirKey are what Deps' Home, ProjectStore,
// DirRunner and DirKey give the picker, and Within how long it asks the disk
// where the sessions live. Unread is that the labels or the projects couldn't be
// read, so any session may be one the term finds.
type Finder struct {
	Home      string
	Catalog   project.Catalog
	DirRunner resolver.CommandRunner
	DirKey    func(string) string
	Within    time.Duration
	Unread    bool
}

// Find is those of sessions that term finds, in the order they are in. settled is
// false where more may be told of them later. A folder still to answer stands as the
// picker has it until then, and its answer may add a session or take one of these
// away. A session that isn't answering, with nowhere recorded that it lives, may turn
// out to be found as well.
func (f Finder) Find(ctx context.Context, term string, sessions []Session) (found []Session, settled bool) {
	ctx, cancel := context.WithTimeout(ctx, f.Within)
	defer cancel()
	key := f.DirKey
	if key == nil {
		key = project.CanonicalDirKey
	}
	var at places
	cwds, _ := unasked(at.unplaced(sessions), nil)
	folders, _ := unasked(at.folders(sessions, f.Catalog), nil)
	projects, keys := asking(cwds, projectOf(f.DirRunner)), asking(folders, key)
	projects, keys = projects.until(ctx), keys.until(ctx)
	// A project found for a cwd is its own key.
	at.found, at.index = projects.said, project.NewIndexBy(f.Catalog, keyedBy(keys.said))
	settled = projects.left+keys.left == 0 && !f.Unread
	for _, s := range sessions {
		if (SessionItem{Session: s, Place: at.placeOf(s), Home: f.Home}).holds(term) {
			found = append(found, s)
		} else if s.NotAnswering && at.projectDir(s) == "" && s.Cwd == "" {
			settled = false
		}
	}
	return found, settled
}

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
	by, moves := moveOf(pressed)
	if moves || key.Matches(pressed, m.sessionList.keys.AcceptWhileFiltering) {
		m.browseMatches(moves && (by == lineUp || by == pageUp))
		return m, nil
	}
	var cmd tea.Cmd
	if m.sessionList, cmd = m.sessionList.Update(pressed); !m.sessionList.SettingFilter() {
		m.forgetPictures()
	}
	return m, cmd
}

// browseMatches hands the keys from the find box to what it found, the highlight on the
// first of them, or the last, as the user saw them. With no match it does nothing, and
// with nothing typed it only closes the box, as Esc does.
func (m *Model) browseMatches(fromLast bool) {
	l := &m.sessionList
	switch {
	case l.query() == "":
		l.ResetFilter()
		m.forgetPictures()
		return
	case m.sessionListNoMatches():
		return
	}
	now := m.look().picture
	to, meant := now.end(fromLast), m.seen().end(fromLast)
	l.applyFilter()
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
		headerStyle(th.AccentAttention, th, m.colourless).Bold(true).Render(endOf(input.Value(), room-ansi.StringWidth(findCursor))) +
		headerStyle(th.AccentAttention, th, m.colourless).Bold(true).Render(findCursor)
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
	return headerStyle(th.AccentAttention, th, m.colourless).Bold(true).Render(findPrompt)
}

// foundText is what an applied filter is for, no cursor on it, since the keys
// are the list's.
func (m Model) foundText(room int) string {
	th := m.themeState.active
	text := headerStyle(th.AccentAttention, th, m.colourless).Bold(true).Render(m.sessionList.FilterValue())
	return cutCells(m.findPrompt()+text, room, "…")
}

// finding reports whether what the header shows is what the list is found by.
func (m Model) finding() bool { return m.sessionList.FilterState() != list.Unfiltered }
