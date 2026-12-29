package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/theme"
)

// SessionSnoozer puts a running session to sleep: it ends, and opening it
// makes it again.
type SessionSnoozer interface {
	// Work is what a snooze of each of sessions would cut short now, in turn, so that
	// the picker asks first: of anything but agents.NotAtWork. It is asked on the
	// update loop, whose keys wait their turn meanwhile, so it answers within a second
	// for them all, whatever it reads.
	Work(sessions ...Session) []agents.Work
	// Snooze returns once s sleeps, or with why it doesn't, which is the user's to
	// read. asked is that the user was asked about what it cuts short: unasked, one
	// that has begun something since is left running, and that is why.
	Snooze(s Session, asked bool) error
}

const (
	snoozeTitleGlyph = "?"
	snoozeTitle      = "Snooze session?"
	snoozeWorking    = "Its agent is working. Snoozing stops it."
	snoozeUntold     = "Portal can't tell whether its agent is working. Snoozing stops it."
	snoozeRunsUntold = "Portal can't tell what's running. Snoozing ends it."
	snoozeKeyConfirm = "y"
	snoozeLabel      = "snooze"
)

func snoozedNotice(s Session) notice {
	return noticeOf("Snoozed ", s.DisplayName(), ". Open it to bring it back.")
}

// WithSessionSnoozer has the picker snooze a session through z. Without it, z
// does nothing.
func WithSessionSnoozer(z SessionSnoozer) Option {
	return func(m *Model) {
		m.sessionSnoozer = z
	}
}

// SnoozeAsk is what a snooze key asked for from inside a session: that Session be
// snoozed and, with ToShell, that the picker, up only to ask first, then quit.
type SnoozeAsk struct {
	Session string
	ToShell bool
}

// WithSnoozeAsk snoozes the session a snooze key asked to from inside it, as z
// does, once its row is listed.
func WithSnoozeAsk(ask SnoozeAsk) Option {
	return func(m *Model) {
		m.snoozeAsk = ask
	}
}

func (m Model) handleSnoozeKey() (tea.Model, tea.Cmd) {
	if m.multiSelectMode {
		return m.actOnPicked(snoozeKey)
	}
	si, ok := m.chosenSession()
	if !ok {
		return m, nil
	}
	return m.askSnooze(si.Session, SnoozeAsk{})
}

// askSnooze snoozes s, asking first of one with anything to cut short, or that
// nothing can tell of, as of one that isn't answering. One asleep is left as it is,
// and so is one on its way out, which is said. by is the snooze key's ask, from inside
// the session, whose cancel goes back into it.
func (m Model) askSnooze(s Session, by SnoozeAsk) (Model, tea.Cmd) {
	if m.sessionSnoozer == nil {
		return m, nil
	}
	if a := m.ending(s.Name, snoozeKey); a != nil {
		return m.sayEnding(a)
	}
	if s.Asleep {
		return m, nil
	}
	work := m.sessionSnoozer.Work(s)[0]
	if work == agents.NotAtWork {
		return m.snooze(s, by, false)
	}
	m.modal = modalSnooze
	m.pendingSnooze, m.pendingWork, m.pendingAsk = s, work, by
	return m, nil
}

func (m Model) snooze(s Session, by SnoozeAsk, asked bool) (Model, tea.Cmd) {
	a := snoozeOf(m.sessionSnoozer, s, asked)
	a.keeps, a.said = by.Session != "", snoozedNotice(s)
	return m.actOn(a)
}

func snoozeOf(z SessionSnoozer, s Session, asked bool) *sessionAct {
	return actOf(s, "snoozing", "snoozed", sleeps, func() error { return z.Snooze(s, asked) })
}

// Snooze is u with s being snoozed through z too, with no picker, and whether it is:
// one a picker would ask about first is left for that to.
func (u Unfinished) Snooze(z SessionSnoozer, s Session) (Unfinished, bool) {
	if z.Work(s)[0] != agents.NotAtWork {
		return u, false
	}
	a := snoozeOf(z, s, false)
	a.said = snoozedNotice(s)
	a.begin(lastOn(u.acts, s.Name), a.do)
	return Unfinished{acts: append(slices.Clone(u.acts), a), left: SeeThroughWait}, true
}

// applySnoozeAsk snoozes the session a snooze key asked to as the list is first
// drawn, its row taking the cursor first. A session no longer listed is gone, and
// nothing is said of it.
func (m *Model) applySnoozeAsk() tea.Cmd {
	ask := m.snoozeAsk
	m.snoozeAsk = SnoozeAsk{}
	if ask.Session == "" {
		return nil
	}
	var cmd tea.Cmd
	if s, ok := m.landingRow(ask.Session); ok {
		*m, cmd = m.askSnooze(s, ask)
	}
	if m.modal != modalSnooze {
		*m, cmd = m.after(ask, cmd)
	}
	return cmd
}

// longestProgram is the most cells a program's name takes in the question, so that
// a long one leaves it on a phone.
const longestProgram = 32

// snoozeCosts is what a snooze that would cut work short, or may, is said to cost,
// in rows no wider than width.
func snoozeCosts(work agents.Work, width int) string {
	switch {
	case work == agents.AtWork:
		return snoozeWorking
	case work == agents.WorkUntold:
		return snoozeUntold
	case work.Program == "":
		return snoozeRunsUntold
	}
	return cutCells(work.Program, min(longestProgram, width), "…") + programDoes(work) + ". Snoozing ends it."
}

// programDoes is what is said after the name of work's program.
func programDoes(work agents.Work) string {
	if work.Suspended {
		return " is suspended"
	}
	return " is running"
}

// after goes where the ask by goes once nothing is left to ask of it: nowhere, cmd
// left to run, or to the shell.
func (m Model) after(by SnoozeAsk, cmd tea.Cmd) (Model, tea.Cmd) {
	if by.ToShell {
		return m.quit()
	}
	return m, cmd
}

// snoozeModalSpec asks about the session as the kill prompt does, titled in the
// attention colour and in no destructive one, since nothing is lost.
func snoozeModalSpec(s Session, work agents.Work, width int, th theme.Theme, colourless bool) destructiveConfirmSpec {
	return destructiveConfirmSpec{
		header:       modalTitleIn(th.AccentAttention, snoozeTitleGlyph, snoozeTitle, th, colourless),
		targetName:   s.DisplayName(),
		harmless:     true,
		consequence:  snoozeCosts(work, promptRoom(destructiveBodyWidth, width)),
		confirmKey:   snoozeKeyConfirm,
		confirmLabel: snoozeLabel,
	}
}

func renderSnoozeModalOnClearedCanvas(s Session, work agents.Work, width, height int, th theme.Theme, colourless bool) string {
	return placeConfirmation(snoozeModalSpec(s, work, width, th, colourless), width, height, th, colourless)
}

func (m Model) updateSnoozeModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	s, by := m.pendingSnooze, m.pendingAsk
	switch {
	case isRuneKey(keyMsg, snoozeKeyConfirm):
		m, cmd := m.closeSnooze().snooze(s, by, true)
		return m.after(by, cmd)
	case keyIsCode(keyMsg, tea.KeyEscape) && by.Session != "":
		// Cancel puts the user back where they were: in the session.
		return m.closeSnooze().openSession(s.Name)
	case keyIsCode(keyMsg, tea.KeyEscape):
		return m.closeSnooze(), nil
	}
	return m, nil
}

func (m Model) closeSnooze() Model {
	m.modal = modalNone
	m.pendingSnooze, m.pendingAsk = Session{}, SnoozeAsk{}
	return m
}
