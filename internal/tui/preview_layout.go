package tui

import (
	tea "charm.land/bubbletea/v2"
)

// How the list shares the screen with its preview.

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

// previewForm is the form the open preview takes on this screen. A signpost's
// session is watched over the whole of any.
func (m Model) previewForm() previewForm {
	switch {
	case m.history.reader == nil:
		return previewNowhere
	case m.signpost.watching:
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

// watchesSignposted is whether the preview is up in a signpost's place, and on its
// session: until the user steps off it, whatever the list does, and again once they
// step back.
func (m Model) watchesSignposted() bool { return m.signpost.watching && !m.signpost.steppedOff }

// previewed is the session the preview is of: the one highlighted.
func (m Model) previewed() (s Session, ok bool) {
	row, ok := m.highlighted().(SessionItem)
	return row.Session, ok
}

// placePreview opens a preview that has waited for room beside the list once
// there is some. Without it, one that was beside the list takes the whole screen,
// but only to show a session, with nothing under way on the list it would hide.
func (m *Model) placePreview() {
	p := &m.preview
	_, onSession := m.previewed()
	switch {
	case m.signpost.watching && !onSession:
		m.closeWatch()
	case p.kept && !p.shown && m.roomBeside():
		p.open(true)
	case p.shown && !m.roomBeside() && (!onSession || m.listBusy()):
		p.open(false)
	}
}

// listBusy is whether anything is under way on the list, or said over it until it is
// answered.
func (m Model) listBusy() bool {
	return m.sessionList.SettingFilter() || m.themePanel.open || m.burstPending || m.abortBannerText != ""
}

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
// the last, so it does nothing while the keys rest.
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
	if m.chosenItem() != nil {
		scroll(&m.preview)
	}
	return true
}
