package tui

import (
	tea "charm.land/bubbletea/v2"
)

// WithSearchDecision carries the classification a session search defers to the
// point the session list can answer for it. It is nil-tolerant: a nil fn
// leaves the seam inert and the loading page dismisses into the picker as it
// does for every other invocation.
func WithSearchDecision(fn func() (Session, error)) Option {
	return func(m *Model) {
		m.searchDecide = fn
	}
}

// SearchAttached reports whether the search decision named a session to attach
// rather than opening the picker.
func (m Model) SearchAttached() bool {
	return m.searchAttached
}

// SearchError is the failed session-list read the search decision answered
// with, nil otherwise. It is not a bootstrap fatal and takes no error frame.
func (m Model) SearchError() error {
	return m.searchErr
}

// searchDecisionMsg is the classification the dispatched closure answered with:
// a session to attach, the empty string for the picker, or a failed read.
// notBack is why the session it named, asleep, couldn't be brought back.
type searchDecisionMsg struct {
	name    string
	err     error
	notBack error
}

// searchDecisionCmd runs the classification off the update goroutine, and
// brings back the session it names when that one is asleep. The closure is
// supplied by the caller and reads the backend, so its duration is unbounded
// from here: running it inline would freeze the loading page — and its Ctrl-C
// — for as long as the sessions take to answer.
func (m Model) searchDecisionCmd() tea.Cmd {
	return func() tea.Msg {
		match, err := m.searchDecide()
		if match.killed() {
			match = Session{} // No session, to a search.
		}
		if err == nil && m.bringsBack(match) {
			_, notBack := m.sessionRestorer.BringBack(match)
			return searchDecisionMsg{name: match.Name, notBack: notBack}
		}
		return searchDecisionMsg{name: match.Name, err: err}
	}
}

// applySearchDecision acts on the answered classification: the picker quits without a
// picker frame for an attach or a read failure, and today's dismissal sequence
// for anything else, the picker telling why a match couldn't be brought back.
func (m Model) applySearchDecision(msg searchDecisionMsg) (Model, tea.Cmd) {
	m.searchDecide = nil
	m.searchDecideInFlight = false
	switch {
	case msg.err != nil:
		m.searchErr = msg.err
		return m.quit()
	case msg.notBack != nil:
		m.failures.add(FailureOf(msg.name, msg.notBack))
		return m.completeLoadingDismissal()
	case msg.name != "":
		m.selected = msg.name
		m.searchAttached = true
		return m.quit()
	}
	return m.completeLoadingDismissal()
}
