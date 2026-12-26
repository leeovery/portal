package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
)

// Over the whole screen, what the keys and the footer's taps act on is the
// session that showed as they were made, or nothing.

func wholeList(t *testing.T, sessions ...Session) (*watchedPicker, *snoozerStub) {
	t.Helper()
	p, snoozer := watchedList(t, sessions...), &snoozerStub{}
	p.history, p.sessionSnoozer = newPreviewHistory(keymapParityHistory{}), snoozer
	p.Model = resizedTo(t, p.Model, 73, 36)
	*p.now = p.now.Add(moveSettle)
	return p, snoozer
}

// footerColumn is the column m's last row draws text from.
func footerColumn(m Model, text string) int {
	return strings.Index(strings.Map(oneByte, footerOf(m)), strings.Map(oneByte, text))
}

func TestWholePreview_AFingerHeldDownIsOnTheSessionItCameDownOn(t *testing.T) {
	sessions := workingSessions(4)
	for _, held := range []time.Duration{0, 100 * time.Millisecond, 10 * time.Second} {
		for name, tt := range map[string]struct {
			now     []Session
			snoozes string
		}{
			"gone":        {without(sessions, "s01"), ""},
			"still there": {without(sessions, "s00"), "s01"},
		} {
			t.Run(fmt.Sprintf("for %v, its session %s", held, name), func(t *testing.T) {
				p, snoozer := wholeList(t, sessions...)
				p.moveSessionCursor("s01")
				m := openPreviewOn(t, p.Model)
				finger := func(text string) Model {
					x := footerColumn(m, text)
					down, _ := pointerUpdate(t, m, tea.MouseClickMsg{X: x, Y: 35, Button: tea.MouseLeft})
					*p.now = p.now.Add(held)
					up, _ := pointerUpdate(t, listed(t, down, tt.now), tea.MouseReleaseMsg{X: x, Y: 35, Button: tea.MouseLeft})
					return up
				}

				if got := finger("open").Selected(); got != tt.snoozes {
					t.Errorf("let go on open, it opened %q, want %q", got, tt.snoozes)
				}
				finger("snooze")
				if got := strings.Join(snoozer.asked, " "); got != tt.snoozes {
					t.Errorf("let go on snooze, it snoozed %q, want %q", got, tt.snoozes)
				}
				if previewing(finger("back")) {
					t.Error("let go on the way back, the preview stayed")
				}
			})
		}
	}
}

func TestWholePreview_TheKeysRestAsItTurnsToAnother(t *testing.T) {
	sessions := workingSessions(4)
	p, snoozer := wholeList(t, sessions...)
	p.moveSessionCursor("s01")
	p.Model = listed(t, openPreviewOn(t, p.Model), without(sessions, "s01"))

	if m, _ := pressKeys(p.Model, press('z'), keyEnter); m.Selected() != "" || len(snoozer.asked) != 0 {
		t.Errorf("as it turned, z and Enter snoozed %v and opened %q, want nothing", snoozer.asked, m.Selected())
	}
	*p.now = p.now.Add(moveSettle)
	if m, _ := pressKeys(p.Model, keyEnter); m.Selected() == "" || m.Selected() != p.preview.session {
		t.Errorf("a moment later Enter opened %q, want %s, which shows", m.Selected(), p.preview.session)
	}
}

// The way back is of no session, so it works while the keys rest, and leaves them
// resting for the list.
func TestWholePreview_GoingBackAsItTurnsToAnother(t *testing.T) {
	sessions := workingSessions(4)
	p, _ := wholeList(t, sessions...)
	p.moveSessionCursor("s01")
	p.Model = listed(t, openPreviewOn(t, p.Model), without(sessions, "s01"))
	m, _ := tapAtColumn(t, p.Model, footerColumn(p.Model, "back"), 35)

	if m.previewCovers() {
		t.Fatal("the way back left the preview up")
	}
	if opened, _ := pressKeys(m, keyEnter); opened.Selected() != "" {
		t.Errorf("Enter straight after opened %q, want nothing", opened.Selected())
	}
}

func tapAtColumn(t *testing.T, m Model, x, y int) (Model, tea.Cmd) {
	t.Helper()
	m, _ = pointerUpdate(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	return pointerUpdate(t, m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// watchOfHidden is the watch of a session taken whose group is hidden, as it
// opens.
func watchOfHidden(t *testing.T) (p *watchedPicker, sessions []Session) {
	t.Helper()
	taken := in(acmeAPI, doing("taken", agents.Working, time.Hour))
	sessions = append(workingSessions(3), taken)
	p, _ = wholeList(t, sessions...)
	p.Model = asModel(t, dropCmd(p.Update(ProjectsLoadedMsg{Projects: orderedCatalog().Projects, Groups: orderedCatalog("acme").Groups})))
	p.takenAsk = Taken{Session: "taken"}
	p.Model = stood(listed(t, p.Model, sessions))
	p.Model, _ = pressKeys(p.Model, keySpace)
	if p.preview.session != "taken" || !p.previewCovers() || indexOf(lineID{lineSession, "taken"}, p.sessionList.VisibleItems()) >= 0 {
		t.Fatalf("setup: the watch shows %q", p.preview.session)
	}
	return p, sessions
}

func TestTaken_AWatchIsOfItsSessionUntilTheUserStepsOff(t *testing.T) {
	t.Run("Enter opens it, not the row under the cursor", func(t *testing.T) {
		p, _ := watchOfHidden(t)
		if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "taken" {
			t.Errorf("Enter opened %q, want the taken session, which shows", m.Selected())
		}
	})
	t.Run("the row under the cursor going turns it to nothing else", func(t *testing.T) {
		p, sessions := watchOfHidden(t)
		for len(sessions) > 1 {
			under := idOf(p.sessionList.SelectedItem())
			if under.kind != lineSession {
				under.key = sessions[0].Name
			}
			sessions = without(sessions, under.key)
			p.Model = listed(t, p.Model, sessions)
			if p.preview.session != "taken" || !p.previewCovers() {
				t.Fatalf("%s gone, it shows %q, over the screen %v", under.key, p.preview.session, p.previewCovers())
			}
			if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "taken" {
				t.Errorf("%s gone, Enter opened %q, want the taken session", under.key, m.Selected())
			}
		}
	})
	t.Run("its session ending says so, and goes back to the list", func(t *testing.T) {
		p, sessions := watchOfHidden(t)
		p.Model = listed(t, p.Model, without(sessions, "taken"))
		if text := strings.Join(screen(p.Model), "\n"); p.modal != modalTaken || !strings.Contains(text, "Session ended") {
			t.Fatalf("modal %v, the screen\n%s", p.modal, text)
		}
		*p.now = p.now.Add(moveSettle)
		if m, cmd := pressKeys(p.Model, keyEnter); m.modal != modalNone || m.previewCovers() || m.Selected() != "" || quits(cmd) {
			t.Errorf("Enter there: modal %v, preview %v, selected %q; want the list", m.modal, m.previewCovers(), m.Selected())
		}
	})
	t.Run("an arrow steps off it", func(t *testing.T) {
		p, _ := watchOfHidden(t)
		m, _ := pressKeys(p.Model, keyDown)
		if m.preview.session == "taken" || m.preview.session != selectedSessionName(t, m) {
			t.Fatalf("it shows %q with the cursor on %q, want another session", m.preview.session, selectedSessionName(t, m))
		}
		if opened, _ := pressKeys(m, keyEnter); opened.Selected() != m.preview.session {
			t.Errorf("Enter opened %q, want %q", opened.Selected(), m.preview.session)
		}
	})
}

// Enter on the taken prompt takes the session back, whatever screen the user
// pressed it on as the prompt came up.
func TestTaken_APromptThatOpensByItselfHearsNoKeyForAMoment(t *testing.T) {
	deaf := func(t *testing.T, p *watchedPicker) {
		t.Helper()
		if p.modal != modalTaken {
			t.Fatalf("setup: modal %v", p.modal)
		}
		*p.now = p.now.Add(moveSettle - time.Millisecond)
		for _, key := range []tea.KeyPressMsg{keyEnter, keyEsc, keySpace} {
			if m, cmd := pressKeys(p.Model, key); m.modal != modalTaken || m.Selected() != "" || quits(cmd) {
				t.Errorf("%s did something: modal %v, selected %q", key, m.modal, m.Selected())
			}
		}
		if _, cmd := pressKeys(p.Model, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); !quits(cmd) {
			t.Error("ctrl+c didn't quit")
		}
		*p.now = p.now.Add(time.Millisecond)
	}
	t.Run("a watch the list turned back to it", func(t *testing.T) {
		p, _ := watchOfHidden(t)
		p.Model, _ = pressKeys(p.Model, keyDown)
		p.Model = listed(t, p.Model, []Session{in(acmeAPI, doing("taken", agents.Working, time.Hour))})
		deaf(t, p)
		if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "taken" {
			t.Errorf("a moment later Enter opened %q, want the taken session", m.Selected())
		}
	})
	t.Run("as a session is taken", func(t *testing.T) {
		p, _ := wholeList(t, workingSessions(2)...)
		p.takenAsk = Taken{Session: "s01"}
		p.Model = listed(t, p.Model, workingSessions(2))
		deaf(t, p)
	})
	t.Run("but the one a user went back to hears at once", func(t *testing.T) {
		p, _ := watchOfHidden(t)
		if m, _ := pressKeys(p.Model, keyEsc, keyEnter); m.Selected() != "taken" {
			t.Errorf("Enter opened %q, want the taken session", m.Selected())
		}
	})
}
