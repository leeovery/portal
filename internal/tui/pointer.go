package tui

import (
	"slices"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// Pointer input: a mouse, a trackpad, or a touch terminal that turns a swipe
// into wheel steps and a tap into a click. A wheel step is an arrow press in the
// direction the finger moved, so every list scrolls through the navigation its
// keyboard already drives; a tap on a list row does what Enter on that row does.

// tapTarget is what a press landed on, and the list the user saw it on. The tap
// completes only when the release lands on the same row of that list, so a drag
// that ends elsewhere opens nothing.
type tapTarget struct {
	seen drawnList
	id   lineID
}

func (m Model) updatePointer(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		return m.updateWheel(msg)
	case tea.MouseClickMsg:
		m.tapPress = nil
		if msg.Button != tea.MouseLeft || !m.takesTaps() {
			return m, nil
		}
		// A heading and a line that folds are drawn as rows, but open nothing.
		seen := m.seen()
		if id := seen.at(msg.Y); id.kind == lineSession || id.kind == lineProject {
			m.tapPress = &tapTarget{seen: seen, id: id}
		}
		return m, nil
	case tea.MouseReleaseMsg:
		press := m.tapPress
		m.tapPress = nil
		if press == nil || !m.takesTaps() || press.seen.page != m.activePage || press.seen.at(msg.Y) != press.id {
			return m, nil
		}
		return m.openTapped(*press)
	}
	return m, nil
}

// A list steps against the wheel. The wheel reports content scrolling — a
// finger drawn up reads as a step down — but a list's rows hold still while its
// highlight moves, and the highlight should follow the finger. The preview's
// scrollback does move, so it takes the wheel as reported.
//
// Wrapping past either end is the arrow's: the session and project lists scroll
// infinitely, so a swipe off the bottom carries on from the top.
func (m Model) updateWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if !m.wheel.admit(m.wheelSurface()) {
		return m, nil
	}
	var code rune
	switch msg.Button {
	case tea.MouseWheelUp:
		code = tea.KeyDown
	case tea.MouseWheelDown:
		code = tea.KeyUp
	default:
		return m, nil
	}

	switch {
	case m.themePanel.open:
		// The panel takes the step as the arrow it stands for.
	case m.activePage == pagePreview:
		// The viewport scrolls the captured scrollback itself.
		if m.preview.helpOpen {
			return m, nil
		}
		var cmd tea.Cmd
		m.preview, cmd = m.preview.Update(msg)
		return m, cmd
	case m.modal != modalNone || m.burstPending:
		return m, nil
	case m.activePage == PageProjects && m.projectList.SettingFilter():
		// The filter input owns the keyboard as a modal does: bubbles/list takes
		// an arrow there as accepting the filter, which would hand the letters
		// typed next to the page's commands.
		return m, nil
	case m.activePage != PageSessions && m.activePage != PageProjects:
		return m, nil
	}
	return m.Update(tea.KeyPressMsg{Code: code})
}

// wheelSettle is how long the wheel must be quiet before its next step starts a
// fresh gesture. A trackpad goes on sending momentum steps for about a second
// after the fingers lift, and a slow render queues more; without the settle
// they would land on whatever surface a key brought up meanwhile.
const wheelSettle = 250 * time.Millisecond

// wheelSurface is what a wheel step would reach: each field one thing whose
// change swaps the surface beneath the pointer. previewGen tells one preview
// from the next, so stepping to another session or reopening one is a change.
type wheelSurface struct {
	page            page
	modal           modalState
	burstPending    bool
	filterFocused   bool
	themePanel      bool
	previewHelpOpen bool
	previewGen      uint64
}

func (m Model) wheelSurface() wheelSurface {
	s := wheelSurface{
		page:          m.activePage,
		modal:         m.modal,
		burstPending:  m.burstPending,
		filterFocused: m.filterFocused(),
		themePanel:    m.themePanel.open,
	}
	if m.activePage == pagePreview {
		s.previewHelpOpen = m.preview.helpOpen
		s.previewGen = m.previewGen
	}
	return s
}

func (m Model) filterFocused() bool {
	switch m.activePage {
	case PageSessions:
		return m.sessionList.SettingFilter()
	case PageProjects:
		return m.projectList.SettingFilter()
	}
	return false
}

// wheelGesture holds a wheel gesture to the surface it began on. Every step,
// dropped or not, extends the gesture, so a momentum stream that outlives its
// surface is dropped until it stops; the first step after wheelSettle of quiet
// begins a new gesture on whatever surface is up then. Once a step is dropped
// the gesture is lost, so a stream that leaves its surface and comes back to it
// still reaches nothing. A model starts lost, as of its construction: a
// stream already running as the picker opens, such as one scrolling the
// session a detach just left, reaches nothing until it has gone quiet.
type wheelGesture struct {
	owner wheelSurface
	lost  bool
	last  time.Time
	// nil reads the wall clock; tests stage their own.
	now func() time.Time
}

func (g *wheelGesture) clock() time.Time {
	if g.now != nil {
		return g.now()
	}
	return time.Now()
}

func (g *wheelGesture) startLost() {
	g.lost, g.last = true, g.clock()
}

func (g *wheelGesture) admit(surface wheelSurface) bool {
	at := g.clock()
	if at.Sub(g.last) >= wheelSettle {
		g.owner, g.lost = surface, false
	}
	g.last = at
	if g.owner != surface {
		g.lost = true
	}
	return !g.lost
}

// takesTaps reports whether a tap reaches the page's list: the theme panel, a
// modal and the burst input-lock each own the input.
func (m Model) takesTaps() bool {
	return !m.themePanel.open && m.modal == modalNone && !m.burstPending
}

// firstListRow is the terminal row the sessions' list is drawn from.
func (m Model) firstListRow() int {
	_, h := m.termDims()
	top := h - m.sessionsHeight()
	return top + m.headerHeight(m.contentWidth()) + m.sessionBandHeight()
}

// firstProjectRow is the terminal row the projects are drawn from. It walks the
// page's composition top-down — the gutter, the header block, the notice band,
// then the list's title bar — measured off the same renderers the height budgets
// use, so a band raised or cleared moves the rows and this together.
func (m Model) firstProjectRow() int {
	w, h := m.termDims()
	contentW := m.contentWidth()
	_, _, topPad, _ := gutterPadding(w, h, contentW, m.contentHeight())
	return topPad + m.headerHeight(contentW) + m.projectBandHeight() + sectionHeaderBlockRows()
}

// projectRows is the project each terminal row of the page of l in view shows,
// none for a row between two.
func projectRows(l list.Model) []lineID {
	d := ProjectDelegate{}
	from, to := l.Paginator.GetSliceBounds(len(l.VisibleItems()))
	rows := make([]lineID, 0, (to-from)*(d.Height()+d.Spacing()))
	for _, item := range l.VisibleItems()[from:to] {
		rows = append(rows, slices.Repeat([]lineID{idOf(item)}, d.Height())...)
		rows = append(rows, make([]lineID, d.Spacing())...)
	}
	return rows
}

// A tap in multi-select marks the row, as m does: Enter there commits the whole
// marked set, which a tap on one row must not. The handlers are called directly
// rather than through a synthesised key, so a tap opens its row even while the
// filter input holds the keyboard.
func (m Model) openTapped(tapped tapTarget) (tea.Model, tea.Cmd) {
	if m.flashText != "" {
		m.clearFlash()
	}
	// The finger came down on the list as it was then, whatever has replaced it.
	tapped.seen.until = m.clock()
	m.replaced = []drawnList{tapped.seen}
	m.act(func(d *drawnList) tea.Cmd { d.moveTo(tapped.id); return nil })
	if m.activePage == PageProjects {
		return m.handleProjectEnter()
	}
	if m.abortBannerText != "" {
		(&m).clearAbortBanner()
	}
	if m.multiSelectMode {
		return m.handleMultiSelectToggle()
	}
	return m.handleSessionListEnter()
}
