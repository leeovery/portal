package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
)

// snoozeLook is a snooze waiting on a look at what its session runs, taken off the
// update loop. Whatever comes meanwhile waits its turn behind it, so a key pressed
// after the snooze key means what it would had the look taken no time.
type snoozeLook struct {
	session    Session
	fromInside bool
	// waiting is each message come since, in order.
	waiting []tea.Msg
	// before is the picker as it stood when the snooze was asked for, which goes on
	// being drawn: what comes of the look is the rest of what the asking did. Asked
	// from inside the session, that is one yet to show its list.
	before *Model
}

// snoozeLookMsg is what a snooze of the session looked at would cut short.
type snoozeLookMsg struct{ work agents.Work }

func (m Model) lookBeforeSnooze(s Session, fromInside bool) (Model, tea.Cmd) {
	before := m
	m.snoozeLook = &snoozeLook{session: s, fromInside: fromInside, before: &before}
	return m, m.lookForWork(s)
}

func (m Model) lookForWork(s Session) tea.Cmd {
	snoozer := m.sessionSnoozer
	return func() tea.Msg { return snoozeLookMsg{snoozer.Work(s)} }
}

// waits has msg wait behind the look under way, false for the look's own end, and
// with none.
func (m *Model) waits(msg tea.Msg) bool {
	if _, end := msg.(snoozeLookMsg); end || m.snoozeLook == nil {
		return false
	}
	look := *m.snoozeLook
	look.waiting = append(slices.Clone(look.waiting), msg)
	m.snoozeLook = &look
	return true
}

// takeWaiting takes in, in turn, what waited behind the look that has just ended. A
// snooze among it begins another, which the rest then waits behind.
func (m Model) takeWaiting(waited []tea.Msg) (Model, tea.Cmd) {
	var cmds []tea.Cmd
	for _, msg := range waited {
		next, cmd := m.Update(msg)
		m = next.(Model)
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

// beganLook reports whether a look has begun since was, the picker as it stood when
// the message that began it came, which goes on being drawn.
func (m *Model) beganLook(was Model) bool {
	if m.snoozeLook == nil {
		return false
	}
	m.snoozeLook.before = &was
	return true
}
