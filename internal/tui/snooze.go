package tui

import (
	"slices"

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
	// that has begun something since is left running, and that is why. It is an EndedError
	// where s has ended all the same.
	Snooze(s Session, asked bool) error
}

// EndedError is why a session that a snooze ended isn't known to be asleep, so it may
// never be opened again.
type EndedError struct{ Err error }

func (e EndedError) Error() string { return e.Err.Error() }

func (e EndedError) Unwrap() error { return e.Err }

// WithSessionSnoozer has the picker snooze a session that runs through z. Without it, z
// does nothing to one.
func WithSessionSnoozer(z SessionSnoozer) Option {
	return func(m *Model) {
		m.sessionSnoozer = z
	}
}

// handleSnoozeKey snoozes the sessions picked or the one highlighted, or wakes what sleeps
// of either, each as the user saw it in seen.
func (m Model) handleSnoozeKey(seen picture) (tea.Model, tea.Cmd) {
	next, cmd := m.snoozesHere(seen)
	next.restActed(snoozeKey, m)
	return next, cmd
}

func (m Model) snoozesHere(seen picture) (Model, tea.Cmd) {
	if m.multiSelectMode {
		return m.actOnPicked(func(m Model, picked []Session) (Model, tea.Cmd) { return m.snoozePicked(seen, picked) })
	}
	si, ok := m.chosenFor(snoozeKey)
	if !ok {
		return m, nil
	}
	return m.snoozeOrWake(seen, si.Session)
}

// snoozeOrWake snoozes s, where the user saw it running, and otherwise wakes it.
func (m Model) snoozeOrWake(seen picture, s Session) (Model, tea.Cmd) {
	if seen.sawAsleep(s) {
		return m.wake(s)
	}
	return m.askEnd(snoozing, s, SessionAsk{})
}

// snoozePicked snoozes those of picked the user saw running, asking first of more than
// one, or, where they saw each asleep, wakes them all.
func (m Model) snoozePicked(seen picture, picked []Session) (Model, tea.Cmd) {
	running := slices.DeleteFunc(slices.Clone(picked), seen.sawAsleep)
	switch {
	case len(picked) == 1:
		return m.snoozeOrWake(seen, picked[0])
	case len(running) == 0:
		return m.wakeAll(picked)
	}
	return m.askSeveral(snoozing, running)
}
