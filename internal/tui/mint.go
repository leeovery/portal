package tui

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
)

// SessionCreatedMsg is a session made. start is the card's own number for the one
// it asked for, zero for one asked for elsewhere.
type SessionCreatedMsg struct {
	SessionName string
	start       uint64
	begun       *underWay
}

type sessionCreateErrMsg struct {
	Err   error
	start uint64
	begun *underWay
}

// landCreated attaches the session made. One the user has turned their back on
// runs all the same, and is listed.
func (m Model) landCreated(msg SessionCreatedMsg) (Model, tea.Cmd) {
	m.startEnded(msg.begun)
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
// the card that asked takes keys again. One the user has turned their back on is
// said until it is told, as a save's is.
func (m Model) mintFailed(msg sessionCreateErrMsg) (Model, tea.Cmd) {
	m.startEnded(msg.begun)
	if m.createFatal != nil {
		if fatal := m.createFatal(msg.Err); fatal != nil {
			m.activePage = PageLoading
			return m.enterFatal(0, fatal.Error(), fatal)
		}
	}
	err := notStarted(msg.Err)
	if msg.start != 0 {
		if !m.startWanted(msg.start) {
			m.failures.add(err)
			return m, nil
		}
		m.newSession.start = startAsked{}
	}
	cmd := m.sayFailed(err)
	return m, cmd
}

// MintFailedFlash is the flash of a mint that failed for a reason that is no
// fatal, the failure in place of its verb.
const MintFailedFlash = "Portal couldn't start that session: %v"

func notStarted(err error) error {
	return fmt.Errorf(MintFailedFlash, err) //nolint:staticcheck // user-facing message
}

// mintSession starts a session in dir. It begins at once, and is seen through
// though the picker closes, so none is left half made.
func (m *Model) mintSession(dir string, start uint64) tea.Cmd {
	creator, command := m.sessionCreator, m.command
	var name string
	begun := &underWay{act: act{"a session in " + oneLine(m.shortDir(dir)), "starting", "started"}}
	var failure error
	begun.begin(nil, func() error {
		if name, failure = creator.CreateFromDir(dir, command); failure != nil {
			return notStarted(failure)
		}
		return nil
	})
	m.starts = append(slices.Clone(m.starts), begun)
	return func() tea.Msg {
		<-begun.ended
		if failure != nil {
			return sessionCreateErrMsg{Err: failure, start: start, begun: begun}
		}
		return SessionCreatedMsg{SessionName: name, start: start, begun: begun}
	}
}

// startEnded has the end of a start the picker began taken in, and so its to tell.
func (m *Model) startEnded(begun *underWay) {
	m.starts = slices.DeleteFunc(slices.Clone(m.starts), func(u *underWay) bool { return u == begun })
}
