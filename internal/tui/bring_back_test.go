package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/backendtest"
)

// restorerStub brings back whatever it is asked to, or fails with err,
// recording each session asked for.
type restorerStub struct {
	err   error
	asked []Session
}

func (r *restorerStub) BringBack(s Session) error {
	r.asked = append(r.asked, s)
	return r.err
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
	msg, ok := cmd().(broughtBackMsg)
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
		if m.Selected() != "" || len(restorer.asked) != 0 {
			t.Fatalf("selected %q, asked for %+v at once; want it left to the command", m.Selected(), restorer.asked)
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

		if m.Selected() != "" || quits(next) || m.flashText != stillAsleep {
			t.Errorf("selected %q, quits %v, flash %q; want the picker kept, saying %q", m.Selected(), quits(next), m.flashText, stillAsleep)
		}
		if view := drawn(m); !strings.Contains(view, "Reading notes") || !strings.Contains(view, "still asleep") {
			t.Errorf("the picker shows\n%s\nwant the row and why", view)
		}
	})

	t.Run("one that comes back once the user has moved on opens nothing", func(t *testing.T) {
		m, _ := bringBackModel(t, asleepRows, &restorerStub{})

		m, cmd := pressKeys(m, keyEnter)
		m, _ = pressKeys(m, press('k'))
		m, next := landBringBack(t, m, cmd)

		if m.Selected() != "" || quits(next) || m.modal != modalKillConfirm {
			t.Errorf("selected %q, quits %v, modal %v; want the kill prompt left open", m.Selected(), quits(next), m.modal)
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

	t.Run("Enter in its preview brings it back from the list", func(t *testing.T) {
		restorer := &restorerStub{}
		m, _ := bringBackModel(t, asleepRows, restorer)
		m, _ = pressKeys(m, keySpaceMsg())

		m, cmd := pressKeys(m, keyEnter)
		if m.activePage != pagePreview || cmd == nil {
			t.Fatalf("page %v, command %v; want the preview's ask to attach", m.activePage, cmd != nil)
		}
		updated, follow := m.Update(cmd())
		m = updated.(Model)

		if m.activePage != PageSessions || m.Selected() != "" {
			t.Errorf("page %v, selected %q; want the list, nothing picked yet", m.activePage, m.Selected())
		}
		back, ok := batchedMsg[broughtBackMsg](follow)
		if !ok {
			t.Fatal("the session was never brought back")
		}
		updated, next := m.Update(back)
		if got := updated.(Model).Selected(); got != "notes-a1b2c3" || !quits(next) {
			t.Errorf("selected %q, quits %v; want it picked", got, quits(next))
		}
	})
}

// batchedMsg is the message of type M that cmd's batch ends in, if one is.
func batchedMsg[M tea.Msg](cmd tea.Cmd) (msg M, ok bool) {
	batch, _ := cmd().(tea.BatchMsg)
	for _, c := range batch {
		if c == nil {
			continue
		}
		if msg, ok = c().(M); ok {
			return msg, true
		}
	}
	return msg, false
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

		if m.Selected() != "" || quits(next) || m.flashText != stillAsleep {
			t.Errorf("selected %q, quits %v, flash %q; want the picker kept, saying why", m.Selected(), quits(next), m.flashText)
		}
		if _, marked := m.selectedSessions["charlie"]; !marked || m.SelectedSessionCount() != 1 {
			t.Errorf("marked %v, want the trigger alone, for Enter to try again", m.selectedSessions)
		}
	})
}

func TestKillPrompt_AnAsleepSessionIsDeleted(t *testing.T) {
	m, _ := bringBackModel(t, asleepRows, &restorerStub{})

	asleep, _ := pressKeys(m, press('k'))
	if view := drawn(asleep); !strings.Contains(view, "Reading notes") || !strings.Contains(view, "Deletes the session. Can't be undone.") {
		t.Errorf("the prompt reads\n%s\nwant it to say the session is deleted", view)
	}

	running, _ := pressKeys(m, keyDown, press('k'))
	if view := drawn(running); !strings.Contains(view, "Ends the session. Can't be undone.") {
		t.Errorf("the prompt reads\n%s\nwant a running session ended", view)
	}
}
