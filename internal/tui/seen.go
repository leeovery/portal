package tui

import (
	"slices"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// moveSettle is how long a key or a tap goes on meaning what it did on the list
// as it was before something other than the user changed it: it was on its way
// already.
const moveSettle = 300 * time.Millisecond

// look is what of a page's list bears on what a key or a tap means.
type look struct {
	picture
	page        page
	highlighted lineID
	resting     time.Time
	filter      string
	// read is whether the page's list has been, drawn whether that is on screen, and
	// covered whether a prompt, a panel or the preview is over it.
	read, drawn, covered bool
}

func (m Model) look() look {
	l := look{page: m.activePage, highlighted: idOf(m.highlighted()), resting: m.resting}
	switch m.activePage {
	case PageSessions:
		l.picture, l.filter, l.read = m.sessionList.picture(), m.sessionList.FilterValue(), m.listReady()
		l.top = m.firstListRow()
	case PageProjects:
		l.picture, l.filter, l.read = projectPicture(m.projectList), m.projectList.FilterValue(), m.projectsLoaded
		l.top = m.firstProjectRow()
	}
	l.drawn = l.read && m.modal == modalNone
	l.covered = m.modal != modalNone || m.themePanel.open || m.activePage == pagePreview
	return l
}

// noteChange notes what msg changed of the list as was had it. A change that is
// none of the user's doing leaves a picture of what it replaced; one that is
// leaves none, since what they do next is aimed at what it gave them.
func (m *Model) noteChange(was look, msg tea.Msg) {
	now, own := m.look(), usersOwn(msg)
	switch {
	case now.page != was.page:
		m.pictures = nil
	case own && (was.filter != now.filter || !slices.Equal(was.lines, now.lines)):
		m.pictures = nil
	case !own && was.drawn && !was.same(now.picture):
		replaced := was.picture
		replaced.at = m.clock()
		_, replaced.resized = msg.(tea.WindowSizeMsg)
		m.pictures = append(m.lately(), replaced)
	}
	m.noteHighlight(was, now, own)
}

// noteHighlight rests the keys where the highlight isn't on what the user last
// saw it on: moved by a change that is none of theirs, or while a prompt, a panel
// or the preview was over it, from when that closes. A move of theirs ends a rest,
// but for a step with a picture remembered, which has seen to it.
func (m *Model) noteHighlight(was, now look, own bool) {
	moved := was.highlighted != now.highlighted
	switch {
	case own && (was.filter != now.filter || moved && len(m.lately()) == 0 && was.resting.Equal(now.resting)):
		m.resting = time.Time{}
	case !own && was.drawn && moved:
		m.restKeys()
	}
	switch {
	case now.covered && !was.covered:
		m.coveredOn = nil
		if was.read {
			m.coveredOn = &was.highlighted
		}
	case was.covered && !now.covered && m.coveredOn != nil && *m.coveredOn != now.highlighted:
		m.restKeys()
	}
}

// forgetPictures has what comes next aimed at the list as it is now: the user has
// asked for another, though it is still on its way.
func (m *Model) forgetPictures() { m.pictures = nil }

// restKeys has the keys that act on the highlighted line do nothing for as long
// as one may have been meant for another.
func (m *Model) restKeys() { m.resting = m.clock().Add(moveSettle) }

// lately is the pictures replaced less than a moment ago, the oldest first.
func (m Model) lately() []picture {
	return replacedSince(m.clock().Add(-moveSettle), m.pictures)
}

// replacedSince is those of pictures replaced after at, the oldest first.
func replacedSince(at time.Time, pictures []picture) []picture {
	var since []picture
	for _, p := range pictures {
		if p.at.After(at) {
			since = append(since, p)
		}
	}
	return since
}

// highlighted is what the cursor of the page on screen is on, nil for none.
func (m Model) highlighted() list.Item {
	switch m.activePage {
	case PageSessions:
		return m.sessionList.SelectedItem()
	case PageProjects:
		return m.projectList.SelectedItem()
	}
	return nil
}

// highlight puts the cursor on the line id stands for, false when it is on none:
// folded away, hidden, filtered out or gone.
func (m *Model) highlight(id lineID) bool {
	items := m.sessionList.VisibleItems()
	if m.activePage == PageProjects {
		items = m.projectList.VisibleItems()
	}
	i := indexOf(id, items)
	switch {
	case i < 0:
		return false
	case m.activePage == PageProjects:
		m.projectList.Select(i)
	default:
		m.sessionList.Select(i)
	}
	return true
}

// chosenItem is what a key acts on: what is highlighted, or nothing while the
// keys rest.
func (m Model) chosenItem() list.Item {
	if m.clock().Before(m.resting) {
		return nil
	}
	return m.highlighted()
}

// seen is the list as the user saw it as they reached for a key or a row.
func (m Model) seen() picture {
	if lately := m.lately(); len(lately) > 0 {
		return lately[0]
	}
	return m.look().picture
}

// tapped is what a tap on the row y of the screen is meant for: what the user saw
// there as they reached for it. Once the screen has changed size, only a row that
// shows the same still can be told.
func (m Model) tapped(y int) lineID {
	seen, now, lately := m.seen().on(y), m.look().on(y), m.lately()
	resized := slices.ContainsFunc(lately, func(p picture) bool { return p.resized })
	moved := slices.ContainsFunc(lately, func(p picture) bool { return p.on(y) != now })
	if resized && moved {
		return lineID{}
	}
	return seen
}

// step moves the highlight to where by goes on the list as the user saw it. Where
// that is on no line now, and for a page, it goes by the list as it is now, and
// unless both agree the keys rest, being on their way to something else. It ends
// a rest only where nothing has changed lately.
func (m *Model) step(by move) {
	seen, now := m.seen(), m.look()
	from := now.highlighted
	to, meant := now.after(from, by), seen.after(from, by)
	nowhere := meant == from && by != pastSnoozed
	switch {
	case meant == to:
	case by.paged(), nowhere, !now.holds(meant):
		m.restKeys()
	default:
		to = meant
	}
	if len(m.lately()) == 0 {
		m.resting = time.Time{}
	}
	if by.paged() && m.activePage == PageSessions {
		m.sessionList.page(to, by)
		return
	}
	m.highlight(to)
}
