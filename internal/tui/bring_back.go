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
// restore under way elsewhere would hold. One on its way back already goes on.
func (m Model) bringBack(s Session) (tea.Model, tea.Cmd) {
	back, left := m.replaceOpen(s.Name)
	if back == nil {
		back = &bringing{session: s}
		restorer := m.sessionRestorer
		back.begin(nil, func() error {
			made, err := restorer.BringBack(s)
			if made {
				back.made = s.Name
			}
			return err
		})
	}
	m, cmd := m.beginOpen(s.Name, func(gen uint64) tea.Msg {
		<-back.ended
		return broughtBackMsg{gen: gen, back: back}
	})
	m.opening.back = back
	return m, tea.Batch(cmd, left)
}

// landBroughtBack attaches the session an open brought back, or has why it
// couldn't be told, with the rows read again.
func (m Model) landBroughtBack(msg broughtBackMsg) (tea.Model, tea.Cmd) {
	if !m.landOpen(msg.gen) {
		return m, nil
	}
	name := msg.back.session.Name
	if msg.back.err != nil {
		m.opening.back = nil
		m.failedToOpen(name, msg.back.err)
		return m, m.fetchSessionsCmd()
	}
	m.selected = name
	return m.quit()
}

// A session an open made waits for its user's terminal. So once they have left that open
// what it was bringing back goes on as a wake, in which something stands in for them.
// Whether they have is judged by wakeLeft while the picker is up, and by SeeThrough as it
// closes, however it does.

// wakeLeft is leave where the open has been dropped.
func (m *Model) wakeLeft() tea.Cmd {
	if m.opening.back == nil || m.opening.name != "" || m.leaving {
		return nil
	}
	return m.awaitAct(m.leave())
}

// leave has what the open was bringing back go on without its user. They asked for no
// wake, so one that fails is told of nowhere: its row shows it asleep.
func (m *Model) leave() *sessionAct {
	back, restorer := m.opening.back, m.sessionRestorer
	m.opening.back = nil
	a := actOf(back.session, "bringing back", "brought back", wakes, nil)
	a.left = back
	a.begin(nil, func() error {
		<-back.ended
		if back.made != "" && a.settled.CompareAndSwap(false, true) {
			restorer.Unopened(back.session)
		}
		return nil
	})
	m.acts = append([]*sessionAct{a}, m.acts...) // Before what was asked as it was left.
	return a
}

// replaceOpen has an open of the session name take the place of any other, and is what
// was bringing that session back already, left or not, nil for nothing.
func (m *Model) replaceOpen(name string) (back *bringing, left tea.Cmd) {
	if b := m.opening.back; b != nil && b.session.Name == name {
		back, m.opening.back = b, nil
	}
	m.acts = slices.DeleteFunc(slices.Clone(m.acts), func(a *sessionAct) bool {
		again := a.left != nil && a.session.Name == name && a.settled.CompareAndSwap(false, true)
		if again {
			back = a.left
		}
		return again
	})
	m.dropOpen()
	return back, m.wakeLeft()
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

// openRow opens the session s for its user, on its own row, or on the signpost that names
// it. It is the one way back for one that was killed.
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
