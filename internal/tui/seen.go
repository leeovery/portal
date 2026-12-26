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

// look is what of a page's list bears on what a key or a tap means. Under the
// preview it is the sessions' list still.
type look struct {
	picture
	page        page
	highlighted lineID
	filter      string
	typing      bool
	// read is whether the list has been, and covered whether a prompt, help, a panel
	// or the preview is over it.
	read, covered bool
}

func (m Model) look() look {
	l := look{page: m.listPage(), highlighted: idOf(m.highlighted())}
	switch l.page {
	case PageSessions:
		l.picture, l.read = m.sessionList.picture(), m.listReady()
		l.filter, l.typing = m.sessionList.FilterValue(), m.sessionList.SettingFilter()
		l.top = m.firstListRow()
	case PageProjects:
		l.picture, l.read = projectPicture(m.projectList), m.projectsLoaded
		l.filter, l.typing = m.projectList.FilterValue(), m.projectList.SettingFilter()
		l.top = m.firstProjectRow()
	}
	_, l.height = m.termDims()
	l.covered = m.modal != modalNone || m.themePanel.open || m.activePage == pagePreview
	return l
}

// listPage is the page whose list is on screen, or under what covers it.
func (m Model) listPage() page {
	if m.activePage == pagePreview {
		return PageSessions
	}
	return m.activePage
}

// noteChange notes what msg changed of the list as was had it.
func (m *Model) noteChange(was look, msg tea.Msg) {
	now, own := m.look(), usersOwn(msg)
	switch {
	case now.page != was.page:
		m.forgetPictures()
		if own {
			m.resting = time.Time{}
		} else if was.read && !was.covered {
			m.restKeys()
		}
	case own:
		m.noteOwn(was, now)
	case was.read && !was.covered && !now.covered:
		m.replace(was, now)
	}
	if now.covered && !was.covered && was.read {
		m.lastDrawn = &was
	}
	m.uncover()
}

// noteOwn notes what the user's own key or tap changed. One that gives them another
// list forgets every picture, and one that moves what is in view leaves no picture's
// rows to be tapped. In the filter's box it puts the highlight on a line, which ends
// a rest. An arrow or a tap has seen to the rest itself, and any other key ends none.
func (m *Model) noteOwn(was, now look) {
	typed := was.filter != now.filter
	switch {
	case typed || !slices.Equal(was.lines, now.lines):
		m.forgetPictures()
	case !was.same(now.picture):
		m.pictures = m.lately()
		for i := range m.pictures {
			m.pictures[i].scrolled = true
		}
	}
	if inBox := was.typing || now.typing; inBox && (typed || was.highlighted != now.highlighted) {
		m.resting = time.Time{}
	}
}

// uncover has the list as it was last drawn, before something covered it, replaced
// by the one there is now, once nothing covers it any more: what changed behind
// was never seen.
func (m *Model) uncover() {
	if m.lastDrawn == nil {
		return
	}
	now := m.look()
	if now.covered {
		return
	}
	last := *m.lastDrawn
	m.lastDrawn = nil
	if last.page == now.page {
		m.replace(last, now)
	}
}

// sawHighlighted has the list last drawn with its highlight on id, where the user
// has stepped to since from the preview over it.
func (m *Model) sawHighlighted(id lineID) {
	if m.lastDrawn == nil {
		return
	}
	last := *m.lastDrawn
	last.highlighted = id
	m.lastDrawn = &last
}

// replace leaves a picture of the list as last had it, and rests the keys where
// the highlight isn't on the line it was on there.
func (m *Model) replace(last, now look) {
	if !last.same(now.picture) {
		replaced := last.picture
		replaced.at = m.clock()
		m.pictures = append(m.lately(), replaced)
	}
	if last.highlighted != now.highlighted {
		m.restKeys()
	}
}

// forgetPictures has what comes next aimed at the list as it is now, or, of a
// change of the user's still on its way, as it then will be.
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

// highlighted is what the cursor of the page on screen is on, nil for none.
func (m Model) highlighted() list.Item {
	switch m.listPage() {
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

// seen is the list as the user saw it as they reached for an arrow.
func (m Model) seen() picture {
	if lately := m.lately(); len(lately) > 0 {
		return lately[0]
	}
	return m.look().picture
}

// rowsSeen is each picture whose rows the user may still be reaching for, the
// oldest first: none from before they moved what is in view themselves.
func (m Model) rowsSeen() []picture {
	return slices.DeleteFunc(m.lately(), func(p picture) bool { return p.scrolled })
}

// tapped is what a tap on the row y of the screen is meant for, and the picture
// it was seen in. Once the screen has changed size, only a row that shows the same
// still can be told.
func (m Model) tapped(y int) (lineID, picture) {
	now, seen := m.look().picture, m.rowsSeen()
	if len(seen) == 0 {
		return now.on(y), now
	}
	resized := slices.ContainsFunc(seen, func(p picture) bool { return p.height != now.height })
	moved := slices.ContainsFunc(seen, func(p picture) bool { return p.on(y) != now.on(y) })
	if resized && moved {
		return lineID{}, now
	}
	return seen[0].on(y), seen[0]
}

// step moves the highlight to where by goes on the list as the user saw it. Where
// that is on no line now, and for a page, it goes by the list as it is now, and
// unless both agree the keys rest, being on their way to something else. An arrow
// ends a rest only where nothing has changed lately. A snooze ends none: it began
// with the keys awake, so one there is now is of what moved behind its prompt.
func (m *Model) step(by move) {
	m.uncover()
	if by != pastSnoozed && len(m.lately()) == 0 {
		m.resting = time.Time{}
	}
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
	if by.paged() && m.activePage == PageSessions {
		m.sessionList.page(to, by)
		return
	}
	m.highlight(to)
}
