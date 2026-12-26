package tui

import (
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Pairs SetSize with the paginator re-centre — the centred PaginationStyle pins
// an explicit Width, so it must track every resize. Callers use a per-page
// wrapper, which owns the reserved-height computation.
func (m *Model) applyListSize(l *list.Model, width, height, reserved int) {
	sizeList(l, width, height-reserved)
	if m.colourless {
		centrePaginationRow(l, lipgloss.NewStyle())
		return
	}
	centrePaginationRow(l, lipgloss.NewStyle().Background(m.themeState.active.Canvas.Color()))
}

// Both pages, not just the active one: a page can be entered by a message rather
// than a keypress, and sizing only the set-time page leaves the entered one
// budgeted for no band, cutting its footer off the bottom.
func (m *Model) resyncPageLayouts() {
	if m.termWidth <= 0 || m.termHeight <= 0 {
		return
	}
	m.applySessionListSize()
	m.applyProjectListSize(m.contentWidth(), m.contentHeight())
	// The band moves the panel's budget too, and a flash can be raised or
	// cleared by a message arriving while the panel is open — leaving a stale
	// PerPage behind the pages' fresh ones. Guarded: the styles apply sizes a
	// zero list.Model has no delegate to measure.
	if m.themePanel.open {
		m.applyThemePanelListStyles()
	}
}

// Hinset and Vinset are the global content gutter, in cells and rows. It is
// folded into the width and height budgets at every SetSize site — part of the
// budget, not an uncounted band — so the pagination invariant stays exact.
const (
	Hinset = 2
	Vinset = 1
)

// Pre-first-WindowSizeMsg dimensions, so the frame never sizes to zero and
// blanks the screen.
const (
	fallbackTermWidth  = 80
	fallbackTermHeight = 24
)

func (m Model) termDims() (w, h int) {
	return dimsOrFallback(m.termWidth, m.termHeight)
}

func dimsOrFallback(w, h int) (width, height int) {
	width, height = w, h
	if width <= 0 {
		width = fallbackTermWidth
	}
	if height <= 0 {
		height = fallbackTermHeight
	}
	return width, height
}

// Clamps the inset to 0 when the dimension cannot hold it, so a tiny terminal
// degrades rather than producing a negative region.
func insetRegion(dim, inset int) int {
	if dim <= 2*inset {
		return dim
	}
	return dim - 2*inset
}

func (m Model) contentWidth() int {
	w, _ := m.termDims()
	return insetRegion(w, Hinset)
}

// Rewrites a resize to the inset content-region size so a sub-model that frames
// its own view sits inside the gutter. Any other message passes through.
func insetWindowSizeMsg(msg tea.Msg, contentW, contentH int) tea.Msg {
	wsm, ok := msg.(tea.WindowSizeMsg)
	if !ok {
		return msg
	}
	wsm.Width = contentW
	wsm.Height = contentH
	return wsm
}

// The vertical inset is subtracted in addition to what the list budget reserves.
func (m Model) contentHeight() int {
	_, h := m.termDims()
	return insetRegion(h, Vinset)
}

// pageHeight is the rows of the page on screen: a modal over it is placed in
// the gutter's bounds, whatever page is beneath.
func (m Model) pageHeight() int {
	if m.activePage == PageSessions && m.modal == modalNone {
		return m.sessionsHeight()
	}
	return m.contentHeight()
}

// chromeRows is how many rows the header and each page's footer take at a width.
// Counting them draws them.
type chromeRows struct {
	width                                int
	header, sessionFooter, projectFooter int
}

// measureChrome is measured off the very renderers View composes, so what is
// reserved is what is drawn.
func (m Model) measureChrome(width int) chromeRows {
	th := m.themeState.active
	return chromeRows{
		width:         width,
		header:        lipgloss.Height(renderHeaderBlock(width, th, m.colourless)),
		sessionFooter: lipgloss.Height(renderSessionsFooter(nil, width, th, m.colourless)),
		projectFooter: lipgloss.Height(renderProjectsFooter(m.projectsHelpKeymap(), width, th, m.colourless)),
	}
}

// chromeAt is the chrome's rows at width, as this update has them already or, the
// screen having just changed size, measured again.
func (m Model) chromeAt(width int) chromeRows {
	if m.chrome.width == width {
		return m.chrome
	}
	return m.measureChrome(width)
}

// listFloor is the least height a page's list is worth drawing at: its title
// and a blank, a group's heading over a session or a project's two lines, and a
// blank over the pagination dots.
const listFloor = 6

// stayingBandRows is how many rows a band that stays may take, its own blank
// among them, so either page keeps its footer, its list's floor, and at least
// half of the rows the two share.
func (m Model) stayingBandRows() int {
	chrome := m.chromeAt(m.contentWidth())
	footer := max(blankOverFooter+chrome.sessionFooter-Vinset, chrome.projectFooter)
	shared := m.contentHeight() - chrome.header - footer
	return min(shared-listFloor, shared/2)
}

// The band the page beneath the panel composes, in rows. Measured off the same
// slot renderers the pages' own height budgets use, so panel and page cannot
// disagree about how far the section header moved.
func (m Model) pageBandHeight() int {
	if m.activePage == PageProjects {
		return m.projectBandHeight()
	}
	return m.sessionBandHeight()
}
