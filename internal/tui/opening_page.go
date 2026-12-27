package tui

import (
	"slices"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// settleOpening lands what the picker was opened with, once, when the sessions and
// the projects have both been read.
func (m *Model) settleOpening() {
	if m.openingSettled {
		return
	}
	if !m.sessionsLoaded || !m.projectsLoaded {
		return
	}
	m.openingSettled = true

	m.applyInitialFilter()
	m.applySearchLanding()
	m.applyInitialCursor()
	m.applyLeft()
}

// Build wires no initial filter alongside a search form, so exactly one of the
// two applies. A term-less form's box is focused from the start.
func (m *Model) applySearchLanding() {
	if m.searchForm && m.searchTerm != "" {
		m.landSessionFilter(m.searchTerm)
	}
}

func (m *Model) applyInitialFilter() {
	if m.initialFilter != "" {
		m.landSessionFilter(m.initialFilter)
	}
	m.initialFilter = ""
}

// landSessionFilter opens the picker on the sessions filtered to text: applied,
// the cursor on the first match, or still being typed where nothing matches.
// Once the user has begun, it gives way to a filter of theirs, and to a cursor
// on a row it would hide, where that row was on screen before the picker
// settled.
func (m *Model) landSessionFilter(text string) {
	l := &m.sessionList
	if m.begun && l.FilterState() != list.Unfiltered {
		return
	}
	was, held := *l, l.SelectedItem()
	l.filterTo(text, list.FilterApplied)
	switch at := l.find(idOf(held)); {
	case !m.begun || !m.sessionsSeen || held == nil:
		// Nobody has handed the keys to the list, which has nothing for them to act on.
		if m.sessionListNoMatches() {
			l.focusFilter()
		}
	case at >= 0:
		l.Select(at)
	default:
		*l = was
	}
}

// Runs after applyInitialFilter so the cursor moves on the post-filter
// visible set.
func (m *Model) applyInitialCursor() {
	if m.initialCursor != "" && !m.begun {
		m.moveSessionCursor(m.initialCursor)
	}
	m.initialCursor = ""
}

// applyLeft puts the highlight on the session this terminal has just left, unless the
// user has moved over rows, or begun to filter. It is nobody's choice, found or not,
// so the keys rest: an Enter typed as the picker came up was meant for the session it
// took the place of.
func (m *Model) applyLeft() {
	name := m.left
	m.left = ""
	filtering := m.sessionList.FilterState() != list.Unfiltered
	if name == "" || m.begun && (m.sessionsSeen || filtering) {
		return
	}
	m.moveSessionCursor(name)
	m.restKeys()
}

// applyLanding does what the picker was opened to, as its list is first drawn,
// returning what it starts: the kill key's prompt; the snooze key's snooze; or a
// signpost.
func (m *Model) applyLanding() tea.Cmd {
	if !m.landingPending() || !m.sessionsLoaded || !m.listReady() {
		return nil
	}
	cmd := tea.Batch(m.applyKillAsk(), m.applySnoozeAsk(), m.applySignpostAsk())
	if m.modal != modalNone {
		m.resting = time.Time{} // What is up names its session, and answers for it.
	}
	return cmd
}

// landingPending reports whether what the picker was opened to do is still to
// come.
func (m Model) landingPending() bool {
	return m.killAsk != "" || m.snoozeAsk.Session != "" || m.signpostAsk.Session != ""
}

// The asked session's row takes the cursor and the prompt opens. A session no
// longer listed is gone, and nothing is asked about it; nor is anything asked
// with nothing to kill it, or of one being killed.
func (m *Model) applyKillAsk() (cmd tea.Cmd) {
	name := m.killAsk
	m.killAsk = ""
	if m.askedKiller == nil {
		return nil
	}
	s, ok := m.landingRow(name)
	if !ok {
		return nil
	}
	if a := m.ending(name, killKey); a != nil {
		*m, cmd = m.sayEnding(a)
		return cmd
	}
	m.modal = modalKillConfirm
	m.pendingKill = s
	m.killFromInside = true
	return nil
}

// A signpost lands as the kill key's prompt does, holding to what the listing says of
// its session, and one gone meanwhile shows none.
func (m *Model) applySignpostAsk() tea.Cmd {
	ask := m.signpostAsk
	m.signpostAsk = Signpost{}
	s, ok := m.landingRow(ask.Session)
	if !ok {
		return nil
	}
	m.modal, m.signpost = modalSignpost, signpost{Signpost: ask, session: s}
	return m.reconcileSignpost()
}

// landingRow is the listed session name, whose row takes the cursor, for what
// the picker was opened to do to it: none for a session no longer listed, or with
// no list up.
func (m *Model) landingRow(name string) (Session, bool) {
	i := slices.IndexFunc(m.sessions, func(s Session) bool { return s.Name == name })
	if i < 0 || m.activePage != PageSessions {
		return Session{}, false
	}
	m.moveSessionCursor(name)
	return m.sessions[i], true
}
