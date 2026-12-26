package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
)

// The picker acts on the session the user was looking at, however the list has
// moved under them since: a key pressed as another line took the cursor's place
// or a tap as another took the row, was meant for what was there.

func TestAKeyMeantForWhatWasThereDoesNothing(t *testing.T) {
	for name, key := range map[string]tea.KeyPressMsg{
		"open": keyEnter, "snooze": press('z'), "kill": press('k'), "rename": press('r'), "preview": keySpace, "edit": press('e'), "pick": press('m'),
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, workingSessions(3)...)
			snoozer := &snoozerStub{}
			p.sessionSnoozer, p.sessionKiller, p.sessionLabeller = snoozer, &killerStub{}, &recordingLabeller{}
			p.history, p.projectEditor, p.aliasEditor = newPreviewHistory(keymapParityHistory{}), stubProjectEditor{}, stubAliasEditor{}
			did := func() bool {
				return p.Selected() != "" || p.modal != modalNone || p.activePage != PageSessions ||
					len(snoozer.asked) != 0 || len(p.selectedSessions) != 0 || p.flashText != ""
			}

			p.moveSessionCursor("s01")
			p.Model = listed(t, p.Model, without(workingSessions(3), "s01"))
			p.Model, _ = pressKeys(p.Model, key)
			if did() {
				t.Fatalf("pressed as s01 went, it acted on %s", selectedSessionName(t, p.Model))
			}
			if name == "pick" {
				return // It has entered the mode, picking nothing.
			}
			p.Model, _ = pressKeys(p.Model, key)
			if did() {
				t.Fatal("pressed twice as fast, it acted on what had just come there")
			}
			*p.now = p.now.Add(moveSettle)
			if p.Model, _ = pressKeys(p.Model, key); !did() {
				t.Errorf("pressed once the list had stood a moment, it did nothing")
			}
		})
	}
}

// So does a key that folds or hides a group, once what the cursor was on has
// given way to another line.
func TestAFoldMeantForAnotherLineDoesNothing(t *testing.T) {
	sessions := orderedSessions()
	for name, key := range map[string]tea.KeyPressMsg{"fold": keyRight, "hide": keyH} {
		t.Run(name, func(t *testing.T) {
			m, keeper, hider := byGroupModel(t)
			now := testNow
			m.now = func() time.Time { return now }
			m.moveSessionCursor("chart")
			m = listed(t, m, without(sessions, "chart"))
			did := func() bool { return len(keeper.kept) != 0 || len(hider.asked) != 0 }

			m, cmd := pressKeys(m, key)
			if cmd != nil {
				cmd()
			}
			if did() {
				t.Fatalf("pressed as chart went, it acted on %+v", idOf(m.sessionList.SelectedItem()))
			}
			now = now.Add(moveSettle)
			_, cmd = pressKeys(m, key)
			if cmd != nil {
				cmd()
			}
			if !did() {
				t.Error("pressed once the list had stood a moment, it did nothing")
			}
		})
	}
}

// The cursor goes with its session, so a key pressed as the list moves still
// opens the session it was pressed on.
func TestAKeyFollowsItsSession(t *testing.T) {
	sessions := workingSessions(5)
	p := watchedList(t, sessions...)
	p.moveSessionCursor("s03")
	p.Model = listed(t, p.Model, at(at(sessions, "s03", agents.Asking, 0), "s00", agents.Idle, time.Hour))
	m, cmd := pressKeys(p.Model, keyEnter)
	if m.Selected() != "s03" || !quits(cmd) {
		t.Errorf("Enter opened %q, want s03", m.Selected())
	}
}

func TestATapMeantForWhatWasThereDoesNothing(t *testing.T) {
	sessions := workingSessions(5)
	p := watchedList(t, sessions...)
	row := p.firstListRow() + screenRow(t, p.Model, "s03")
	p.Model = listed(t, p.Model, without(sessions, "s01"))

	if m, cmd := tapAt(t, p.Model, row); m.Selected() != "" || quits(cmd) {
		t.Errorf("a tap on s03's row as it moved opened %q", m.Selected())
	}
	if m, _ := tapAt(t, p.Model, p.firstListRow()+screenRow(t, p.Model, "s00")); m.Selected() != "s00" {
		t.Errorf("a tap on a row that hadn't moved opened %q, want s00", m.Selected())
	}
	*p.now = p.now.Add(moveSettle)
	if m, _ := tapAt(t, p.Model, row); m.Selected() != "s04" {
		t.Errorf("a tap once the list had stood a moment opened %q, want s04, which is there now", m.Selected())
	}
}

// A user who moves the cursor themselves is waited on for nothing.
func TestTheUsersOwnMovesAreActedOnAtOnce(t *testing.T) {
	p := watchedList(t, workingSessions(5)...)
	p.Model = listed(t, p.Model, without(workingSessions(5), "s00"))
	m, cmd := pressKeys(p.Model, keyDown, keyEnter)
	if m.Selected() != "s02" || !quits(cmd) {
		t.Errorf("Enter after an arrow opened %q, want s02", m.Selected())
	}
}

// The rows of the opening page come from nowhere the user looked, so its first
// key is acted on.
func TestTheFirstKeyOfAnOpeningPageActs(t *testing.T) {
	p := openedWith(Deps{InitialFilter: ""}, false)
	p.send(SessionsMsg{Sessions: bothSessions})
	p.send(ProjectsLoadedMsg{Projects: bothProjects})
	m, _ := pressKeys(p.Model, keyEnter)
	if m.Selected() != "alpha" {
		t.Errorf("Enter opened %q, want alpha", m.Selected())
	}
}
