package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/foreground"
)

// lookEnds has the look under way end, and takes in what came of it.
func lookEnds(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	if m.snoozeLook == nil {
		t.Fatal("no look is under way")
	}
	return looked(m, nil)
}

// during is m having taken in each of msgs while its look goes on.
func during(t *testing.T, m Model, msgs ...tea.Msg) Model {
	t.Helper()
	for _, msg := range msgs {
		updated, cmd := m.Update(msg)
		if m = asModel(t, updated); cmd != nil {
			t.Fatalf("%v ran a command as the look went on", msg)
		}
	}
	return m
}

func TestSnooze_AsksWhateverItWouldEnd(t *testing.T) {
	npm := agents.Runs(foreground.Job{Name: "npm"})
	vim := agents.Runs(foreground.Job{Name: "vim", Suspended: true})
	long := agents.Runs(foreground.Job{Name: strings.Repeat("verylong", 30)})
	for name, tt := range map[string]struct {
		runs agents.Work
		says string
	}{
		"a program":                   {npm, "npm is running. Snoozing ends it."},
		"one suspended at the prompt": {vim, "vim is suspended. Snoozing ends it."},
		"what can't be told":          {agents.RunsUntold, "Portal can't tell what's running. Snoozing ends it."},
		"one of a long name":          {long, "verylongverylongverylongverylon… is running. Snoozing ends it."},
	} {
		for _, width := range []int{120, 73, 30} {
			t.Run(name, func(t *testing.T) {
				snoozer := &snoozerStub{runs: map[string]agents.Work{"bravo-d4e5f6": tt.runs}}
				m := resizedTo(t, snoozePicker(t, snoozeRows, snoozer, "bravo-d4e5f6"), width, 36)
				m, _ = pressKeys(m, keyZ)
				view := drawn(m)
				if words := strings.Join(strings.Fields(strings.ReplaceAll(view, "│", " ")), " "); m.modal != modalSnooze || width > 30 && !strings.Contains(words, "build checklist "+tt.says) {
					t.Errorf("the prompt shows\n%s\nwant %q", view, tt.says)
				}
				for row := range strings.SplitSeq(view, "\n") {
					if ansi.StringWidth(row) > width {
						t.Fatalf("a row is %d wide:\n%s", ansi.StringWidth(row), view)
					}
				}
				if m, _ = pressKeys(stood(m), keyY); !slices.Equal(snoozer.snoozed(m), []string{"bravo-d4e5f6"}) {
					t.Errorf("snoozed %q once told y", snoozer.snoozed(m))
				}
			})
		}
	}
}

// What is pressed while a look goes on means what it would had the look taken no
// time, and nothing is lost of what else came.
func TestWhatComesDuringALookWaitsItsTurn(t *testing.T) {
	p := func(t *testing.T, snoozer *snoozerStub) *watchedPicker {
		t.Helper()
		p := watchedList(t, workingSessions(5)...)
		p.sessionSnoozer = snoozer
		p.moveSessionCursor("s01")
		p.Model = asModel(t, dropCmd(p.Update(press('z'))))
		return p
	}

	t.Run("the look is taken off the update loop", func(t *testing.T) {
		snoozer := &snoozerStub{}
		p := p(t, snoozer)
		if len(snoozer.snoozed(p.Model)) != 0 || p.modal != modalNone || selectedSessionName(t, p.Model) != "s01" {
			t.Errorf("snoozed %q, modal %v, on %s; want nothing till it ends", snoozer.snoozed(p.Model), p.modal, selectedSessionName(t, p.Model))
		}
	})
	t.Run("z again is for the next session", func(t *testing.T) {
		snoozer := &snoozerStub{}
		m, _ := lookEnds(t, during(t, p(t, snoozer).Model, press('z'), press('z')))
		m, _ = lookEnds(t, m)
		m, _ = lookEnds(t, m)
		if got := snoozer.snoozed(m); !slices.Equal(got, []string{"s01", "s02", "s03"}) || selectedSessionName(t, m) != "s04" {
			t.Errorf("snoozed %q, on %s; want each of three, on the one after", got, selectedSessionName(t, m))
		}
	})
	t.Run("Enter opens the next session", func(t *testing.T) {
		snoozer := &snoozerStub{}
		m, _ := lookEnds(t, during(t, p(t, snoozer).Model, keyEnter))
		if m.Selected() != "s02" || !slices.Equal(snoozer.snoozed(m), []string{"s01"}) {
			t.Errorf("opened %q, snoozed %q; want s02 opened and s01 snoozed", m.Selected(), snoozer.snoozed(m))
		}
	})
	t.Run("ctrl+c quits, the snooze begun", func(t *testing.T) {
		snoozer := &snoozerStub{}
		m, _ := lookEnds(t, during(t, p(t, snoozer).Model, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}))
		if !m.leaving || !slices.Equal(snoozer.snoozed(m), []string{"s01"}) {
			t.Errorf("leaving %v, snoozed %q", m.leaving, snoozer.snoozed(m))
		}
	})
	t.Run("a change to the list lands after it, a key after that still aimed at the list before", func(t *testing.T) {
		snoozer := &snoozerStub{}
		m := during(t, p(t, snoozer).Model, SessionsMsg{Sessions: without(workingSessions(5), "s02")}, press('z'))
		m, _ = lookEnds(t, m)
		if m.snoozeLook != nil || !slices.Equal(snoozer.snoozed(m), []string{"s01"}) || slices.Contains(visibleSessionNames(m), "s02") {
			t.Errorf("snoozed %q of %q; want s01 alone, the z after meant for s02, which had gone", snoozer.snoozed(m), visibleSessionNames(m))
		}
	})
}

// The snooze prompt comes later than its key, so a key on its way then was for the
// list.
func TestTheSnoozePromptTakesNoKeyAtFirst(t *testing.T) {
	snoozer := &snoozerStub{working: []string{"s01"}}
	p := watchedList(t, workingSessions(3)...)
	p.sessionSnoozer = snoozer
	p.moveSessionCursor("s01")
	m, _ := lookEnds(t, during(t, asModel(t, dropCmd(p.Update(press('z')))), press('y')))
	for range 2 {
		if m.modal != modalSnooze || len(snoozer.snoozed(m)) != 0 {
			t.Fatalf("modal %v, snoozed %q; want the prompt, which took no y", m.modal, snoozer.snoozed(m))
		}
		*p.now = p.now.Add(moveSettle - time.Millisecond)
		m, _ = pressKeys(m, press('y'))
		*p.now = p.now.Add(-moveSettle/2 + time.Millisecond)
	}
	*p.now = p.now.Add(moveSettle)
	if m, _ = pressKeys(m, press('y')); !slices.Equal(snoozer.snoozed(m), []string{"s01"}) {
		t.Errorf("snoozed %q, want s01 once the prompt had stood", snoozer.snoozed(m))
	}
}

// Asked from inside the session, the list is drawn only once there is no prompt to
// come in its place.
func TestALookFromInsideShowsNoListFirst(t *testing.T) {
	for name, snoozer := range map[string]*snoozerStub{"at rest": {}, "at work": {working: []string{"bravo-d4e5f6"}}} {
		t.Run(name, func(t *testing.T) {
			opening := snoozeAskPicker(t, "bravo-d4e5f6", snoozer)
			m := asModel(t, dropCmd(opening.Update(SessionsMsg{Sessions: snoozeRows})))
			if m.snoozeLook == nil || drawn(m) != drawn(opening) {
				t.Errorf("as the look goes on it shows\n%s\nwant what it did before", drawn(m))
			}
			m, _ = lookEnds(t, during(t, m, keyY))
			if asks := len(snoozer.working) > 0; (m.modal == modalSnooze) != asks || !asks && !strings.Contains(drawn(m), "alpha-a1b2c3") || asks != (len(snoozer.snoozed(m)) == 0) {
				t.Errorf("once it ends: modal %v, snoozed %q\n%s", m.modal, snoozer.snoozed(m), drawn(m))
			}
		})
	}
}
