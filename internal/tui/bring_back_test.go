package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/prefs"
)

// restorerStub brings back or wakes whatever it is asked to, or fails with err,
// recording each session asked for. woke runs as a wake ends. One it finds running
// already it didn't make.
type restorerStub struct {
	err     error
	running bool
	asked   []Session
	woke    func(name string)

	mu              sync.Mutex
	wakes, unopened []string
}

func (r *restorerStub) Wake(s Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.wakes = append(r.wakes, s.Name)
	if r.woke != nil && r.err == nil {
		r.woke(s.Name)
	}
	return r.err
}

// woken is each session m has had it wake, once those are done, by name.
func (r *restorerStub) woken(m Model) []string {
	done(m)
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Sorted(slices.Values(r.wakes))
}

func (r *restorerStub) BringBack(s Session) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, s)
	return r.err == nil && !r.running, r.err
}

func (r *restorerStub) Unopened(s Session) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.unopened = append(r.unopened, s.Name)
}

var asleepRows = []Session{
	{Name: "notes-a1b2c3", Label: "Reading notes", Asleep: true},
	{Name: "zulu"},
}

const stillAsleep = "Couldn't bring back Reading notes: refused. It's still asleep."

// bringBackModel is the picker listing sessions, the cursor on the first
// given, bringing one back through restorer.
func bringBackModel(t *testing.T, sessions []Session, restorer *restorerStub) (Model, *rowActionLister) {
	t.Helper()
	lister := &rowActionLister{sessions: sessions}
	m := New(lister, WithKiller(&killerStub{}), WithLabeller(&recordingLabeller{}), WithHistory(backendtest.New()), WithSessionRestorer(restorer))
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	updated, _ = updated.Update(SessionsMsg{Sessions: sessions})
	m = updated.(Model)
	m.moveSessionCursor(sessions[0].Name)
	return m, lister
}

// landBringBack runs cmd, which must be the bring-back an open asked for, and
// delivers its end.
func landBringBack(t *testing.T, m Model, cmd tea.Cmd) (Model, tea.Cmd) {
	t.Helper()
	if cmd == nil || quits(cmd) {
		t.Fatal("want the session brought back, got no command")
	}
	msg, ok := opened(cmd).(broughtBackMsg)
	if !ok {
		t.Fatalf("the command ended in %T, want the session brought back", msg)
	}
	updated, next := m.Update(msg)
	return updated.(Model), next
}

func TestOpen_BringsBackAnAsleepSession(t *testing.T) {
	t.Run("Enter brings it back off the update loop, then attaches it", func(t *testing.T) {
		restorer := &restorerStub{}
		m, _ := bringBackModel(t, asleepRows, restorer)

		m, cmd := pressKeys(m, keyEnter)
		if m.Selected() != "" {
			t.Fatalf("selected %q at once, want it once it is back", m.Selected())
		}
		m, next := landBringBack(t, m, cmd)

		if !slices.Equal(restorer.asked, asleepRows[:1]) {
			t.Errorf("asked for %+v, want the row's session alone", restorer.asked)
		}
		if m.Selected() != "notes-a1b2c3" || !quits(next) {
			t.Errorf("selected %q, quits %v; want it picked", m.Selected(), quits(next))
		}
	})

	t.Run("one that can't be stays in the list, saying why", func(t *testing.T) {
		m, _ := bringBackModel(t, asleepRows, &restorerStub{err: errors.New(stillAsleep)})

		m, cmd := pressKeys(m, keyEnter)
		m, next := landBringBack(t, m, cmd)

		if m.Selected() != "" || quits(next) || m.failures.said() != stillAsleep {
			t.Errorf("selected %q, quits %v, says %q; want the picker kept, saying %q", m.Selected(), quits(next), m.failures.said(), stillAsleep)
		}
		if view := drawn(m); !strings.Contains(view, "Reading notes") || !strings.Contains(view, "still asleep") {
			t.Errorf("the picker shows\n%s\nwant the row and why", view)
		}
	})

	t.Run("one that comes back once the user has moved on opens nothing", func(t *testing.T) {
		m, _ := bringBackModel(t, asleepRows, &restorerStub{})

		m, cmd := pressKeys(m, keyEnter)
		m, _ = pressKeys(m, press('?'))
		m, next := landBringBack(t, m, cmd)

		if m.Selected() != "" || quits(next) || m.modal != modalHelp {
			t.Errorf("selected %q, quits %v, modal %v; want the help left open", m.Selected(), quits(next), m.modal)
		}
	})

	t.Run("only the last open asked for attaches", func(t *testing.T) {
		rows := []Session{asleepRows[0], {Name: "figures-d4e5f6", Asleep: true}}
		m, _ := bringBackModel(t, rows, &restorerStub{})

		m, first := pressKeys(m, keyEnter)
		m, second := pressKeys(m, keyDown, keyEnter)

		m, next := landBringBack(t, m, first)
		if m.Selected() != "" || quits(next) {
			t.Errorf("selected %q, quits %v; want the earlier open to attach nothing", m.Selected(), quits(next))
		}
		if m, next = landBringBack(t, m, second); m.Selected() != "figures-d4e5f6" || !quits(next) {
			t.Errorf("selected %q, quits %v; want the last one picked", m.Selected(), quits(next))
		}
	})

	t.Run("a running session beside it is attached at once", func(t *testing.T) {
		restorer := &restorerStub{}
		m, _ := bringBackModel(t, asleepRows, restorer)

		m, cmd := pressKeys(m, keyDown, keyEnter)

		if m.Selected() != "zulu" || !quits(cmd) || len(restorer.asked) != 0 {
			t.Errorf("selected %q, quits %v, asked for %+v; want zulu picked, nothing brought back", m.Selected(), quits(cmd), restorer.asked)
		}
	})

	t.Run("Enter in its preview brings it back from there", func(t *testing.T) {
		restorer := &restorerStub{}
		m, _ := bringBackModel(t, asleepRows, restorer)
		m, _ = pressKeys(m, keySpaceMsg())

		m, follow := pressKeys(m, keyEnter)

		if !previewing(m) || m.Selected() != "" {
			t.Errorf("previewing %v, selected %q; want the preview still, nothing picked yet", previewing(m), m.Selected())
		}
		if m, next := landBringBack(t, m, follow); m.Selected() != "notes-a1b2c3" || !quits(next) {
			t.Errorf("selected %q, quits %v; want it picked", m.Selected(), quits(next))
		}
	})
}

func TestBurst_AnAsleepTriggerIsBroughtBackOnceTheOthersOpened(t *testing.T) {
	burst := func(t *testing.T, restorer *restorerStub) (Model, tea.Cmd) {
		t.Helper()
		m, _, _ := setupConfirmingBurst(t, []string{"alpha", "bravo", "charlie"})
		m.sessionRestorer = restorer
		rows := slices.Clone(m.sessions)
		for i := range rows {
			rows[i].Asleep = rows[i].Name != "alpha"
		}
		m.applySessions(rows)
		m, cmd := pressEnter(t, m)
		m, end := driveBurstToTerminal(t, m, cmd)
		complete, ok := end.(spawnCompleteMsg)
		if !ok {
			t.Fatalf("the burst ended in %T, want it complete", end)
		}
		if len(restorer.asked) != 0 {
			t.Fatalf("brought back %+v before the others were open", restorer.asked)
		}
		updated, next := m.Update(complete)
		return updated.(Model), next
	}

	t.Run("then attached here", func(t *testing.T) {
		restorer := &restorerStub{}
		m, cmd := burst(t, restorer)

		m, next := landBringBack(t, m, cmd)

		if m.Selected() != "charlie" || !quits(next) || len(restorer.asked) != 1 || restorer.asked[0].Name != "charlie" {
			t.Errorf("selected %q, quits %v, brought back %+v; want the trigger alone, attached", m.Selected(), quits(next), restorer.asked)
		}
	})

	t.Run("one that can't be stays marked, the opened ones unmarked", func(t *testing.T) {
		m, cmd := burst(t, &restorerStub{err: errors.New(stillAsleep)})

		m, next := landBringBack(t, m, cmd)

		if m.Selected() != "" || quits(next) || m.failures.said() != stillAsleep {
			t.Errorf("selected %q, quits %v, says %q; want the picker kept, saying why", m.Selected(), quits(next), m.failures.said())
		}
		if _, marked := m.selectedSessions["charlie"]; !marked || m.SelectedSessionCount() != 1 {
			t.Errorf("marked %v, want the trigger alone, for Enter to try again", m.selectedSessions)
		}
	})
}

// One killed comes back as its user opens its own row, and by nothing that opens a session
// by its name.
func TestOnlyItsRowBringsBackAKilledSession(t *testing.T) {
	killed := []Session{{Name: "alpha"}, {Name: "bravo", Killed: testNow.Add(-time.Hour)}}
	on := func(t *testing.T) (Model, *restorerStub) {
		m, _ := killPicker(t, prefs.ModeAll, killed, &snoozerStub{}, "alpha")
		return m, m.sessionRestorer.(*restorerStub)
	}
	run := func(cmd tea.Cmd) {
		if cmd != nil {
			_ = opened(cmd)
		}
	}
	for _, form := range []int{120, 73} {
		t.Run(fmt.Sprintf("enter on its row does, at %d cells, the preview open", form), func(t *testing.T) {
			m, restorer := on(t)
			m = openKilled(t, resizedTo(t, m, form, 40))
			m.highlight(lineID{lineKilledSession, "bravo"})
			m, _ = pressKeys(m, keySpace)
			_, cmd := pressKeys(m, keyEnter)
			if run(cmd); !slices.Equal(restorer.asked, killed[1:]) {
				t.Errorf("brought back %+v, want bravo, as it was killed", restorer.asked)
			}
		})
	}
	for name, asks := range map[string]SessionAsk{"kill": {Session: "bravo", Kill: true}, "snooze": {Session: "bravo"}} {
		t.Run("going back in from the "+name+" prompt doesn't", func(t *testing.T) {
			m, restorer := on(t)
			m = deliver(t, m, SessionsMsg{Sessions: []Session{{Name: "alpha"}, {Name: "bravo"}}})
			m.sessionSnoozer = &snoozerStub{working: []string{"bravo"}}
			m, _ = m.askEnd(asks.way(), Session{Name: "bravo"}, asks)
			m = deliver(t, m, SessionsMsg{Sessions: killed})
			m, cmd := pressKeys(stood(m), keyEsc)
			if len(restorer.asked) != 0 || m.Selected() != "bravo" || !quits(cmd) {
				t.Errorf("brought back %+v, selected %q; want it left, and gone as any that has ended is", restorer.asked, m.Selected())
			}
		})
	}
	t.Run("nor does the last of a burst", func(t *testing.T) {
		m, restorer := on(t)
		m.burstTrigger = "bravo"
		if m, _ := m.openBurstTrigger(); len(restorer.asked) != 0 || m.(Model).Selected() != "bravo" {
			t.Errorf("brought back %+v, selected %q", restorer.asked, m.(Model).Selected())
		}
	})
	t.Run("nor a search", func(t *testing.T) {
		m, restorer := on(t)
		m.searchDecide = func() (Session, error) { return killed[1], nil }
		if msg := m.searchDecisionCmd()(); msg != (searchDecisionMsg{}) || len(restorer.asked) != 0 {
			t.Errorf("it decided on %+v, bringing back %+v", msg, restorer.asked)
		}
	})
}
