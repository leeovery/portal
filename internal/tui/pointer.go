package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// Pointer input: a mouse, a trackpad, or a touch terminal that turns a swipe
// into wheel steps and a tap into a click. A wheel step is an arrow press in the
// direction the finger moved, so every list scrolls through the navigation its
// keyboard already drives; a tap on a list row does what Enter on that row does.
// One on the box beside the list does nothing, and one on a key the whole-screen
// preview's footer names does what that key does.

// tapTarget is what a press landed on, and the screen as the user saw it there.
// The tap completes only when the release lands on the same place of that, so a
// drag that ends elsewhere opens nothing.
type tapTarget struct {
	place
	seen picture
	page page
}

func (m Model) updatePointer(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if _, wheel := msg.(tea.MouseWheelMsg); !wheel {
		if kind, ok := cardOf(m.modal); ok {
			return m.pointAtCard(kind, msg)
		}
	}
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		return m.updateWheel(msg)
	case tea.MouseClickMsg:
		m.tapPress = nil
		if msg.Button != tea.MouseLeft || !m.takesTaps() {
			return m, nil
		}
		m.tapPress = m.tapAt(msg.X, msg.Y)
		return m, nil
	case tea.MouseReleaseMsg:
		press := m.tapPress
		m.tapPress = nil
		if press == nil || !m.takesTaps() || press.page != m.activePage || press.seen.on(msg.X, msg.Y) != press.place {
			return m, nil
		}
		if press.press != (tea.KeyPressMsg{}) {
			return m.keyTapped(press.place)
		}
		return m.openTapped(press.id)
	}
	return m, nil
}

// tapAt is what a press at x, y lands on, nil for nothing that a tap acts on. A
// heading and a line that folds are drawn as rows, but open nothing.
func (m Model) tapAt(x, y int) *tapTarget {
	meant, seen := m.tapped(x, y)
	if meant.id.kind != lineSession && meant.id.kind != lineProject {
		return nil
	}
	return &tapTarget{place: meant, seen: seen, page: m.activePage}
}

// keyTapped does what a key of the whole-screen preview's footer does, to the
// session that showed as the finger came down, and nothing once another does. The
// way back is of no session. A tap on a key that acts on the session chooses it, as
// one on its row would.
func (m Model) keyTapped(tapped place) (tea.Model, tea.Cmd) {
	back := tapped.press == leavePreview.press
	if !m.previewCovers() || !back && idOf(m.highlighted()) != tapped.id {
		return m, nil
	}
	if !back && tapped.press != stepPreviewed.press {
		m.resting = time.Time{}
	}
	return m.dispatchInput(tapped.press)
}

// listEdge is the column from which the screen is no longer the page's list's.
func (m Model) listEdge() int {
	if m.activePage == PageSessions {
		switch m.previewForm() {
		case previewWhole:
			return 0
		case previewBeside:
			return Hinset + m.listWidth()
		}
	}
	w, _ := m.termDims()
	return w
}

// A list steps against the wheel. The wheel reports content scrolling — a
// finger drawn up reads as a step down — but a list's rows hold still while its
// highlight moves, and the highlight should follow the finger. The preview's
// scrollback does move, so it takes the wheel as reported.
//
// Wrapping past either end is the arrow's: the session and project lists scroll
// infinitely, so a swipe off the bottom carries on from the top.
func (m Model) updateWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	onPreview := m.activePage == PageSessions && msg.X >= m.listEdge()
	if !m.wheel.admit(m.wheelSurface(onPreview)) {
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

	card, _ := cardOf(m.modal)
	switch {
	case m.themePanel.open:
		// The panel takes the step as the arrow it stands for.
	case card.list != nil:
		// The card's list takes the step as the arrow it stands for.
	case m.modal != modalNone || m.burstPending:
		return m, nil
	case onPreview:
		lines := wheelLines
		if msg.Button == tea.MouseWheelUp {
			lines = -wheelLines
		}
		m.preview.scrollBy(lines, m.previewRoom())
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

// wheelLines is how far a step of the wheel scrolls the preview.
const wheelLines = 3

// wheelSurface is what a wheel step would reach: each field one thing whose
// change swaps the surface beneath the pointer. preview tells one session
// previewed from the next, and is zero for a step on the list.
type wheelSurface struct {
	page          page
	modal         modalState
	burstPending  bool
	filterFocused bool
	themePanel    bool
	preview       uint64
}

func (m Model) wheelSurface(onPreview bool) wheelSurface {
	s := wheelSurface{
		page:          m.activePage,
		modal:         m.modal,
		burstPending:  m.burstPending,
		filterFocused: m.filterFocused(),
		themePanel:    m.themePanel.open,
	}
	if onPreview {
		s.preview = m.preview.turns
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
	return top + m.headerHeight(m.contentWidth()) + m.sessionBandRows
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

// A tap in multi-select marks the row, as m does: Enter there commits the whole
// marked set, which a tap on one row must not. The handlers are called directly
// rather than through a synthesised key, so a tap opens its row even while the
// filter input holds the keyboard. One on no line of the list any more is left
// alone.
func (m Model) openTapped(tapped lineID) (tea.Model, tea.Cmd) {
	if !m.highlight(tapped) {
		return m, nil
	}
	m.resting = time.Time{}
	if m.flashText != "" {
		m.clearFlash()
	}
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
