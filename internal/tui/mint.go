package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
)

type SessionCreatedMsg struct {
	SessionName string
}

type sessionCreateErrMsg struct {
	Err error
}

func (m Model) createSession(dir string) (Model, tea.Cmd) {
	// The quit a fatal issues is asynchronous, so a keypress already queued can
	// still reach this: a session minted against a half-bootstrapped server is
	// exactly what the fatal exists to prevent.
	if m.fatalActive {
		return m, nil
	}
	if m.bootstrapInFlight() {
		// First stage wins: the band has already announced the pick, so a silent
		// re-target is worse than a keypress that visibly changes nothing.
		if m.stagedMint {
			return m, nil
		}
		m.stagedMint = true
		m.stagedMintDir = dir
		// The band is about to swap, and the Projects list budget is measured off
		// the rendered slot.
		m.resyncPageLayouts()
		return m, nil
	}
	return m, m.mintSession(dir)
}

// mintFailed answers a mint that failed. A failure that is a fatal, a session
// the backend made speaking a protocol Portal can't talk to, ends the run on
// the error frame, as one bootstrap's fatal does: any later mint would fail
// alike. The frame keeps the steps a loading page ran, and shows the fatal
// alone where none did. Any other failure is flashed, and the picker stays
// open.
func (m Model) mintFailed(err error) (Model, tea.Cmd) {
	if m.createFatal != nil {
		if fatal := m.createFatal(err); fatal != nil {
			m.activePage = PageLoading
			return m.enterFatal(0, fatal.Error(), fatal)
		}
	}
	cmd := m.setFlash(fmt.Sprintf(MintFailedFlash, err))
	return m, cmd
}

// MintFailedFlash is the flash of a mint that failed for a reason that is no
// fatal, the failure in place of its verb.
const MintFailedFlash = "Portal couldn't start that session: %v"

// The mint itself, with no gate: reached from the keypress on every model that
// is not mid-bootstrap, and from the terminal complete event for a staged pick.
func (m Model) mintSession(dir string) tea.Cmd {
	return func() tea.Msg {
		name, err := m.sessionCreator.CreateFromDir(dir, m.command)
		if err != nil {
			return sessionCreateErrMsg{Err: err}
		}
		return SessionCreatedMsg{SessionName: name}
	}
}

func (m Model) handleNewInCWD() (tea.Model, tea.Cmd) {
	if m.sessionCreator == nil {
		return m, nil
	}
	m, cmd := m.createSessionInCWD()
	return m, cmd
}

func (m Model) createSessionInCWD() (Model, tea.Cmd) {
	return m.createSession(m.cwd)
}
