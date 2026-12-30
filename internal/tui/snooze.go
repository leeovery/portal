package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
)

// SessionSnoozer puts a running session to sleep: it ends, and opening it
// makes it again.
type SessionSnoozer interface {
	// Work is what ending each of sessions, a snooze or a kill, would cut short now, in
	// turn, so that the picker asks first: of anything but agents.NotAtWork. It is asked on
	// the update loop, whose keys wait their turn meanwhile, so it answers within a second
	// for them all, whatever it reads.
	Work(sessions ...Session) []agents.Work
	// Snooze returns once s sleeps, or with why it doesn't, which is the user's to
	// read. asked is that the user was asked about what it cuts short: unasked, one
	// that has begun something since is left running, and that is why.
	Snooze(s Session, asked bool) error
}

// WithSessionSnoozer has the picker snooze a session through z. Without it, z
// does nothing.
func WithSessionSnoozer(z SessionSnoozer) Option {
	return func(m *Model) {
		m.sessionSnoozer = z
	}
}

func (m Model) handleSnoozeKey() (tea.Model, tea.Cmd) {
	if m.multiSelectMode {
		return m.actOnPicked(snoozing)
	}
	si, ok := m.chosenSession()
	if !ok {
		return m, nil
	}
	return m.askEnd(snoozing, si.Session, SessionAsk{})
}
