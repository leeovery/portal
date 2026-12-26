package tui

import (
	tea "charm.land/bubbletea/v2"
)

// How the sessions page shares the screen between its list and its preview.

// previewForm is where the preview is drawn.
type previewForm int

const (
	previewNowhere previewForm = iota
	previewBeside
	previewWhole
)

const (
	// besideWidth is the least width of the terminal that has the preview beside
	// the list.
	besideWidth = 100
	// The cells the list keeps beside it, its left margin included, and the
	// width of the terminal from which it keeps the more.
	listKeeps      = 46
	roomyListKeeps = 64
	roomyWidth     = 150
)

func (m Model) roomBeside() bool {
	w, _ := m.termDims()
	return w >= besideWidth
}

// previewForm is the form the open preview takes on this screen. A session
// another terminal took is watched over the whole of any.
func (m Model) previewForm() previewForm {
	switch {
	case m.history.reader == nil:
		return previewNowhere
	case m.watchingTaken:
		return previewWhole
	case !m.preview.shown || len(m.sessionList.all) == 0:
		return previewNowhere
	case m.roomBeside():
		return previewBeside
	}
	return previewWhole
}

// previewCovers is whether the preview is what the screen shows, edge to edge.
func (m Model) previewCovers() bool {
	return m.activePage == PageSessions && m.modal == modalNone && m.previewForm() == previewWhole
}

// listWidth is how wide the sessions' list is drawn, and all that says so.
func (m Model) listWidth() int {
	if m.previewForm() != previewBeside {
		return m.contentWidth()
	}
	if w, _ := m.termDims(); w >= roomyWidth {
		return roomyListKeeps - Hinset
	}
	return listKeeps - Hinset
}

// boxWidth is how wide the box beside the list is, a cell between them.
func (m Model) boxWidth() int { return m.contentWidth() - m.listWidth() - 1 }

// previewRoom is how many lines of its session the preview has room for.
func (m Model) previewRoom() int {
	rows := m.sessionList.Height()
	if m.previewForm() == previewWhole {
		rows = m.wholeBoxRows()
	}
	return max(rows-2, 0)
}

// previewed is the session the preview is of: the one under the cursor or, until
// the cursor moves, the taken session a watch opened on, whose row its group may
// hide.
func (m Model) previewed() (s Session, ok bool) {
	under := m.sessionList.SelectedItem()
	if m.watchingTaken && idOf(under) == m.watchedFrom {
		return m.takenSession, true
	}
	row, ok := under.(SessionItem)
	return row.Session, ok
}

// placePreview opens a preview that has waited for room beside the list once
// there is some. Without it, one that was beside the list takes the whole screen,
// but only to show a session, with nothing under way on the list it would hide.
func (m *Model) placePreview() {
	p := &m.preview
	_, onSession := m.previewed()
	switch {
	case m.watchingTaken && !onSession:
		m.closeWatch()
	case p.kept && !p.shown && m.roomBeside():
		p.open(true)
	case p.shown && !m.roomBeside() && (!onSession || m.sessionList.SettingFilter() || m.themePanel.open):
		p.open(false)
	}
}

// noteReshaped notes the preview taking another form than was without the user
// asking it of msg, a key: what they do in the moment after was meant for the
// screen as it was.
func (m *Model) noteReshaped(was previewForm, msg tea.Msg) {
	_, resized := msg.(tea.WindowSizeMsg)
	if asked := usersOwn(msg) && !resized; !asked && m.previewForm() != was {
		m.preview.reshaped, m.preview.was = m.clock(), was
	}
}

// justReshaped is whether that was less than a moment ago.
func (m Model) justReshaped() bool { return m.clock().Sub(m.preview.reshaped) < moveSettle }

// justTurned is whether the preview came to show another session less than a
// moment ago, by no key of the user's.
func (m Model) justTurned() bool { return m.clock().Sub(m.preview.turned) < moveSettle }

// togglePreview opens the preview on what is under the cursor, or closes it.
// Whether it is open is kept only as it stands beside the list: over the whole
// screen it is a look at one session, which no later picker should open on.
// Keeping it is best-effort, as keeping the order is.
func (m Model) togglePreview() (tea.Model, tea.Cmd) {
	open := m.previewForm() == previewNowhere
	if open {
		chosen := m.chosenItem()
		if _, onSession := chosen.(SessionItem); m.history.reader == nil || chosen == nil || !onSession && !m.roomBeside() {
			return m, nil
		}
	}
	m.preview.open(open)
	// The list is drawn anew by the user's own hand, so nothing they do from here
	// was meant for how it was.
	m.replaced = nil
	if m.roomBeside() {
		m.preview.kept = open
		if m.previewPersister != nil {
			_ = m.previewPersister.SavePreviewOpen(open)
		}
	}
	return m, nil
}

// scrollPreview moves the preview as key asks, reporting whether key is one of
// its own. One pressed as the preview turned to another session was meant for
// the last, so it does nothing.
func (m *Model) scrollPreview(key tea.KeyPressMsg) bool {
	room := m.previewRoom()
	page := max(room-1, 1)
	var scroll func(*previewPane)
	by := func(lines int) func(*previewPane) { return func(p *previewPane) { p.scrollBy(lines, room) } }
	switch {
	case m.previewForm() == previewNowhere:
	case key.Code == tea.KeyUp && key.Mod == tea.ModShift:
		scroll = by(-1)
	case key.Code == tea.KeyDown && key.Mod == tea.ModShift:
		scroll = by(+1)
	case key.Code == tea.KeyUp && key.Mod == tea.ModCtrl:
		scroll = by(-page)
	case key.Code == tea.KeyDown && key.Mod == tea.ModCtrl:
		scroll = by(+page)
	case m.sessionList.SettingFilter():
		// Home and End move the cursor in what is typed.
	case keyIsCode(key, tea.KeyHome):
		scroll = func(p *previewPane) { p.scrollToTop(room) }
	case keyIsCode(key, tea.KeyEnd):
		scroll = by(len(m.preview.lines))
	}
	if scroll == nil {
		return false
	}
	if !m.justTurned() {
		scroll(&m.preview)
	}
	return true
}
