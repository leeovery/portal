package tui

import (
	"cmp"
	"slices"

	tea "charm.land/bubbletea/v2"
)

// SessionRestorer brings the session s back, asleep or killed, making it again under its
// name. A session found running already is no failure. Its error is the user's
// to read.
type SessionRestorer interface {
	BringBack(s Session) error
	// Wake is BringBack of an asleep session that nobody is about to open: it returns as
	// soon as that runs.
	Wake(s Session) error
}

// WithSessionRestorer has the picker bring a session back through r as it is opened,
// asleep or killed, or woken by z. Without it, one asleep opens as a running one does and
// can't be woken, and one killed doesn't open.
func WithSessionRestorer(r SessionRestorer) Option {
	return func(m *Model) {
		m.sessionRestorer = r
	}
}

// broughtBackMsg is the end of bringing back the session name, which an open asked for.
type broughtBackMsg struct {
	gen  uint64
	name string
	err  error
}

// bringBack makes the session s again, off the update loop, which a
// restore under way elsewhere would hold.
func (m Model) bringBack(s Session) (tea.Model, tea.Cmd) {
	restorer := m.sessionRestorer
	return m.beginOpen(s.Name, func(gen uint64) tea.Msg {
		return broughtBackMsg{gen: gen, name: s.Name, err: restorer.BringBack(s)}
	})
}

// landBroughtBack attaches the session an open brought back, or has why it
// couldn't be told, with the rows read again. Once the user has moved on it says
// nothing: one that comes back runs all the same, and its row shows which it is.
func (m Model) landBroughtBack(msg broughtBackMsg) (tea.Model, tea.Cmd) {
	if !m.landOpen(msg.gen) {
		return m, m.fetchSessionsCmd()
	}
	if msg.err != nil {
		m.failedToOpen(msg.name, msg.err)
		return m, m.fetchSessionsCmd()
	}
	m.selected = msg.name
	return m.quit()
}

// rowOf is the row of the session name as last listed, and the zero Session
// when it has none.
func (m Model) rowOf(name string) Session {
	i := slices.IndexFunc(m.sessions, func(s Session) bool { return s.Name == name })
	if i < 0 {
		return Session{}
	}
	return m.sessions[i]
}

// calledOnRow is what its row calls the session name, or its name once it has none.
func (m Model) calledOnRow(name string) string { return cmp.Or(m.rowOf(name).DisplayName(), name) }

// bringsBack is whether opening the session s, by its name, is bringing it back first. One
// killed is no session to open by its name: only openRow brings that back.
func (m Model) bringsBack(s Session) bool {
	return s.Asleep && m.sessionRestorer != nil
}

// openRow opens the session s for its user, on its own row. It is the one way back for one
// that was killed.
func (m Model) openRow(s Session) (tea.Model, tea.Cmd) {
	if !s.killed() {
		return m.openSession(s.Name)
	}
	if a := m.ending(s.Name, openKeyGlyph); a != nil {
		return m.sayEnding(a)
	}
	if m.sessionRestorer == nil {
		return m, nil
	}
	return m.bringBack(s)
}
