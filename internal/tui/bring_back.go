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
	// BringBack brings s back to be opened, and reports whether it made it.
	BringBack(s Session) (made bool, err error)
	// Unopened has s, which BringBack made, go on without the terminal it waits for.
	Unopened(s Session)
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

// bringing is an open's bringing back of its session.
type bringing struct {
	underWay
	session Session
}

// broughtBackMsg is the end of what the open numbered gen was bringing back.
type broughtBackMsg struct {
	gen  uint64
	back *bringing
}

// bringBack makes the session s again, off the update loop, which a
// restore under way elsewhere would hold. Asked again meanwhile, it goes on.
func (m Model) bringBack(s Session) (tea.Model, tea.Cmd) {
	if m.opening.name == s.Name && m.opening.back != nil {
		return m, nil
	}
	restorer := m.sessionRestorer
	back := &bringing{session: s}
	back.begin(nil, func() error {
		made, err := restorer.BringBack(s)
		if made {
			back.made = s.Name
		}
		return err
	})
	next, cmd := m.beginOpen(s.Name, func(gen uint64) tea.Msg {
		<-back.ended
		return broughtBackMsg{gen: gen, back: back}
	})
	next.opening.back = back
	return next, cmd
}

// landBroughtBack attaches the session an open brought back, or has why it
// couldn't be told, with the rows read again. Once the user has moved on it is left
// (wakeLeft).
func (m Model) landBroughtBack(msg broughtBackMsg) (tea.Model, tea.Cmd) {
	if !m.landOpen(msg.gen) {
		return m, nil
	}
	m.opening.back = nil
	name := msg.back.session.Name
	if msg.back.err != nil {
		m.failedToOpen(name, msg.back.err)
		return m, m.fetchSessionsCmd()
	}
	m.selected = name
	return m.quit()
}

// wakeLeft has the session was's open was bringing back woken instead, where the user
// has left that open since, whatever took them from it: another open or the way out
// included. They asked for no wake, so one that fails is told of nowhere: its row
// shows it asleep.
func (m *Model) wakeLeft(was Model) tea.Cmd {
	left := was.opening.back
	landed := m.opening.gen == was.opening.gen && m.opening.back == nil
	stands := m.opening.back == left && m.opening.name != "" && !m.leaving
	if left == nil || landed || stands {
		return nil
	}
	if m.opening.back == left {
		m.opening.back = nil
	}
	restorer := m.sessionRestorer
	a := waking(left.session, func() error {
		if left.made != "" {
			restorer.Unopened(left.session)
		}
		return nil
	})
	a.begin(&left.underWay, a.do)
	m.acts = append([]*sessionAct{a}, m.acts...) // Before what was asked as it was left.
	return m.awaitAct(a)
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
