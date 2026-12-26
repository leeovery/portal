package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
)

// SessionCreatedMsg is a session made. start is the card's own number for the one
// it asked for, zero for one asked for elsewhere.
type SessionCreatedMsg struct {
	SessionName string
	start       uint64
}

type sessionCreateErrMsg struct {
	Err   error
	start uint64
}

// landCreated attaches the session made. One the user has turned their back on
// runs all the same, and is listed.
func (m Model) landCreated(msg SessionCreatedMsg) (Model, tea.Cmd) {
	if msg.start != 0 && !m.startWanted(msg.start) {
		return m, m.fetchSessionsCmd()
	}
	m.selected, m.listErr = msg.SessionName, nil
	return m, tea.Quit
}

// mintFailed answers a mint that failed. A failure that is a fatal, a session
// the backend made speaking a protocol Portal can't talk to, ends the run on
// the error frame, as one bootstrap's fatal does: any later mint would fail
// alike. The frame keeps the steps a loading page ran, and shows the fatal
// alone where none did. Any other failure leaves the picker open, saying it, and
// the card that asked takes keys again.
func (m Model) mintFailed(err error, start uint64) (Model, tea.Cmd) {
	if m.createFatal != nil {
		if fatal := m.createFatal(err); fatal != nil {
			m.activePage = PageLoading
			return m.enterFatal(0, fatal.Error(), fatal)
		}
	}
	if m.startWanted(start) {
		m.newSession.start = startAsked{}
	}
	cmd := m.sayFailed(fmt.Errorf(MintFailedFlash, err)) //nolint:staticcheck // user-facing message
	return m, cmd
}

// MintFailedFlash is the flash of a mint that failed for a reason that is no
// fatal, the failure in place of its verb.
const MintFailedFlash = "Portal couldn't start that session: %v"

func (m Model) mintSession(dir string, start uint64) tea.Cmd {
	return func() tea.Msg {
		name, err := m.sessionCreator.CreateFromDir(dir, m.command)
		if err != nil {
			return sessionCreateErrMsg{Err: err, start: start}
		}
		return SessionCreatedMsg{SessionName: name, start: start}
	}
}
