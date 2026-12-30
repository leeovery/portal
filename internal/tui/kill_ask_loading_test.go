package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/theme"
)

// The listing the loading page took in predates the restore, so only the
// post-restore listing may open the prompt: left pending, the prompt drops
// every key but Ctrl+C.
func TestKillAsk_PostRestoreListingOpensThePromptPastTheLoadingPage(t *testing.T) {
	m := Build(Deps{
		Lister:           &rowActionLister{sessions: killAskSessions},
		Killer:           &killerStub{},
		AskedKiller:      &killerStub{},
		Theme:            theme.ConstantNomination(testDarkTheme(t)),
		SessionAsk:       SessionAsk{Session: "bravo-d4e5f6", Kill: true},
		ProgressReceiver: func() tea.Msg { return BootstrapProgressMsg{Index: 1} },
	})
	m = deliver(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	if m.activePage != PageLoading {
		t.Fatalf("page = %v, want the loading page", m.activePage)
	}

	m = deliver(t, m, SessionsMsg{Sessions: killAskSessions})
	m = deliver(t, m, LoadingMinElapsedMsg{})
	m = deliver(t, m, BootstrapCompleteMsg{})
	if m.activePage == PageLoading {
		t.Fatalf("the loading page held past both gates")
	}
	if m.modal == modalKillConfirm {
		t.Fatal("the pre-restore listing opened the prompt")
	}
	m = deliver(t, m, SessionsMsg{Sessions: killAskSessions, afterRestore: true})

	if m.landingPending() || m.modal != modalKillConfirm || m.endPrompt.session.Name != "bravo-d4e5f6" {
		t.Fatalf("ask pending %v, modal %v of %q; want the prompt open on the asked session", m.landingPending(), m.modal, m.endPrompt.session.Name)
	}
	if m, _ = pressKeys(stood(m), keyEsc); m.modal != modalNone || m.Selected() != "bravo-d4e5f6" {
		t.Errorf("esc left modal %v, selected %q; want the prompt to take the key", m.modal, m.Selected())
	}
}
