package tui

import (
	"slices"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

func (m *Model) evaluateDefaultPage() {
	if m.defaultPageEvaluated {
		return
	}
	if m.commandPending {
		if !m.projectsLoaded {
			return
		}
	} else if !m.sessionsLoaded || !m.projectsLoaded {
		return
	}
	m.defaultPageEvaluated = true
	opening := m.openingPage()
	if !m.begun {
		m.activePage = opening
	}

	m.applyInitialFilter(opening)
	m.applySearchLanding()
	m.applyInitialCursor()
}

func (m Model) openingPage() page {
	switch {
	case m.commandPending:
		return PageProjects
	// A search is session-domain by declaration: a term matching nothing, and a
	// machine with no live sessions, still land on Sessions.
	case m.searchForm || len(m.sessionList.all) > 0:
		return PageSessions
	default:
		return PageProjects
	}
}

// Build wires no initial filter alongside a search form, so exactly one of the
// two applies. A term-less form's box is focused from the start.
func (m *Model) applySearchLanding() {
	if m.searchForm && m.searchTerm != "" {
		m.landSessionFilter(m.searchTerm)
	}
}

func (m *Model) applyInitialFilter(opening page) {
	if m.initialFilter == "" {
		return
	}
	if opening == PageProjects {
		m.landProjectFilter(m.initialFilter)
	} else {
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
		l.focusUnmatched()
	case at >= 0:
		l.Select(at)
	default:
		*l = was
	}
}

// landProjectFilter is landSessionFilter for the projects.
func (m *Model) landProjectFilter(text string) {
	l := &m.projectList
	if m.begun && l.FilterState() != list.Unfiltered {
		return
	}
	held, row := l.SelectedItem(), l.Index()
	filterList(l, text, list.FilterApplied)
	switch at := indexOf(idOf(held), l.VisibleItems()); {
	case !m.begun || !m.projectsSeen || held == nil:
		focusUnmatchedFilter(l)
	case at >= 0:
		l.Select(at)
	default:
		l.ResetFilter()
		syncPagination(l)
		l.Select(row)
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

// applyLanding does what the picker was opened to, as the first listing lands,
// returning what it starts: the kill key's prompt; the snooze key's snooze; or a
// taken session's modal, and its watch.
func (m *Model) applyLanding() tea.Cmd {
	m.applyKillAsk()
	return tea.Batch(m.applySnoozeAsk(), m.applyTakenAsk())
}

// landingPending reports whether what the picker was opened to do waits for the
// first listing.
func (m Model) landingPending() bool {
	return m.killAsk != "" || m.snoozeAsk != "" || m.takenAsk.Session != ""
}

// Runs as the first listing lands, not once the page is decided, so no key
// waits on the projects: the asked session's row takes the cursor and the
// prompt opens at once. A session no longer listed is gone, and nothing is
// asked about it; nor is anything asked with nothing to kill it.
func (m *Model) applyKillAsk() {
	name := m.killAsk
	m.killAsk = ""
	if m.askedKiller == nil {
		return
	}
	if s, ok := m.landingRow(name); ok {
		m.modal = modalKillConfirm
		m.pendingKill = s
		m.killFromInside = true
	}
}

// The taken modal lands as the kill key's prompt does, and a session gone
// meanwhile shows none. One that lands starts the watch of its session.
func (m *Model) applyTakenAsk() tea.Cmd {
	ask := m.takenAsk
	m.takenAsk = Taken{}
	s, ok := m.landingRow(ask.Session)
	if !ok {
		return nil
	}
	m.modal = modalTaken
	m.takenSession, m.takenBy, m.takenEnded = s, ask.By, m.initialTakenEnded
	return m.startTakenWatch()
}

// landingRow is the listed session name, whose row takes the cursor, for what
// the picker was opened to do to it as the first listing lands: none for a
// session no longer listed, or off the sessions page.
func (m *Model) landingRow(name string) (Session, bool) {
	i := slices.IndexFunc(m.sessions, func(s Session) bool { return s.Name == name })
	if i < 0 || m.activePage != PageSessions {
		return Session{}, false
	}
	m.moveSessionCursor(name)
	return m.sessions[i], true
}
