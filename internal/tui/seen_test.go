package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// A key or a tap means what it meant on the list the user was looking at: it
// acts on the session it aimed at there, wherever the list has put it since, and
// on nothing where that has gone.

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

func TestAnArrowStepsByTheListTheUserSaw(t *testing.T) {
	sessions := workingSessions(5)
	between := at(sessions, "s04", agents.Working, 150*time.Second)
	for name, tt := range map[string]struct {
		from  string
		now   []Session
		keys  []tea.KeyPressMsg
		opens string
	}{
		"to the one below, another having come between": {"s01", between, []tea.KeyPressMsg{keyDown}, "s02"},
		"two down, past the one come between":           {"s01", between, []tea.KeyPressMsg{keyDown, keyDown}, "s03"},
		"from one that has gone, to the one after it":   {"s01", without(sessions, "s01"), []tea.KeyPressMsg{keyDown}, "s02"},
		"from the first, gone, to the one after it":     {"s00", without(sessions, "s00"), []tea.KeyPressMsg{keyDown}, "s01"},
		"to one that has gone, which opens nothing":     {"s01", without(sessions, "s02"), []tea.KeyPressMsg{keyDown}, ""},
		"past one that has gone":                        {"s01", without(sessions, "s02"), []tea.KeyPressMsg{keyDown, keyDown}, "s03"},
		"up to one that now stands elsewhere":           {"s03", at(sessions, "s02", agents.Asking, 0), []tea.KeyPressMsg{keyUp}, "s02"},
		"a screenful, to the end of the list as it was": {"s00", append(between, doing("new", agents.Idle, 0)), []tea.KeyPressMsg{pageDownKey}, "s04"},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, sessions...)
			snoozer := &snoozerStub{}
			p.sessionSnoozer = snoozer
			p.moveSessionCursor(tt.from)
			p.Model = listed(t, p.Model, tt.now)
			stepped, _ := pressKeys(p.Model, tt.keys...)

			if opened, _ := pressKeys(stepped, keyEnter); opened.Selected() != tt.opens {
				t.Errorf("Enter after it opened %q, want %q", opened.Selected(), tt.opens)
			}
			pressKeys(stepped, press('z'))
			if got := strings.Join(snoozer.asked, " "); got != tt.opens {
				t.Errorf("z after it snoozed %q, want %q", got, tt.opens)
			}
		})
	}
}

// A step to one that has gone leaves the cursor where it is, and a key pressed
// after it still means the one that has gone, though the list has stood a
// moment by then.
func TestAStepToOneThatHasGoneGoesNowhere(t *testing.T) {
	sessions := workingSessions(5)
	p := watchedList(t, sessions...)
	p.moveSessionCursor("s01")
	p.Model = listed(t, p.Model, without(sessions, "s02"))
	*p.now = p.now.Add(moveSettle - time.Millisecond)
	p.Model, _ = pressKeys(p.Model, keyDown)
	if got := selectedSessionName(t, p.Model); got != "s01" {
		t.Errorf("the cursor went to %s, want it left on s01", got)
	}
	*p.now = p.now.Add(moveSettle / 2)
	if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "" {
		t.Errorf("Enter opened %q, want nothing", m.Selected())
	}
	*p.now = p.now.Add(moveSettle)
	if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "s01" {
		t.Errorf("Enter once the list had stood a moment opened %q, want s01", m.Selected())
	}
}

// Steps that go nowhere, as an arrow held down on a lone session that has gone,
// put nothing off.
func TestAnArrowHeldDownWaitsNoLonger(t *testing.T) {
	p := watchedList(t, doing("gone", agents.Working, time.Minute))
	p.Model = listed(t, p.Model, []Session{doing("new", agents.Working, 0)})
	for range 4 {
		*p.now = p.now.Add(moveSettle / 3)
		p.Model, _ = pressKeys(p.Model, keyDown)
	}
	if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "new" {
		t.Errorf("Enter opened %q, want new, there for longer than a moment", m.Selected())
	}
}

// z z z puts to sleep the sessions that stood one under another as the user
// began, and none that came between them.
func TestSnoozingDownTheListTheUserSaw(t *testing.T) {
	sessions := workingSessions(5)
	p := watchedList(t, sessions...)
	snoozer := &snoozerStub{}
	p.sessionSnoozer = snoozer
	p.moveSessionCursor("s01")
	p.Model = listed(t, p.Model, at(sessions, "s04", agents.Working, 150*time.Second))
	pressKeys(p.Model, press('z'), press('z'))
	if got := strings.Join(snoozer.asked, " "); got != "s01 s02" {
		t.Errorf("snoozed %q, want s01 and s02", got)
	}
}

// Of two changes in one moment, a key means what it did before the first, for as
// long as that was what stood there a moment ago.
func TestTwoChangesInAMoment(t *testing.T) {
	sessions := workingSessions(5)
	first := at(sessions, "s04", agents.Working, 150*time.Second)
	second := at(first, "s03", agents.Working, 140*time.Second)
	for after, want := range map[time.Duration]string{
		250 * time.Millisecond: "s02", 350 * time.Millisecond: "s04", 550 * time.Millisecond: "s03",
	} {
		p := watchedList(t, sessions...)
		p.moveSessionCursor("s01")
		p.Model = listed(t, p.Model, first)
		*p.now = p.now.Add(200 * time.Millisecond)
		p.Model = listed(t, p.Model, second)
		*p.now = p.now.Add(after - 200*time.Millisecond)
		if m, _ := pressKeys(p.Model, keyDown, keyEnter); m.Selected() != want {
			t.Errorf("%s after the first change ↓⏎ opened %q, want %s", after, m.Selected(), want)
		}
	}
}

// What the user aimed at is acted on though it is on no line now.
func TestAKeyFindsItsSessionOffTheList(t *testing.T) {
	sessions := []Session{in(acmeAPI, doing("one", agents.Working, time.Minute)), in(acmeAPI, doing("two", agents.Working, 2*time.Minute))}
	p := watchedList(t, sessions...)
	p.sessionRestorer = &restorerStub{}
	p.sessionListMode = prefs.ModeByGroup
	p.rebuildSessionList()
	p.moveSessionCursor("one")
	slept := slices.Clone(sessions)
	slept[1].Asleep = true
	p.Model = listed(t, p.Model, slept)
	_, cmd := pressKeys(p.Model, keyDown, keyEnter)
	if cmd == nil {
		t.Fatal("Enter did nothing, want two brought back from the line it is folded into")
	}
	if msg, ok := cmd().(broughtBackMsg); !ok || msg.name != "two" {
		t.Errorf("Enter led to %+v, want two brought back", msg)
	}
}

func TestATapOpensWhatTheUserSawOnItsRow(t *testing.T) {
	sessions := workingSessions(5)
	left := without(sessions, "s01")
	for name, filtering := range map[string]bool{"on the list": false, "with the filter's box open": true} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, sessions...)
			if filtering {
				p.Model, _ = pressKeys(p.Model, keySlash, press('s'))
			}
			row := func(name string) int { return p.firstListRow() + screenRow(t, p.Model, name) }
			gone, moved, still := row("s01"), row("s03"), row("s00")
			p.Model = listed(t, p.Model, left)

			for name, tt := range map[string]struct {
				row  int
				want string
			}{"one that has gone": {gone, ""}, "one that moved": {moved, "s03"}, "one that never did": {still, "s00"}} {
				if m, _ := tapAt(t, p.Model, tt.row); m.Selected() != tt.want {
					t.Errorf("a tap on %s opened %q, want %q", name, m.Selected(), tt.want)
				}
			}
			*p.now = p.now.Add(moveSettle)
			if m, _ := tapAt(t, p.Model, moved); m.Selected() != "s04" {
				t.Errorf("a tap once the list had stood a moment opened %q, want s04, which is there now", m.Selected())
			}
		})
	}
}

// The row under the cursor changing says nothing of another the user taps.
func TestATapIsKeptThoughTheCursorsRowChanged(t *testing.T) {
	sessions := workingSessions(5)
	p := watchedList(t, sessions...)
	p.moveSessionCursor("s04")
	row := p.firstListRow() + screenRow(t, p.Model, "s02")
	p.Model = listed(t, p.Model, without(sessions, "s04"))
	if m, _ := tapAt(t, p.Model, row); m.Selected() != "s02" {
		t.Errorf("the tap opened %q, want s02", m.Selected())
	}
}

// A finger down on a session opens it as it lifts, though the list moved in
// between, or its row's moment passed.
func TestATapThatTheListMovedUnder(t *testing.T) {
	sessions := workingSessions(5)
	for name, tt := range map[string]struct{ before, during []Session }{
		"moved as it was down":            {sessions, without(sessions, "s01")},
		"moved before, long as it lifted": {without(sessions, "s01"), nil},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, sessions...)
			row := p.firstListRow() + screenRow(t, p.Model, "s03")
			p.Model = listed(t, p.Model, tt.before)
			p.Model = asModel(t, dropCmd(p.Update(tea.MouseClickMsg{Y: row, Button: tea.MouseLeft})))
			if tt.during != nil {
				p.Model = listed(t, p.Model, tt.during)
			}
			*p.now = p.now.Add(moveSettle)
			m := asModel(t, dropCmd(p.Update(tea.MouseReleaseMsg{Y: row, Button: tea.MouseLeft})))
			if m.Selected() != "s03" {
				t.Errorf("it opened %q, want s03", m.Selected())
			}
		})
	}
}

// The Projects page moves under a hand as the sessions do.
func TestAProjectIsTheOneTheUserSaw(t *testing.T) {
	stored := []project.Project{{Path: "/code/one", Name: "one"}, {Path: "/code/two", Name: "two"}, {Path: "/code/three", Name: "three"}}
	lost := func(path string) []project.Project {
		return slices.DeleteFunc(slices.Clone(stored), func(p project.Project) bool { return p.Path == path })
	}
	added := slices.Insert(slices.Clone(stored), 1, project.Project{Path: "/code/new", Name: "new"})
	for name, tt := range map[string]struct {
		now  []project.Project
		keys []tea.KeyPressMsg
		tap  int // the project tapped, by its place, with no keys
		want string
	}{
		"Enter on one that has gone":                   {lost("/code/one"), []tea.KeyPressMsg{keyEnter}, 0, ""},
		"an arrow from one that has gone":              {lost("/code/one"), []tea.KeyPressMsg{keyDown, keyEnter}, 0, "/code/two"},
		"an arrow past one come between":               {added, []tea.KeyPressMsg{keyDown, keyEnter}, 0, "/code/two"},
		"a tap on one that moved":                      {added, nil, 1, "/code/two"},
		"a tap on one that has gone":                   {lost("/code/two"), nil, 1, ""},
		"delete, which asks of the one that was there": {lost("/code/one"), []tea.KeyPressMsg{press('d')}, 0, ""},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t)
			creator := &recordingCreator{}
			p.sessionCreator, p.activePage = creator, PageProjects
			p.Model = asModel(t, dropCmd(p.Update(ProjectsLoadedMsg{Projects: stored})))
			p.projectList.Select(0)
			p.Model = stood(p.Model)
			row := screenRowOf(t, p.Model, stored[tt.tap].Path)
			p.Model = asModel(t, dropCmd(p.Update(ProjectsLoadedMsg{Projects: tt.now})))

			var cmd tea.Cmd
			if tt.keys != nil {
				p.Model, cmd = pressKeys(p.Model, tt.keys...)
			} else {
				p.Model, cmd = tapAt(t, p.Model, row)
			}
			if cmd != nil {
				cmd()
			}
			if creator.dir != tt.want || p.modal != modalNone {
				t.Errorf("a session was made in %q, modal %v; want %q", creator.dir, p.modal, tt.want)
			}
		})
	}
}

// A cursor the picker puts on the session it was opened for, as the projects
// land behind the listing, was on the first row by no one's choice, so a key
// pressed at once means that session. A tap means what its row showed.
func TestAKeyAsThePickerOpens(t *testing.T) {
	m := Build(Deps{Lister: fakeLister{}, ProjectStore: stubProjectStore{}, InitialMode: prefs.ModeByState, Capture: CaptureSeeds{Cursor: "s02"}, AgesAsOf: func() time.Time { return testNow }})
	m = listed(t, resizedTo(t, m, 100, 40), workingSessions(4))
	m = asModel(t, dropCmd(m.Update(ProjectsLoadedMsg{})))
	if got := selectedSessionName(t, m); got != "s02" {
		t.Fatalf("the picker opened on %q, want s02", got)
	}
	if opened, _ := pressKeys(m, keyEnter); opened.Selected() != "s02" {
		t.Errorf("Enter opened %q, want s02", opened.Selected())
	}
	if tapped, _ := tapAt(t, m, m.firstListRow()+screenRow(t, m, "s00")); tapped.Selected() != "s00" {
		t.Errorf("the tap opened %q, want s00", tapped.Selected())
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
