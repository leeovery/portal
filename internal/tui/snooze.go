package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/theme"
)

// SessionSnoozer puts a running session to sleep: it ends, and opening it
// makes it again.
type SessionSnoozer interface {
	// Work is whether anything in s is at work, which a snooze stops, so the
	// picker asks first, as it does where nothing can tell.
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

// askSnooze snoozes s, asking first while anything in it is at work, or where
// nothing can tell, as of one that isn't answering. One asleep is left as it is, and
// so is one on its way out, which is said. fromInside is the snooze key's ask, from
// inside the session, whose cancel goes back into it.
func (m Model) askSnooze(s Session, fromInside bool) (Model, tea.Cmd) {
	if m.sessionSnoozer == nil {
		return m, nil
	}
	if a := m.ending(s.Name, sleeps, dies); a != nil {
		return m.sayEnding(a)
	}
	if s.Asleep {
		return m, nil
	}
	work := m.sessionSnoozer.Work(s)
	if work == agents.NotAtWork {
		return m.snooze(s)
	}
	m.modal = modalSnooze
	m.pendingSnooze, m.pendingWork, m.snoozeFromInside = s, work, fromInside
	return m, nil
}

func (m Model) snooze(s Session) (Model, tea.Cmd) {
	snoozer := m.sessionSnoozer
	return m.actOn(&sessionAct{
		underWay: underWay{act: act{s.DisplayName(), "snoozing", "snoozed"}},
		session:  s, fate: sleeps, said: snoozedNotice(s),
	}, func() error { return snoozer.Snooze(s) })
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

// snoozeModalSpec asks about the session as the kill prompt does, titled in the
// attention colour and in no destructive one, since nothing is lost.
func snoozeModalSpec(s Session, work agents.Work, th theme.Theme, colourless bool) destructiveConfirmSpec {
	consequence := snoozeUntold
	if work == agents.AtWork {
		consequence = snoozeWorking
	}
	return destructiveConfirmSpec{
		header:       modalTitleIn(th.AccentAttention, snoozeTitleGlyph, snoozeTitle, th, colourless),
		targetName:   s.DisplayName(),
		harmless:     true,
		consequence:  consequence,
		confirmKey:   snoozeKeyConfirm,
		confirmLabel: snoozeLabel,
	}
}

func renderSnoozeModalOnClearedCanvas(s Session, work agents.Work, width, height int, th theme.Theme, colourless bool) string {
	return placeConfirmation(snoozeModalSpec(s, work, th, colourless), width, height, th, colourless)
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
