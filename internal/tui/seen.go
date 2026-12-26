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
	// covered whether a prompt or a panel is over it. The preview over the whole
	// screen is no cover: it is the list with one line, the session it shows.
	read, drawn, covered bool
	prompt               modalState
}

func (m Model) look() look {
	l := look{page: m.activePage, highlighted: idOf(m.highlighted()), resting: m.resting}
	switch m.activePage {
	case PageSessions:
		l.picture, l.filter, l.read = m.sessionList.picture(), m.sessionList.FilterValue(), m.listReady()
		l.top, l.form = m.firstListRow(), m.previewForm()
		if l.form == previewWhole {
			_, h := m.termDims()
			l.shown, l.foot, l.footRow = l.highlighted, m.placedPreviewKeys(), h-1
		}
	case PageProjects:
		l.picture, l.filter, l.read = projectPicture(m.projectList), m.projectList.FilterValue(), m.projectsLoaded
		l.top = m.firstProjectRow()
	}
	l.edge = m.listEdge()
	l.drawn = l.read && m.modal == modalNone
	l.covered = m.modal != modalNone || m.themePanel.open
	l.prompt = m.modal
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
	case own && (was.filter != now.filter || was.form != now.form || !slices.Equal(was.lines, now.lines)):
		m.pictures = nil
	case !own && was.drawn && !was.same(now.picture):
		replaced := was.picture
		replaced.at = m.clock()
		_, replaced.resized = msg.(tea.WindowSizeMsg)
		m.pictures = append(m.lately(), replaced)
	}
	m.noteHighlight(was, now, own)
	if !own && now.cameUp(was) {
		m.unheard = m.clock().Add(moveSettle)
	}
}

// cameUp is whether a screen whose keys mean other things came up in place of
// was: the prompt of a session taken elsewhere, or the list as a preview over the
// whole of it went. The other prompts are the user's asking, the kill and snooze
// keys' among them, though it is the listing that opens those.
func (l look) cameUp(was look) bool {
	if l.prompt != modalNone {
		return l.prompt == modalTaken && was.prompt != modalTaken
	}
	return was.form == previewWhole && l.form != previewWhole
}

// noteHighlight rests the keys where the highlight isn't on what the user last
// saw it on: moved by a change that is none of theirs, or while a prompt or a panel
// was over it, from when that closes. A move of theirs ends a rest, but for a step
// with a picture remembered, which has seen to it.
func (m *Model) noteHighlight(was, now look, own bool) {
	moved := was.highlighted != now.highlighted
	switch {
	case own && (was.filter != now.filter || moved && len(m.lately()) == 0 && was.resting.Equal(now.resting)):
		m.resting = time.Time{}
	case !own && was.drawn && moved:
		m.restKeys()
	}
	switch {
	case now.prompt == modalTaken && was.prompt != modalTaken: // It names what is highlighted.
		m.coveredOn = &now.highlighted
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
	now := m.clock()
	var lately []picture
	for _, p := range m.pictures {
		if now.Sub(p.at) < moveSettle {
			lately = append(lately, p)
		}
	}
	return lately
}

// highlighted is what the keys act on: what the cursor of the page on screen is
// on, or the taken session a prompt or a watch is of, which may have no line; nil
// for none.
func (m Model) highlighted() list.Item {
	switch m.activePage {
	case PageSessions:
		if m.modal == modalTaken || m.watchesTaken() {
			return SessionItem{Session: m.takenSession}
		}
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

// tapped is what a tap at x, y is meant for: what the user saw there as they
// reached for it. Once the screen has changed size, only a place that shows the
// same still can be told.
func (m Model) tapped(x, y int) place {
	now, lately := m.look().picture, m.lately()
	resized := slices.ContainsFunc(lately, func(p picture) bool { return p.resized })
	moved := slices.ContainsFunc(lately, func(p picture) bool { return p.on(x, y) != now.on(x, y) })
	if resized && moved {
		return place{}
	}
	return m.seen().on(x, y)
}

// step moves the highlight to where by goes on the list as the user saw it. Where
// that is on no line now, and for a page, it goes by the list as it is now, and
// unless both agree the keys rest, being on their way to something else. It ends
// a rest only where nothing has changed lately.
func (m *Model) step(by move) {
	seen, now := m.seen(), m.look()
	from := now.highlighted
	if !now.holds(from) {
		// A taken session whose group is hidden is watched from no line.
		from = idOf(m.sessionList.SelectedItem())
	}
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
	if m.highlight(to) && to.kind == lineSession {
		m.watchedOff = to.key != m.takenSession.Name
	}
}
