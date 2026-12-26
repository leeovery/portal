package tui

import (
	"cmp"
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
	// leftOn is the match the user left the highlight on, none for none, and began
	// what a filter began on.
	leftOn, began lineID
	// read is whether the list has been, and covered whether a prompt, help, a panel
	// or the preview is over it.
	read, covered bool
}

func (m Model) look() look {
	l := look{page: m.listPage(), highlighted: idOf(m.highlighted())}
	switch l.page {
	case PageSessions:
		l.picture, l.read = m.sessionList.picture(), m.listReady()
		l.filter, l.typing = m.sessionList.query(), m.sessionList.SettingFilter()
		l.top, l.leftOn, l.began = m.firstListRow(), m.sessionList.leftOn(), m.sessionList.began
	case PageProjects:
		l.picture, l.read = projectPicture(m.projectList), m.projectsLoaded
		l.filter, l.typing = m.projectList.FilterValue(), m.projectList.SettingFilter()
		l.top, l.began = m.firstProjectRow(), m.projectsHead
		if !l.typing {
			l.leftOn = l.highlighted
		}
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
	if now.covered && !was.covered {
		m.cover(was, now)
	}
	m.uncover()
}

// noteOwn notes what the user's own key or tap changed. One that gives them another
// list forgets every picture, and one that moves what is in view leaves no picture's
// rows to be tapped. Typing that leaves text in the filter's box puts the highlight
// on a match, which ends a rest. Taking the filter away ends none, and begins one
// where the highlight isn't on the match the user left it on or, that being none, on
// what the filter began on. An arrow or a tap has seen to the rest itself, and any
// other key leaves it.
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
	emptied := now.filter == "" && (typed || was.typing && !now.typing && was.highlighted != now.highlighted)
	switch {
	case was.typing && typed && now.filter != "":
		m.resting = time.Time{}
	case emptied && now.highlighted != cmp.Or(was.leftOn, m.lineOf(was.began)):
		m.restKeys()
	}
}

// lineOf is the line of the page on screen that id is on or has folded into, no line
// for a session that has gone. A project's is its own.
func (m Model) lineOf(id lineID) lineID {
	if m.listPage() == PageSessions {
		return m.sessionList.lineOf(id)
	}
	return id
}

// cover keeps the list as it was last drawn, under what has just covered it. One the
// picker opens on covers a list no one has seen: only its highlight says anything,
// since what covers it names that.
func (m *Model) cover(was, now look) {
	if !was.read || was.page != now.page {
		was = now
		was.read = false
	}
	was.highlighted = now.highlighted
	m.lastDrawn = &was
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

// replace leaves a picture of the list as last had it, if it was seen, and rests the
// keys where the highlight isn't on the line it was on there.
func (m *Model) replace(last, now look) {
	if last.read && !last.same(now.picture) {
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
func (m *Model) restKeys() {
	m.restBegan = m.clock()
	m.resting = m.restBegan.Add(moveSettle)
}

func (m Model) keysRest() bool { return m.clock().Before(m.resting) }

// restOn has a rest there is last as long again from now, though never past twice as
// long as one lasts, so arrows held down can't keep the keys from ever acting.
func (m *Model) restOn() {
	if !m.keysRest() {
		return
	}
	now := m.clock()
	m.resting = now.Add(min(moveSettle, 2*moveSettle-now.Sub(m.restBegan)))
}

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
	if m.keysRest() {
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
// unless both agree the keys rest, being on their way to something else. It ends no
// rest, since it steps from a line the user may never have chosen.
func (m *Model) step(by move) {
	m.uncover()
	m.restOn()
	seen, now := m.seen(), m.look()
	from := now.highlighted
	to, meant := now.after(from, by), seen.after(from, by)
	nowhere := meant == from && by != pastSnoozed
	switch {
	case meant == to:
	case by.paged(), nowhere, !now.holds(meant):
		if !m.keysRest() {
			m.restKeys()
		}
	default:
		to = meant
	}
	if by.paged() && m.activePage == PageSessions {
		m.sessionList.page(to, by)
		return
	}
	m.highlight(to)
}
