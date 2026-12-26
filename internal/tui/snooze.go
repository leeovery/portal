package tui

import (
	"maps"
	"slices"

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
	// Snooze begins snoozing s as it is called, so a picker that quits or
	// attaches meanwhile leaves none undone, and returns at once: result waits
	// for its end. Its error is the user's to read.
	Snooze(s Session) (result func() error)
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

// snoozedMsg is the end of snoozing the session name, and the listing taken
// after it.
type snoozedMsg struct {
	name    string
	listing SessionsMsg
}

func (m Model) handleSnoozeKey() (tea.Model, tea.Cmd) {
	si, ok := m.chosenSession()
	if !ok {
		return m, nil
	}
	return m.askSnooze(si.Session, false)
}

// snoozable reports whether s is one to snooze: neither asleep nor on its way there.
func (m Model) snoozable(s Session) bool { return !s.Asleep && !m.snoozing[s.Name] }

// askSnooze snoozes s, asking first while anything in it is at work, or where
// nothing can tell, as of one that isn't answering. One asleep, or already being
// snoozed, is left as it is. fromInside is the snooze key's ask,
// from inside the session, whose cancel goes back into it.
func (m Model) askSnooze(s Session, fromInside bool) (Model, tea.Cmd) {
	if m.sessionSnoozer == nil || !m.snoozable(s) {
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

// snooze begins snoozing s, the cursor moving on from it to the next session at
// once, and reads the rows again once it ends, whatever its outcome. A cursor that
// left s already, as s went from behind the prompt, stays where it is.
func (m Model) snooze(s Session) (Model, tea.Cmd) {
	if m.snoozing == nil {
		m.snoozing = map[string]bool{}
	}
	m.snoozing[s.Name] = true
	if idOf(m.highlighted()) == (lineID{lineSession, s.Name}) {
		m.step(pastSnoozed)
	}
	result := m.sessionSnoozer.Snooze(s)
	return m, func() tea.Msg {
		err := result()
		listing := m.readListing()
		listing.actionErr = err
		listing.actionDone = snoozedNotice(s)
		return snoozedMsg{name: s.Name, listing: listing}
	}
}

func (m Model) landSnoozed(msg snoozedMsg) (Model, tea.Cmd) {
	delete(m.snoozing, msg.name)
	return m.applySessionsMsg(msg.listing)
}

// Snoozing is each session whose snooze hasn't been seen to end: with the picker
// closed, those whose outcome it never said.
func (m Model) Snoozing() []string { return slices.Sorted(maps.Keys(m.snoozing)) }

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
