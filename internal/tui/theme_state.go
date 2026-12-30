package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

// A different fact from the answer in force: a constant launch retains a reply
// without ever turning it into an answer, which is what lets a mid-session
// conversion classify a terminal this launch asked no question of.
type terminalReply struct {
	// Tracked rather than inferred from a non-empty Model.originalBg: a
	// no-answer-shaped reply leaves the hex empty while still being an answer.
	arrived bool
	member  theme.Member
}

// IsDark is nil-safe, so a no-answer-shaped reply is an arrival classified dark.
func terminalReplyFrom(msg tea.BackgroundColorMsg) terminalReply {
	if msg.IsDark() {
		return terminalReply{arrived: true, member: theme.MemberDark}
	}
	return terminalReply{arrived: true, member: theme.MemberLight}
}

func (r terminalReply) answer() theme.Member {
	if !r.arrived {
		return theme.MemberDark
	}
	return r.member
}

// themeState outlives any one panel open, unlike themePanel.
type themeState struct {
	// Zero value is the "nothing was injected" sentinel. Never what is rendered —
	// the palette in force is active.
	nomination theme.Nomination

	// A construction-time snapshot, never refreshed: re-reading config.json would let
	// another instance's commit change what this panel shows.
	keys theme.RawKeys

	// Nil makes `t` a silent no-op.
	source ThemeSource

	// Nil is the ordinary unwired state, so every call site must nil-guard.
	persister ThemePersister

	gate appearanceGate

	// Zero value is the standing no-answer fallback, established through
	// adoptGateAnswer / adoptRetainedReply rather than decided at each reader.
	canvasMode theme.Member

	// New seeds this with the dark built-in before the options apply — an empty
	// Theme renders silently colourless rather than failing.
	active theme.Theme

	// profile is the colours the terminal draws in, unknown until it is told of, and
	// faintTint whether active's tint is then too faint to tell the highlighted row by.
	profile   colorprofile.Profile
	faintTint bool

	// Frozen when the gate resolves and never moved with active: the canvas-echo
	// guard must compare against the canvas in force during the startup window,
	// not whatever theme is active at exit. Empty until then — a no-op set-back.
	startupCanvasHex string

	reply terminalReply

	// tellsTurns is whether the terminal is known to say when it turns between light
	// and dark: it has said that it knows the mode, or has told of a turn.
	tellsTurns bool

	// question is the last one a report had the picker ask, zero for none.
	question askedAgain

	// Runs from a failed write until a later commit succeeds or the close-time
	// report discharges it — longer than the message line, which dies on the next
	// keypress. It lives here because it must
	// outlive the panel struct the close discards.
	commitFailed bool

	// Capture-only seeds: no-ops at their zero values, never set in production.

	// Placement only — applying the seeded row's palette would make
	// `capturetool --theme` inert on the frames a drop-in author most wants to check.
	initialCursor string

	// Both halves of the report are seeded because their lifetimes differ.
	initialCommitFailed bool
}

// The gate's resolution and the terminal's reply are not interchangeable: on a
// never-armed gate the resolution is a standing fallback, not a terminal fact.
func (s themeState) inForceMode() theme.Member {
	return s.canvasMode
}

func (s *themeState) adoptGateAnswer() {
	s.canvasMode = s.gate.appearance
}

// For the mid-session constant → adaptive conversion and a terminal that has turned:
// the answer comes from the reply already in hand — no new query, no new race, the gate
// untouched.
func (s *themeState) adoptRetainedReply() {
	s.canvasMode = s.reply.answer()
}

// askedAgain is a question of the terminal's background asked since the picker's first.
type askedAgain struct {
	// said is what the report that prompted it said, and at when that was.
	said theme.Member
	at   time.Time
	// over is the canvas the terminal then had for its background, none before the first
	// paint.
	over string
}

// ownReports is how long after a question a report that says what the last did is taken
// for the question's own doing. tmux before 3.7 reports each background set in a pane, so
// a question for each of those would never end.
const ownReports = time.Second

// terminalReports has the terminal asked what its background is now. A report says only
// that something changed: Ghostty tells of each turn of the system, though its own theme
// be dark both ways. Those that report have their new colours by the time they do, so one
// question is enough.
//
// Before the first paint it is asked too, though the picker's first question is still
// open. The answer to that may come after the gate has given up on it, and then paints
// nothing.
func (m *Model) terminalReports(said theme.Member) tea.Cmd {
	s := &m.themeState
	s.tellsTurns = true
	if m.colourless || said == s.question.said && m.clock().Sub(s.question.at) < ownReports {
		return nil
	}
	s.question.said, s.question.at = said, m.clock()
	if !m.modeResolved() {
		return tea.RequestBackgroundColor
	}
	return m.askPastCanvas()
}

// pastCanvas asks a terminal for its own background past the canvas it is, which it then
// has again: one write, so that nothing is drawn between.
type pastCanvas string

func (canvas pastCanvas) String() string {
	return ansi.ResetBackgroundColor + ansi.RequestBackgroundColor + ansi.SetBackgroundColor(string(canvas))
}

func (m *Model) askPastCanvas() tea.Cmd {
	s := &m.themeState
	s.question.over = s.active.Canvas.Value
	return tea.Raw(pastCanvas(s.question.over))
}

// questionWritten asks again where the canvas changed while the question was on its way,
// since it has just had the terminal put the old one back, which nothing else would undo.
func (m *Model) questionWritten(msg tea.RawMsg) tea.Cmd {
	canvas, asked := msg.Msg.(pastCanvas)
	if !asked || string(canvas) == m.themeState.active.Canvas.Value {
		return nil
	}
	return m.askPastCanvas()
}

// answeredAgain takes in any answer after the first. A terminal answers in order, so the
// first to come is the picker's first question's, however late, and the last is the
// newest. One that is the canvas is of a terminal that ignored the reset, and says
// nothing, as does one with no question asked for it.
func (m *Model) answeredAgain(msg tea.BackgroundColorMsg) tea.Cmd {
	s := &m.themeState
	if s.question.at.IsZero() || msg.Color == nil || sameHexColour(msg.String(), s.question.over) {
		return nil
	}
	s.reply = terminalReplyFrom(msg)
	return m.terminalTurned(s.reply.member)
}

// terminalTurned acts on the terminal's background being light or dark now, and is the
// one place that does. The answer to the picker's first question never comes here: it
// settles the first paint, or comes too late to. Themes being tried on are left up, since
// closing the panel paints the mode then in force.
func (m *Model) terminalTurned(member theme.Member) tea.Cmd {
	s := &m.themeState
	if member == s.inForceMode() {
		return nil
	}
	s.adoptRetainedReply()
	if m.hasNomination() && !m.themePanel.open {
		m.ApplyTheme(s.nomination.Select(member))
	}
	return nil
}

// followTerminal asks the terminal to say when it turns between light and dark. Under
// NO_COLOR nothing would come of it.
func (m Model) followTerminal() tea.Cmd {
	if m.colourless {
		return nil
	}
	return tea.Raw(ansi.SetModeLightDark)
}

// takeInModeReport learns whether the terminal knows the mode followTerminal set, which
// says how its background is to be given back. Some terminals print part of a question
// about a mode, so this one waits for the answer to Bubble Tea's own, which it asks only
// where that is safe.
func (m *Model) takeInModeReport(msg tea.ModeReportMsg) tea.Cmd {
	switch msg.Mode {
	case ansi.ModeSynchronizedOutput:
		if !m.colourless && !m.leaving {
			return tea.Raw(ansi.RequestModeLightDark)
		}
	case ansi.ModeLightDark:
		m.themeState.tellsTurns = m.themeState.tellsTurns || msg.Value.IsSet()
	}
	return nil
}

func (m *Model) armAppearanceDetection() {
	m.themeState.gate.arm()
	m.syncResolvedMode()
}

func (m Model) modeResolved() bool {
	return m.themeState.gate.resolved()
}

func (m Model) hasNomination() bool {
	return !m.themeState.nomination.IsZero()
}

// With no nomination injected the active palette is left at New's dark seed —
// selecting from an empty nomination would hand back the zero Theme.
func (m *Model) syncResolvedMode() {
	m.themeState.adoptGateAnswer()
	if m.hasNomination() {
		m.themeState.active = m.themeState.nomination.Select(m.themeState.inForceMode())
	}
	m.captureStartupCanvasHex()
	m.applyCanvasMode()
}

// Retains the canvas of the theme the gate selected, for the exit-time
// canvas-echo guard. While the window is open nothing has painted, so it is empty.
func (m *Model) captureStartupCanvasHex() {
	if !m.themeState.gate.resolved() {
		m.themeState.startupCanvasHex = ""
		return
	}
	m.themeState.startupCanvasHex = m.themeState.active.Canvas.Value
}

// The restyle and nothing else: it must not rebuild the session list (too heavy
// for the arrow-preview path), read a file, or write startupCanvasHex, which is
// frozen at gate resolution — moving it would stick the wrong colour in the
// user's terminal on exit.
func (m *Model) ApplyTheme(th theme.Theme) {
	m.themeState.active = th
	m.applyCanvasMode()
}

// Re-points every colour-bearing value assigned once rather than re-derived per
// frame; anything caching a colour needs a line here or it silently keeps the
// previous theme's. Deliberately excluded: startupCanvasHex (see ApplyTheme).
func (m *Model) applyCanvasMode() {
	m.themeState.faintTint = !m.themeState.active.TintTells(m.themeState.profile)
	m.applyThemePanelCanvasMode()
}
