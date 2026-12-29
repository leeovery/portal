package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// spinnerFrames are the frames of the mark of a session at work, in turn, each
// a cell wide.
var spinnerFrames = [...]string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const spinEvery = 80 * time.Millisecond

// spinnerFrame is one of spinnerFrames, by its place among them.
type spinnerFrame int

func (f spinnerFrame) next() spinnerFrame { return (f + 1) % spinnerFrame(len(spinnerFrames)) }

// glyphOf is the mark of a session in state s, on f where it spins.
func (f spinnerFrame) glyphOf(s sessionState) string {
	if s.spins() {
		return spinnerFrames[f]
	}
	return s.look().glyph
}

func (s sessionState) spins() bool { return s == stateWorking }

// spinner turns every mark that spins, all on the one frame, and only while the
// screen shows one.
type spinner struct {
	frame spinnerFrame
	// spinning is whether a tick is on its way, and gen numbers each run of them, so
	// one left from the last lands on nothing.
	spinning bool
	gen      uint64
	// still holds the first frame.
	still bool
}

// spinMsg is a frame's time being up. It is none of the user's doing and changes
// nothing they can act on, so Update takes it in ahead of all that follows a change.
type spinMsg struct{ gen uint64 }

func (s spinner) tick() tea.Cmd {
	return tea.Tick(spinEvery, func(time.Time) tea.Msg { return spinMsg{gen: s.gen} })
}

// turn goes on to the next frame, and to the tick after it. Whether a mark shows
// still needs no asking: whatever took the last one off the screen ended the run.
func (s *spinner) turn(msg spinMsg) tea.Cmd {
	if !s.spinning || msg.gen != s.gen {
		return nil
	}
	s.frame = s.frame.next()
	return s.tick()
}

// follow begins a run of ticks as a mark that spins comes on screen, and ends it as
// the last one goes.
func (s *spinner) follow(shows bool) tea.Cmd {
	if s.still || shows == s.spinning {
		return nil
	}
	s.spinning = shows
	if !shows {
		return nil
	}
	s.gen++
	return s.tick()
}

func (m *Model) followSpinner() tea.Cmd { return m.spinner.follow(m.spinnerShows()) }

// spinnerShows reports whether a mark that spins is drawn on the screen, with nothing
// over it. It is worked out from what the page is drawn from, since drawing one to look
// would cost as much as the frame.
func (m Model) spinnerShows() bool {
	switch {
	case m.leaving || !m.modeResolved() || m.activePage != PageSessions:
		return false
	case m.fillsScreen():
		return m.spinsOverWholeScreen()
	case m.modal != modalNone:
		return false
	}
	edge := m.contentWidth()
	if m.themePanel.open {
		edge -= m.themePanel.width
	}
	return m.spinsInRows(edge) || m.spinsBeside(edge)
}

// spinsInRows reports whether a row in view has a mark that spins, left of the column
// edge, where what is over the page begins.
func (m Model) spinsInRows(edge int) bool {
	l := m.sessionList
	if markColumn >= min(edge, l.width) {
		return false
	}
	rows, items, lines := m.sessionRows(), l.VisibleItems(), l.lines()
	v := l.view(lines)
	for _, line := range lines[v.from:v.to] {
		if line.lineKind == lineSession && rows.spins(items[line.item].(SessionItem).Session) {
			return true
		}
	}
	return false
}

// spins is whether s's row has a mark that spins: one a pre-flight found gone has a
// warning in its place.
func (r sessionRows) spins(s Session) bool {
	return s.state().spins() && !isSelected(r.gone, s.Name)
}

// spinsBeside is spinsInRows for the title of the preview beside the list.
func (m Model) spinsBeside(edge int) bool {
	if m.previewForm() != previewBeside || m.sessionList.Height() <= 0 {
		return false
	}
	at, ok := m.spinnerInTitle(m.boxWidth())
	return ok && m.listWidth()+1+at < edge
}

// spinsOverWholeScreen reports whether the title of the preview over the whole screen
// has a mark that spins, clear of the help over that.
func (m Model) spinsOverWholeScreen() bool {
	w, h := m.termDims()
	x, ok := m.spinnerInTitle(w)
	if !ok || m.wholeBoxRows() == 0 {
		return false
	}
	if m.modal != modalHelp {
		return true
	}
	y := len(m.wholeBand())
	help := centredOn(w, h, m.helpOverPreview())
	return x < help.x || x >= help.x+help.w || y < help.y || y >= help.y+help.h
}

// spinnerInTitle is the column of a preview's box w wide that a mark that spins has in
// its title, false where the title has none.
func (m Model) spinnerInTitle(w int) (at int, ok bool) {
	s := m.rowOf(m.preview.session)
	state := m.titledState(s, w)
	if len(state) == 0 || !s.state().spins() {
		return 0, false
	}
	return w - ansi.StringWidth(titleEnd) - cellsOf(state) + ansi.StringWidth(titleGap), true
}

// WithStillMarks holds the marks that spin on their first frame.
func WithStillMarks(still bool) Option {
	return func(m *Model) { m.spinner.still = still }
}
