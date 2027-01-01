package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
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

				if got := finger("attach").Selected(); got != tt.snoozes {
					t.Errorf("let go on attach, it opened %q, want %q", got, tt.snoozes)
				}
				if got := strings.Join(snoozer.snoozed(finger("snooze")), " "); got != tt.snoozes {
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

	if m, _ := pressKeys(p.Model, press('z'), keyEnter); m.Selected() != "" || len(snoozer.snoozed(m)) != 0 {
		t.Errorf("as it turned, z and Enter snoozed %v and opened %q, want nothing", snoozer.snoozed(m), m.Selected())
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
	p.signpostAsk = Signpost{Session: "taken"}
	p.Model = stood(listed(t, p.Model, sessions))
	p.Model, _ = pressKeys(p.Model, keySpace)
	if p.preview.session != "taken" || !p.previewCovers() || indexOf(lineID{lineSession, "taken"}, p.sessionList.VisibleItems()) >= 0 {
		t.Fatalf("setup: the watch shows %q", p.preview.session)
	}
	return p, sessions
}

func TestSignpost_AWatchIsOfItsSessionUntilTheUserStepsOff(t *testing.T) {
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
		if text := strings.Join(screen(p.Model), "\n"); p.modal != modalSignpost || !strings.Contains(text, "Session ended") {
			t.Fatalf("modal %v, the screen\n%s", p.modal, text)
		}
		*p.now = p.now.Add(moveSettle)
		if m, cmd := pressKeys(p.Model, keyEnter); m.modal != modalNone || m.previewCovers() || m.Selected() != "" || quits(cmd) {
			t.Errorf("Enter there: modal %v, preview %v, selected %q; want the list", m.modal, m.previewCovers(), m.Selected())
		}
	})
	t.Run("an arrow goes by the list as it was under help, where one comes just as that closes", func(t *testing.T) {
		p, sessions := watchOfHidden(t)
		straight, _ := pressKeys(p.Model, keyDown)
		p.Model, _ = pressKeys(p.Model, press('?'))
		p.Model = listed(t, p.Model, append(slices.Clone(sessions), doing("newest", agents.Working, 0), doing("new", agents.Working, 90*time.Second)))
		if m, _ := pressKeys(p.Model, keyEsc, keyDown); m.preview.session != straight.preview.session {
			t.Errorf("↓ went to %q, want %q, where it would have", m.preview.session, straight.preview.session)
		}
	})
	t.Run("an arrow goes from the line the user left the list on, though that goes as it is pressed", func(t *testing.T) {
		p, sessions := watchOfHidden(t)
		want, _ := pressKeys(p.Model, keyDown)
		p.Model = listed(t, p.Model, without(sessions, selectedSessionName(t, p.Model)))
		if m, _ := pressKeys(p.Model, keyDown); m.preview.session != want.preview.session {
			t.Errorf("it shows %q, want %q", m.preview.session, want.preview.session)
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
func TestSignpost_APromptThatOpensByItselfHearsNoKeyForAMoment(t *testing.T) {
	deaf := func(t *testing.T, p *watchedPicker) {
		t.Helper()
		if p.modal != modalSignpost {
			t.Fatalf("setup: modal %v", p.modal)
		}
		*p.now = p.now.Add(moveSettle - time.Millisecond)
		for _, key := range []tea.KeyPressMsg{keyEnter, keyEsc, keySpace} {
			if m, cmd := pressKeys(p.Model, key); m.modal != modalSignpost || m.Selected() != "" || quits(cmd) {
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
		p.signpostAsk = Signpost{Session: "s01"}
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

// watchOfFolded is the watch of a session taken whose group is folded, as it opens.
func watchOfFolded(t *testing.T) *watchedPicker {
	t.Helper()
	taken := in(acmeAPI, doing("taken", agents.Working, time.Hour))
	p, _ := wholeList(t, append(workingSessions(3), taken)...)
	p.sessionListMode = prefs.ModeByGroup
	p.Model = asModel(t, dropCmd(p.Update(ProjectsLoadedMsg{Projects: orderedCatalog().Projects, Groups: orderedCatalog().Groups})))
	p.Model = folding(t, p.Model, groupLine("acme"))
	p.signpostAsk = Signpost{Session: "taken"}
	p.Model = stood(listed(t, p.Model, p.sessions))
	requireOn(t, p.Model, lineID{lineGroup, "acme"})
	p.Model, _ = pressKeys(p.Model, keySpace)
	return p
}

// Closing the taken screen with nothing changed rests nothing, wherever its session's
// line is.
func TestSignpost_ClosingAfterAWatchWithNothingChangedRestsNoKeys(t *testing.T) {
	hidden := func(t *testing.T) *watchedPicker {
		t.Helper()
		p, _ := watchOfHidden(t)
		return p
	}
	for name, watched := range map[string]func(*testing.T) *watchedPicker{"folded": watchOfFolded, "hidden": hidden} {
		for back, keys := range map[string][]tea.KeyPressMsg{
			"at once": {keyEsc, keyEsc}, "after a step": {keyDown, keyEsc, keyEsc}, "watched again": {keyEsc, keySpace, keyEsc, keyEsc},
		} {
			t.Run(name+", "+back, func(t *testing.T) {
				p := watched(t)
				if p.preview.session != "taken" || p.chosenItem() == nil {
					t.Fatalf("setup: the watch shows %q, the keys awake %v", p.preview.session, p.chosenItem() != nil)
				}
				m, _ := pressKeys(p.Model, keys...)
				if m.modal != modalNone || m.previewCovers() {
					t.Fatalf("setup: modal %v is up", m.modal)
				}
				if m.chosenItem() == nil {
					t.Error("the keys rest")
				}
			})
		}
	}
}

// An arrow over the whole screen ends no rest, and rests the keys on from itself, but
// never past twice as long as one lasts.
func TestWholePreview_AnArrowPressedInARest(t *testing.T) {
	sessions := workingSessions(9)
	p, _ := wholeList(t, sessions...)
	p.moveSessionCursor("s01")
	p.Model = listed(t, openPreviewOn(t, p.Model), without(sessions, "s01"))
	changed := *p.now
	for at := 50 * time.Millisecond; at <= 700*time.Millisecond; at += 50 * time.Millisecond {
		*p.now = changed.Add(at)
		p.Model, _ = pressKeys(p.Model, keyDown)
		if awake := p.chosenItem() != nil; awake != (at >= 2*moveSettle) {
			t.Errorf("%v after the change, arrows held down, the keys awake: %v", at, awake)
		}
	}
	p.Model = listed(t, p.Model, without(sessions, p.preview.session))
	p.Model, _ = pressKeys(p.Model, keyDown)
	*p.now = p.now.Add(200 * time.Millisecond)
	stepped := p.preview.session
	p.Model, _ = tapAtColumn(t, p.Model, footerColumn(p.Model, "session"), 35)
	*p.now = p.now.Add(200 * time.Millisecond)
	if p.preview.session == stepped || p.chosenItem() != nil {
		t.Errorf("a tap on the arrows in a rest went from %s to %s, the keys awake 200 ms on: %v", stepped, p.preview.session, p.chosenItem() != nil)
	}
}

// What the taken prompt takes no key for is no rest: it ends when its time is up, and
// ends with the keys awake on a list that has not changed.
func TestSignpost_APromptThatHearsNothingRestsNoKeys(t *testing.T) {
	p, _ := watchOfHidden(t)
	p.Model, _ = pressKeys(p.Model, keyDown)
	p.Model = listed(t, p.Model, []Session{in(acmeAPI, doing("taken", agents.Working, time.Hour))})
	*p.now = p.now.Add(moveSettle)
	if m, _ := pressKeys(p.Model, keySpace); m.preview.session != "taken" || m.chosenItem() == nil {
		t.Errorf("␣ a moment later shows %q, the keys awake %v; want the watch, and them awake", m.preview.session, m.chosenItem() != nil)
	}
}

// The taken prompt names its session, so whoever closes it knows what is highlighted,
// the line that session has folded into among them, and a tap means what is drawn then.
func TestSignpost_ClosingWhatAWatchClosedTo(t *testing.T) {
	for name, tt := range map[string]struct {
		help, byList bool
	}{
		"by the user":              {},
		"by the list":              {byList: true},
		"by the list, behind help": {help: true, byList: true},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchOfFolded(t)
			taken := p.sessions[len(p.sessions)-1:]
			p.Model, _ = pressKeys(p.Model, keyDown)
			if tt.help {
				p.Model, _ = pressKeys(p.Model, press('?'))
			}
			if tt.byList {
				p.Model = listed(t, p.Model, slices.Clone(taken))
			} else {
				p.Model, _ = pressKeys(p.Model, keyEsc)
			}
			if p.modal != modalSignpost || p.signpost.Where == Ended {
				t.Fatalf("setup: modal %v, ended %v", p.modal, p.signpost.Where == Ended)
			}
			*p.now = p.now.Add(moveSettle)
			p.Model, _ = pressKeys(p.Model, keyEsc)
			requireOn(t, p.Model, lineID{lineGroup, "acme"})
			if p.chosenItem() == nil {
				t.Error("the keys rest")
			}
			if tt.byList {
				return
			}
			if m, _ := tapAt(t, p.Model, p.firstListRow()+screenRow(t, p.Model, "s01")); m.Selected() != "s01" {
				t.Errorf("a tap on s01 opened %q", m.Selected())
			}
		})
	}
}

// Opening the watch is the user's own doing, so an arrow goes by the list as it is.
func TestSignpost_AWatchOpenedOnAListThatChangedBehindThePrompt(t *testing.T) {
	sessions := workingSessions(4)
	p, _ := wholeList(t, sessions...)
	p.signpostAsk = Signpost{Session: "s01"}
	p.Model = stood(listed(t, p.Model, sessions))
	p.Model, _ = pressKeys(p.Model, keySpace, keyEsc, keyEsc)
	p.modal, p.signpost.session = modalSignpost, sessions[1]
	p.Model = stood(listed(t, p.Model, append(slices.Clone(sessions), doing("new", agents.Working, 150*time.Second))))
	if m, _ := pressKeys(p.Model, keySpace, keyDown); m.preview.session != "new" {
		t.Errorf("␣↓ went to %q, want new, below s01", m.preview.session)
	}
}

// Its footer's keys are drawn elsewhere once the screen has changed size, so a tap on
// its way then can't be told.
func TestWholePreview_ATapAsTheScreenChangesSize(t *testing.T) {
	for name, tt := range map[string]struct {
		w, h, x, y int
		at         string
	}{
		"narrower": {30, 36, len("  ↑↓  ⏎  ") - len("↑↓⏎") + 3, 35, "the way back, its word gone"},
		"shorter":  {73, 30, len("  ↑↓ session  ⏎ att") - len("↑↓⏎") + 3, 29, "attach"},
	} {
		t.Run(name, func(t *testing.T) {
			p, _ := wholeList(t, workingSessions(4)...)
			p.moveSessionCursor("s01")
			p.Model = resizedTo(t, openPreviewOn(t, p.Model), tt.w, tt.h)
			if m, _ := tapAtColumn(t, p.Model, tt.x, tt.y); m.Selected() != "" || m.preview.session != "s01" || !m.previewCovers() {
				t.Errorf("a tap at once opened %q, or left the preview on %q", m.Selected(), m.preview.session)
			}
			*p.now = p.now.Add(moveSettle)
			if m, _ := tapAtColumn(t, p.Model, tt.x, tt.y); m.Selected() == "" && m.previewCovers() {
				t.Errorf("a tap on %s a moment later did nothing", tt.at)
			}
		})
	}
}
