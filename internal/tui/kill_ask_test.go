package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

var killAskSessions = []Session{
	{Name: "alpha-a1b2c3"},
	{Name: "bravo-d4e5f6", Label: "build checklist"},
	{Name: "charlie-g7h8i9"},
}

const askedKill = "bravo-d4e5f6"

// askKillers are the picker's killers: k's own, and the one a kill key's ask kills
// through.
type askKillers struct{ k, asked *killerStub }

// killAskPicker is the picker a kill key opens for ask, sized, its rows not yet listed. The
// agents of the sessions working are at work.
func killAskPicker(t *testing.T, ask SessionAsk, sessions []Session, working ...string) (Model, askKillers) {
	t.Helper()
	ask.Kill = true
	killers := askKillers{k: &killerStub{}, asked: &killerStub{}}
	m := Build(Deps{
		Lister:      &rowActionLister{sessions: sessions},
		Snoozer:     &snoozerStub{working: working},
		Killer:      killers.k,
		AskedKiller: killers.asked,
		Theme:       theme.ConstantNomination(testDarkTheme(t)),
		SessionAsk:  ask,
	})
	return resizedTo(t, m, 120, 40), killers
}

// killAskModel is killAskPicker for the session asked, at work, landed on sessions and the
// projects, its prompt up for long enough to take a key.
func killAskModel(t *testing.T, asked string, sessions []Session) (Model, askKillers) {
	t.Helper()
	m, killers := killAskPicker(t, SessionAsk{Session: asked}, sessions, asked)
	m = deliver(t, m, SessionsMsg{Sessions: sessions})
	return stood(deliver(t, m, ProjectsLoadedMsg{})), killers
}

func selectedSessionName(t *testing.T, m Model) string {
	t.Helper()
	si, ok := m.selectedSessionItem()
	if !ok {
		t.Fatal("no session row is selected")
	}
	return si.Session.Name
}

func TestKillAsk_Unasked(t *testing.T) {
	t.Run("one with nothing at work is killed as its row is listed, the highlight on the next", func(t *testing.T) {
		m, killers := killAskPicker(t, SessionAsk{Session: askedKill}, killAskSessions)
		m = deliver(t, m, SessionsMsg{Sessions: killAskSessions})
		done(m)
		if m.modal != modalNone || killers.asked.killedName != askedKill || killers.k.killedName != "" {
			t.Errorf("modal %v, killed %q through the asked killer and %q through k's; want it killed unasked", m.modal, killers.asked.killedName, killers.k.killedName)
		}
		if got := selectedSessionName(t, m); got != "charlie-g7h8i9" {
			t.Errorf("the highlight is on %q, want the next session", got)
		}
	})
	t.Run("to the shell, it is on its way and the picker quits", func(t *testing.T) {
		m, killers := killAskPicker(t, SessionAsk{Session: askedKill, ToShell: true}, killAskSessions)
		next, cmd := m.Update(SessionsMsg{Sessions: killAskSessions})
		m = asModel(t, next)
		if done(m); !quits(cmd) || m.Selected() != "" || killers.asked.killedName != askedKill {
			t.Errorf("quits %v, selected %q, killed %q", quits(cmd), m.Selected(), killers.asked.killedName)
		}
	})
}

func TestKillAsk_Opens(t *testing.T) {
	t.Run("on the kill prompt for a session at work, its cursor on the session's row", func(t *testing.T) {
		m, _ := killAskModel(t, askedKill, killAskSessions)

		if m.modal != modalKillConfirm || m.endPrompt.session != killAskSessions[1] {
			t.Fatalf("modal = %v of %+v; want the kill prompt of %+v", m.modal, m.endPrompt.session, killAskSessions[1])
		}
		if got := selectedSessionName(t, m); got != askedKill {
			t.Errorf("cursor on %q, want the asked session's row", got)
		}
		view := ansi.Strip(m.View().Content)
		for _, want := range []string{"Kill session?", "build checklist", "Its agent is working. Killing stops it.", "y kill   esc cancel"} {
			if !strings.Contains(view, want) {
				t.Errorf("the frame shows no %q:\n%s", want, view)
			}
		}
	})

	t.Run("on nothing for a session no longer listed", func(t *testing.T) {
		if m, _ := killAskModel(t, "gone-x9y8z7", killAskSessions); m.modal != modalNone || m.activePage != PageSessions {
			t.Errorf("modal = %v on page %v; want the plain picker", m.modal, m.activePage)
		}
	})

	t.Run("on nothing with nothing to kill the session", func(t *testing.T) {
		m := Build(Deps{Lister: &rowActionLister{sessions: killAskSessions}, Killer: &killerStub{}, SessionAsk: SessionAsk{Session: askedKill, Kill: true}})
		m = deliver(t, m, SessionsMsg{Sessions: killAskSessions})

		if m.modal != modalNone || m.landingPending() {
			t.Errorf("modal = %v, ask pending %v; want the plain picker, its keys live", m.modal, m.landingPending())
		}
	})

	t.Run("on nothing with no ask", func(t *testing.T) {
		if m, _ := killAskModel(t, "", killAskSessions); m.modal != modalNone {
			t.Errorf("modal = %v, want none", m.modal)
		}
	})
}

func TestKillAsk_Keys(t *testing.T) {
	t.Run("y kills it through the asked killer and stays in the picker, the highlight on the next", func(t *testing.T) {
		m, killers := killAskModel(t, askedKill, killAskSessions)

		m, cmd := pressKeys(m, keyY)
		m, next := land(t, m, cmd)

		if killers.asked.killedName != askedKill || killers.k.killedName != "" {
			t.Errorf("killed %q through the asked killer, %q through k's; want the asked session through the asked killer alone", killers.asked.killedName, killers.k.killedName)
		}
		if m.modal != modalNone || quits(next) || m.Selected() != "" || selectedSessionName(t, m) != "charlie-g7h8i9" {
			t.Errorf("modal %v, quits %v, selected %q, the highlight on %q; want the plain picker, open", m.modal, quits(next), m.Selected(), selectedSessionName(t, m))
		}
	})

	t.Run("y of the key that goes to the shell quits then", func(t *testing.T) {
		m, killers := killAskPicker(t, SessionAsk{Session: askedKill, ToShell: true}, killAskSessions, askedKill)
		m = deliver(t, m, SessionsMsg{Sessions: killAskSessions})
		if m.modal != modalKillConfirm || m.leaving {
			t.Fatalf("modal %v, quit %v; want the question", m.modal, m.leaving)
		}
		m, cmd := pressKeys(stood(m), keyY)
		if done(m); !quits(cmd) || m.Selected() != "" || killers.asked.killedName != askedKill {
			t.Errorf("quits %v, selected %q, killed %q", quits(cmd), m.Selected(), killers.asked.killedName)
		}
	})

	t.Run("Esc keeps it and goes back into it", func(t *testing.T) {
		m, killers := killAskModel(t, askedKill, killAskSessions)

		m, cmd := pressKeys(m, keyEsc)

		if killers.asked.killedName != "" || m.Selected() != askedKill || !quits(cmd) {
			t.Errorf("killed %q, selected %q, quits %v; want the session picked", killers.asked.killedName, m.Selected(), quits(cmd))
		}
	})

	t.Run("Esc on a session not answering says why, as picking it would", func(t *testing.T) {
		sessions := []Session{{Name: "alpha-a1b2c3"}, {Name: askedKill, NotAnswering: true}}
		m, _ := killAskModel(t, askedKill, sessions)

		m, cmd := pressKeys(m, keyEsc)

		assertSaidAndOpen(t, m, cmd, "session bravo-d4e5f6 is not answering; nothing was opened", []string{"alpha-a1b2c3", askedKill})
	})

	for _, key := range []tea.KeyPressMsg{keyEnter, press('d')} {
		t.Run(key.String()+" does nothing", func(t *testing.T) {
			m, killers := killAskModel(t, askedKill, killAskSessions)

			m, cmd := pressKeys(m, key)

			if m.modal != modalKillConfirm || m.Selected() != "" || cmd != nil || killers.asked.killedName != "" {
				t.Errorf("modal %v, selected %q, cmd %v, killed %q; want it ignored", m.modal, m.Selected(), cmd != nil, killers.asked.killedName)
			}
		})
	}
}

// Init reads the rows and the projects at once, so either can land first.
func TestKillAsk_KeysTypedAhead(t *testing.T) {
	picker := func(t *testing.T, asked string) Model {
		t.Helper()
		m, _ := killAskPicker(t, SessionAsk{Session: asked}, killAskSessions, asked)
		return m
	}
	t.Run("before the rows land, a key is dropped, Ctrl+C aside", func(t *testing.T) {
		m := picker(t, askedKill)

		for _, key := range []tea.KeyPressMsg{keyEsc, press('q'), keyEnter, keyDown} {
			var cmd tea.Cmd
			if m, cmd = pressKeys(m, key); cmd != nil || m.Selected() != "" {
				t.Errorf("%v: cmd %v, selected %q; want the key dropped", key, cmd != nil, m.Selected())
			}
		}
		if _, cmd := pressKeys(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); !quits(cmd) {
			t.Error("Ctrl+C did not quit")
		}

		m = deliver(t, m, SessionsMsg{Sessions: killAskSessions})
		if m.modal != modalKillConfirm || selectedSessionName(t, m) != askedKill {
			t.Errorf("modal %v, cursor on %q; want the prompt on the asked session, no key typed ahead acting", m.modal, selectedSessionName(t, m))
		}
	})

	t.Run("the rows landing before the projects open the prompt, so Esc attaches the asked session", func(t *testing.T) {
		m := deliver(t, picker(t, askedKill), SessionsMsg{Sessions: killAskSessions})

		m, cmd := pressKeys(stood(m), keyEsc)

		if m.Selected() != askedKill || !quits(cmd) {
			t.Errorf("selected %q, quits %v; want the asked session attached, not the first row", m.Selected(), quits(cmd))
		}
	})

	t.Run("the projects landing first change nothing: the prompt opens with the rows", func(t *testing.T) {
		m := deliver(t, picker(t, askedKill), ProjectsLoadedMsg{})
		if _, cmd := pressKeys(m, keyEsc); cmd != nil {
			t.Error("Esc between the projects and the rows acted")
		}

		if m = deliver(t, m, SessionsMsg{Sessions: killAskSessions}); m.modal != modalKillConfirm {
			t.Errorf("modal = %v, want the kill prompt", m.modal)
		}
	})

	t.Run("a session not listed lets keys act again", func(t *testing.T) {
		m := deliver(t, picker(t, "gone-x9y8z7"), SessionsMsg{Sessions: killAskSessions})

		if _, cmd := pressKeys(m, press('q')); !quits(cmd) {
			t.Error("q did not quit the plain picker")
		}
	})
}
