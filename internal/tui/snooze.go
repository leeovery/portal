package tui

import (
	"fmt"
	"maps"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/theme"
)

// SessionSnoozer puts a running session to sleep: it ends, and opening it
// makes it again.
type SessionSnoozer interface {
	// Working reports whether the session's agent is working, which a snooze
	// stops, so the picker asks first.
	Working(s Session) bool
	// Snooze begins snoozing s as it is called, so a picker that quits or
	// attaches meanwhile leaves none undone, and returns at once: result waits
	// for its end. Its error is the user's to read.
	Snooze(s Session) (result func() error)
}

const (
	snoozeTitleGlyph = "?"
	snoozeTitle      = "Snooze session?"
	snoozeWorking    = "Its agent is working. Snoozing stops it."
	snoozeUntold     = "It isn't answering, so Portal can't tell whether its agent is working. Snoozing stops it."
	snoozeKeyConfirm = "y"
	snoozeLabel      = "snooze"
)

func snoozedNotice(s Session) notice {
	return notice{text: fmt.Sprintf("Snoozed %s. Open it to bring it back.", s.DisplayName()), label: s.DisplayName()}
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

// askSnooze snoozes s, asking first while its agent is working, or where the
// listing got no answer from s, and so can't say. One asleep, or already being
// snoozed, is left as it is. fromInside is the snooze key's ask,
// from inside the session, whose cancel goes back into it.
func (m Model) askSnooze(s Session, fromInside bool) (Model, tea.Cmd) {
	switch {
	case m.sessionSnoozer == nil, s.Asleep, m.snoozing[s.Name]:
		return m, nil
	case s.NotAnswering, m.sessionSnoozer.Working(s):
		m.modal = modalSnooze
		m.pendingSnooze, m.snoozeFromInside = s, fromInside
		return m, nil
	}
	return m.snooze(s)
}

// snooze begins snoozing s, the cursor moving on to the next session at once,
// and reads the rows again once it ends, whatever its outcome.
func (m Model) snooze(s Session) (Model, tea.Cmd) {
	if m.snoozing == nil {
		m.snoozing = map[string]bool{}
	}
	m.snoozing[s.Name] = true
	m.moveCursorPast()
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

// moveCursorPast moves the cursor to the next session below; with none below,
// it stays.
func (m *Model) moveCursorPast() {
	rows := m.sessionList.VisibleItems()
	for i := m.sessionList.Index() + 1; i < len(rows); i++ {
		if _, ok := rows[i].(SessionItem); ok {
			m.sessionList.Select(i)
			return
		}
	}
}

// applySnoozeAsk snoozes the session the snooze key asked to as the first
// listing lands, its row taking the cursor first. A session no longer listed is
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
func snoozeModalSpec(s Session, th theme.Theme, colourless bool) destructiveConfirmSpec {
	consequence := snoozeWorking
	if s.NotAnswering {
		consequence = snoozeUntold
	}
	return destructiveConfirmSpec{
		header:       modalTitleIn(th.AccentAttention, snoozeTitleGlyph, snoozeTitle, th, colourless),
		targetRows:   accentNameRows(s.DisplayName(), th, colourless),
		consequence:  consequence,
		confirmKey:   snoozeKeyConfirm,
		confirmLabel: snoozeLabel,
	}
}

func renderSnoozeModalOnClearedCanvas(s Session, width, height int, th theme.Theme, colourless bool) string {
	return placeModal(destructiveConfirmLayout(snoozeModalSpec(s, th, colourless), th, colourless), 0, width, height, th, colourless)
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
