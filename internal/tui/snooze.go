package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/theme"
)

// SessionSnoozer puts a running session to sleep: it ends, and opening it
// makes it again.
type SessionSnoozer interface {
	// Work is what a snooze of s would cut short now, so that the picker asks first:
	// of anything but agents.NotAtWork. It reads the processes, so it is called off
	// the update loop, and answers within a second or so, whatever they do.
	Work(s Session) agents.Work
	// Snooze returns once s sleeps, or with why it doesn't, which is the user's to
	// read.
	Snooze(s Session) error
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

// WithSnoozeAsk snoozes the session the snooze key asked to from inside it, as
// z does, once its row is listed.
func WithSnoozeAsk(name string) Option {
	return func(m *Model) {
		m.snoozeAsk = name
	}
}

func (m Model) handleSnoozeKey() (tea.Model, tea.Cmd) {
	si, ok := m.chosenSession()
	if !ok {
		return m, nil
	}
	return m.askSnooze(si.Session, false)
}

// askSnooze snoozes s, asking first of one with anything to cut short, or that
// nothing can tell of, as of one that isn't answering. One asleep is left as it is,
// and so is one on its way out, which is said. fromInside is the snooze key's ask,
// from inside the session, whose cancel goes back into it.
func (m Model) askSnooze(s Session, fromInside bool) (Model, tea.Cmd) {
	if m.sessionSnoozer == nil {
		return m, nil
	}
	if a := m.ending(s.Name, snoozeKey); a != nil {
		return m.sayEnding(a)
	}
	if s.Asleep {
		return m, nil
	}
	return m.lookBeforeSnooze(s, fromInside)
}

// landSnoozeLook snoozes the session looked at, or asks about it.
func (m Model) landSnoozeLook(msg snoozeLookMsg) (Model, tea.Cmd) {
	look := m.snoozeLook
	m.snoozeLook = nil
	if msg.work == agents.NotAtWork {
		return m.snooze(look.session)
	}
	m.modal = modalSnooze
	m.pendingSnooze, m.pendingWork, m.snoozeFromInside = look.session, msg.work, look.fromInside
	return m, nil
}

func (m Model) snooze(s Session) (Model, tea.Cmd) {
	snoozer := m.sessionSnoozer
	a := actOf(s, "snoozing", "snoozed", sleeps)
	a.said = snoozedNotice(s)
	return m.actOn(a, func() error { return snoozer.Snooze(s) })
}

// applySnoozeAsk snoozes the session the snooze key asked to as the list
// is first drawn, its row taking the cursor first. A session no longer listed is
// gone, and nothing is said of it.
func (m *Model) applySnoozeAsk() tea.Cmd {
	name := m.snoozeAsk
	m.snoozeAsk = ""
	if name == "" {
		return nil
	}
	s, ok := m.landingRow(name)
	if !ok {
		return nil
	}
	var cmd tea.Cmd
	*m, cmd = m.askSnooze(s, true)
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
	program, does := cutCells(work.Program, min(longestProgram, width), "…"), "running"
	if work.Suspended {
		does = "suspended"
	}
	return program + " is " + does + ". Snoozing ends it."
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
	s, fromInside := m.pendingSnooze, m.snoozeFromInside
	switch {
	case isRuneKey(keyMsg, snoozeKeyConfirm):
		return m.closeSnooze().snooze(s)
	case keyIsCode(keyMsg, tea.KeyEscape) && fromInside:
		// Cancel puts the user back where they were: in the session.
		return m.closeSnooze().openSession(s.Name)
	case keyIsCode(keyMsg, tea.KeyEscape):
		return m.closeSnooze(), nil
	}
	return m, nil
}

func (m Model) closeSnooze() Model {
	m.modal = modalNone
	m.pendingSnooze, m.snoozeFromInside = Session{}, false
	return m
}
