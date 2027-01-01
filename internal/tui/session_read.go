package tui

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
)

// SessionReader reads one session as the picker's rows show it. found is
// false for a session an attach of it would find gone; an error is a read
// that could tell neither.
type SessionReader interface {
	ReadSession(name string) (s Session, found bool, err error)
}

// WithSessionReader has the picker read one session afresh through reader:
// an open of a session its listing found not answering does, since a listing is read once and a session it
// caught not answering may answer a moment later.
func WithSessionReader(reader SessionReader) Option {
	return func(m *Model) {
		m.sessionReader = reader
	}
}

// openReadMsg is a fresh read of name, which an open asked for because the
// listing found it not answering.
type openReadMsg struct {
	gen     uint64
	name    string
	session Session
	found   bool
	err     error
}

// openSession picks the session name to attach once the picker ends. Every
// open of a listed session comes through here, but for one killed (openRow). One that is
// asleep is brought back first. One the listing found not answering is read again first, since
// the listing may be long out of date: a picker opened by a take lists its
// sessions as the taking terminal's take detaches every client of the session,
// its probe among them. With no reader to ask, it is refused on the listing's
// word. One on its way out is left to go, an open of it finding it gone.
func (m Model) openSession(name string) (tea.Model, tea.Cmd) {
	if a := m.ending(name, openKeyGlyph); a != nil {
		return m.sayEnding(a)
	}
	if row := m.rowOf(name); m.bringsBack(row) {
		return m.bringBack(row)
	}
	back, left := m.replaceOpen(name)
	if m.opensAtOnce(name) {
		m.opening.back, m.selected = back, name
		return m.quit()
	}
	if m.sessionReader == nil {
		return m.refuseNotAnswering(name)
	}
	reader := m.sessionReader
	m, cmd := m.beginOpen(name, func(gen uint64) tea.Msg {
		s, found, err := reader.ReadSession(name)
		return openReadMsg{gen: gen, name: name, session: s, found: found, err: err}
	})
	return m, tea.Batch(cmd, left)
}

// landOpenRead acts on the read an open asked for while that is still the
// user's, so a read landing after they moved on opens nothing. A session that
// answers is opened; so is one found gone, as an open of any row whose
// session has since ended is, which the attach reports. One that still gives
// no answer is refused, its row as the listing left it.
func (m Model) landOpenRead(msg openReadMsg) (tea.Model, tea.Cmd) {
	if !m.landOpen(msg.gen) {
		return m, nil
	}
	switch {
	case msg.err != nil:
		return m.refuseNotAnswering(msg.name)
	case msg.found && msg.session.NotAnswering:
		return m.refuseNotAnswering(msg.name)
	}
	m.selected = msg.name
	return m.quit()
}

// refuseNotAnswering has why the session name was not opened told.
func (m Model) refuseNotAnswering(name string) (tea.Model, tea.Cmd) {
	m.failedToOpen(name, fmt.Errorf("session %s is not answering; nothing was opened", m.calledOnRow(name)))
	return m, nil
}

// opensAtOnce reports whether the session name can be attached as it was
// listed: running, and answering. One not listed is taken as both, there being
// nothing to say otherwise.
func (m Model) opensAtOnce(name string) bool {
	row := m.rowOf(name)
	return !row.NotAnswering && !m.bringsBack(row)
}

// takeInRead puts a fresh read of one session into its row, so the row shows
// what the read found rather than what the last listing did. A session the
// listing doesn't hold gets no row: only a listing adds one. Only a listing counts
// the terminals too, so a row still running keeps what the last one found. It reports
// whether the row changed.
func (m *Model) takeInRead(s Session) bool {
	i := slices.IndexFunc(m.sessions, func(r Session) bool { return r.Name == s.Name })
	if i < 0 {
		return false
	}
	s.Attached = m.sessions[i].Attached && !s.notRunning() && !s.NotAnswering
	if m.sessions[i].same(s) {
		return false
	}
	// A copy, since earlier values of the model share the listing's array.
	m.sessions = slices.Clone(m.sessions)
	m.sessions[i] = s
	m.rebuildSessionList()
	return true
}
