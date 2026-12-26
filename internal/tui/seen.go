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

// drawnList is the list of the page on screen as it is drawn: the sessions', or the
// projects'. Any other page draws none.
type drawnList struct {
	page     page
	sessions sessionList
	projects list.Model
	// top is the row of the screen its first row is on.
	top int
	// unread is set for a page with nothing yet read to list.
	unread bool
	// opening is set while the picker opens, its cursor put where it is by no one.
	opening bool
	// until is when another took its place on screen.
	until time.Time
}

func (m Model) drawn() drawnList {
	d := drawnList{page: m.activePage, opening: !m.cursorHeld()}
	switch m.activePage {
	case PageSessions:
		d.sessions, d.top, d.unread = m.sessionList, m.firstListRow(), !m.listed
	case PageProjects:
		d.projects, d.top, d.unread = m.projectList, m.firstProjectRow(), !m.projectsLoaded
	}
	return d
}

func (d drawnList) selected() lineID {
	if d.page == PageProjects {
		return idOf(d.projects.SelectedItem())
	}
	return idOf(d.sessions.SelectedItem())
}

// held is what the cursor stays with as the list moves.
func (d drawnList) held() lineID {
	if d.page == PageProjects {
		return d.selected()
	}
	return d.sessions.held()
}

// typing reports whether the keys go to its filter, which stands the cursor on
// the first match, no row the user chose.
func (d drawnList) typing() bool {
	return d.page == PageSessions && d.sessions.SettingFilter() || d.page == PageProjects && d.projects.SettingFilter()
}

func (d *drawnList) moveTo(id lineID) bool {
	if d.page != PageProjects {
		return d.sessions.moveTo(id)
	}
	i := indexOf(id, d.projects.VisibleItems())
	if i >= 0 {
		d.projects.Select(i)
	}
	return i >= 0
}

// standing is what id stands for now, on a line of the list or not: a session
// folded away, of a hidden group or not among a filter's matches is still
// there. Nil for what has gone.
func (d drawnList) standing(id lineID) list.Item {
	if d.page != PageProjects {
		return d.sessions.standing(id)
	}
	if i := indexOf(id, d.projects.Items()); i >= 0 {
		return d.projects.Items()[i]
	}
	return nil
}

// rows is what each row of the screen shows of the list, from top down, nothing
// for one the cursor can't rest on.
func (d drawnList) rows() []lineID {
	switch d.page {
	case PageSessions:
		return d.sessions.rows()
	case PageProjects:
		return projectRows(d.projects)
	}
	return nil
}

func (d drawnList) at(y int) lineID {
	if rows := d.rows(); y >= d.top && y < d.top+len(rows) {
		return rows[y-d.top]
	}
	return lineID{}
}

// same reports whether each row, and the cursor, are on what they are on o.
func (d drawnList) same(o drawnList) bool {
	return d.top == o.top && d.selected() == o.selected() && slices.Equal(d.rows(), o.rows())
}

// noteChange keeps the list as was drew it once msg, which is none of the
// user's doing, has changed what is drawn. A page the user went to, or a screen
// resized, is seen as it is now, and one with nothing read yet showed nothing to
// aim at. A cursor the picker moves as it opens was on nothing the user chose.
func (m *Model) noteChange(was drawnList, msg tea.Msg) {
	if _, resized := msg.(tea.WindowSizeMsg); resized || was.page != m.activePage {
		m.replaced = nil
		return
	}
	if usersOwn(msg) || was.unread || m.drawn().same(was) {
		return
	}
	was.until = m.clock()
	m.replaced = append(m.lately(), was)
	if was.opening {
		now := m.drawn().held()
		for i := range m.replaced {
			m.replaced[i].moveTo(now)
		}
	}
}

// lately is this page's lists replaced less than a moment ago, the oldest first.
func (m Model) lately() []drawnList {
	now := m.clock()
	var lately []drawnList
	for _, d := range m.replaced {
		if d.page == m.activePage && now.Sub(d.until) < moveSettle {
			lately = append(lately, d)
		}
	}
	return lately
}

// seen is the list the user was looking at as they reached for a key: the one
// drawn a moment ago.
func (m Model) seen() drawnList {
	if lately := m.lately(); len(lately) > 0 {
		return lately[0]
	}
	return m.drawn()
}

// chosenItem is what a key acts on: what the cursor was on where the user saw
// it, as that is now, nil when it has gone.
func (m Model) chosenItem() list.Item { return m.drawn().standing(m.seen().selected()) }

// act does to the list as it is, and as the user saw it, what a key of theirs
// asks. The cursor goes where it went on the one they saw. Where that has gone
// it stays, and a key pressed next means what has gone still.
func (m *Model) act(do func(*drawnList) tea.Cmd) tea.Cmd {
	now, lately, from := m.drawn(), m.lately(), m.seen().held()
	was := now.held()
	cmd := do(&now)
	aim := now.held()
	for i := range lately {
		do(&lately[i])
	}
	if len(lately) > 0 && !now.typing() {
		if aim = lately[0].held(); !now.moveTo(aim) {
			now.moveTo(was)
			lately = lately[:1]
			if aim != from {
				lately[0].until = m.clock()
			}
		}
	}
	m.replaced = nil
	for i, d := range lately {
		if i == 0 || d.typing() || d.moveTo(aim) {
			m.replaced = append(m.replaced, d)
		}
	}
	m.setDrawn(now)
	return cmd
}

func (m *Model) setDrawn(d drawnList) {
	switch d.page {
	case PageSessions:
		m.sessionList = d.sessions
	case PageProjects:
		m.projectList = d.projects
	}
}
