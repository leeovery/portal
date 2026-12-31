package tui

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
)

// A key or a tap means what it meant on the list the user was looking at, or
// nothing. TestAListThatMovesUnderTheUser holds it to a model of the rules; these
// are the cases with a story.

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
				return p.Selected() != "" || p.modal != modalNone || previewing(p.Model) ||
					len(snoozer.snoozed(p.Model)) != 0 || len(p.selectedSessions) != 0 || p.flashText != "" || len(p.acts) != 0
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

// So does Space with the preview open, which it would close: it may have been meant for a
// heading.
func TestSpaceAsTheListMovesLeavesThePreviewOpen(t *testing.T) {
	p := watchedList(t, workingSessions(3)...)
	p.history = newPreviewHistory(keymapParityHistory{})
	p.Model = resizedTo(t, p.Model, 120, 30)
	p.moveSessionCursor("s01")
	p.Model, _ = pressKeys(p.Model, keySpace)
	if p.previewForm() != previewBeside {
		t.Fatalf("setup: the preview is in form %d, want beside the list", p.previewForm())
	}

	p.Model = listed(t, p.Model, without(workingSessions(3), "s01"))
	if p.Model, _ = pressKeys(p.Model, keySpace); !previewing(p.Model) {
		t.Fatal("pressed as s01 went, it closed the preview")
	}
	*p.now = p.now.Add(moveSettle)
	if p.Model, _ = pressKeys(p.Model, keySpace); previewing(p.Model) {
		t.Error("pressed once the list had stood a moment, it left the preview open")
	}
}

// So does a key that folds or hides a group, once what the cursor was on has
// given way to another line.
func TestAFoldMeantForAnotherLineDoesNothing(t *testing.T) {
	sessions := orderedSessions()
	for name, tt := range map[string]struct {
		key  tea.KeyPressMsg
		on   lineID
		gone []string
	}{
		"fold": {keyEnter, groupLine("lumen"), []string{"chart", "mast"}}, "fold by space": {keySpace, groupLine("lumen"), []string{"chart", "mast"}},
		"hide": {keyH, lineID{lineSession, "chart"}, []string{"chart"}},
	} {
		t.Run(name, func(t *testing.T) {
			m, keeper, hider := byGroupModel(t)
			now := testNow
			m.now = func() time.Time { return now }
			m.highlight(tt.on)
			m = listed(t, m, slices.DeleteFunc(slices.Clone(sessions), func(s Session) bool { return slices.Contains(tt.gone, s.Name) }))
			did := func(m Model) bool {
				m.SeeThrough(io.Discard)
				return len(keeper.kept) != 0 || len(hider.asked) != 0
			}

			m, _ = pressKeys(m, tt.key)
			if did(m) {
				t.Fatalf("pressed as %v went, it acted on %+v", tt.on, idOf(m.sessionList.SelectedItem()))
			}
			now = now.Add(moveSettle)
			if m, _ = pressKeys(m, tt.key); !did(m) {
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
	p.Model = listed(t, p.Model, at(at(sessions, "s03", agents.Asking, 0), "s00", agents.Shell, time.Hour))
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
		to    string
		opens bool
	}{
		"to the one below, another having come between": {"s01", between, []tea.KeyPressMsg{keyDown}, "s02", true},
		"two down, past the one come between":           {"s01", between, []tea.KeyPressMsg{keyDown, keyDown}, "s03", true},
		"up to one that now stands elsewhere":           {"s03", at(sessions, "s02", agents.Asking, 0), []tea.KeyPressMsg{keyUp}, "s02", true},
		"to one that has gone, so on past it":           {"s01", without(sessions, "s02"), []tea.KeyPressMsg{keyDown}, "s03", false},
		"and on from there":                             {"s01", without(sessions, "s02"), []tea.KeyPressMsg{keyDown, keyDown}, "s04", false},
		"from one that has gone":                        {"s01", without(sessions, "s01"), []tea.KeyPressMsg{keyDown}, "s03", false},
		"a screenful, to an end that has moved":         {"s00", append(between, doing("new", agents.Shell, time.Hour)), []tea.KeyPressMsg{pageDownKey}, "new", false},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, sessions...)
			snoozer := &snoozerStub{}
			p.sessionSnoozer = snoozer
			p.moveSessionCursor(tt.from)
			p.Model = listed(t, p.Model, tt.now)
			p.Model, _ = pressKeys(p.Model, tt.keys...)
			if got := selectedSessionName(t, p.Model); got != tt.to {
				t.Errorf("the highlight went to %s, want %s", got, tt.to)
			}
			want := ""
			if tt.opens {
				want = tt.to
			}
			zed, _ := pressKeys(p.Model, press('z'))
			if got := strings.Join(snoozer.snoozed(zed), " "); got != want {
				t.Errorf("straight after, z snoozed %q, want %q", got, want)
			}
			if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != want {
				t.Errorf("straight after, Enter opened %q, want %q", m.Selected(), want)
			}
			*p.now = p.now.Add(moveSettle)
			if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != tt.to {
				t.Errorf("a moment later Enter opened %q, want %s", m.Selected(), tt.to)
			}
		})
	}
}

// The keys rest from the arrow that went elsewhere, not from the change, which
// may be nearly a moment old by then; and on from the next arrow.
func TestAnArrowThatWentElsewhereRestsTheKeys(t *testing.T) {
	sessions := workingSessions(5)
	p := watchedList(t, sessions...)
	p.moveSessionCursor("s01")
	p.Model = listed(t, p.Model, without(sessions, "s02"))
	*p.now = p.now.Add(moveSettle - time.Millisecond)
	p.Model, _ = pressKeys(p.Model, keyDown)
	*p.now = p.now.Add(moveSettle / 2)
	if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "" {
		t.Errorf("Enter after it opened %q, want nothing", m.Selected())
	}
	p.Model, _ = pressKeys(p.Model, keyDown)
	if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "" {
		t.Errorf("another arrow, then Enter, opened %q, want nothing", m.Selected())
	}
	*p.now = p.now.Add(moveSettle)
	if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "s04" {
		t.Errorf("a moment later Enter opened %q, want s04", m.Selected())
	}
}

// What moved the highlight behind a prompt was never seen, so the keys rest once
// it closes, however long ago that was.
func TestTheHighlightMovedBehindAPrompt(t *testing.T) {
	sessions := workingSessions(3)
	for name, tt := range map[string]struct {
		open, shut tea.Msg
		now        []Session
		opens      string
	}{
		"help, its session gone":         {press('?'), keyEsc, without(sessions, "s01"), ""},
		"help, its session where it was": {press('?'), keyEsc, without(sessions, "s00"), "s01"},
		"the themes, its session gone":   {press('t'), keyEsc, without(sessions, "s01"), ""},
		"the themes, its session still":  {press('t'), keyEsc, without(sessions, "s00"), "s01"},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, sessions...)
			p.history = newPreviewHistory(keymapParityHistory{})
			p.themeState.source = themesIn(t, t.TempDir())
			p.moveSessionCursor("s01")
			p.Model = asModel(t, dropCmd(p.Update(tt.open)))
			if p.modal == modalNone && p.activePage == PageSessions {
				t.Fatal("setup: nothing opened over the list")
			}
			p.Model = listed(t, p.Model, tt.now)
			*p.now = p.now.Add(time.Minute)
			p.Model = asModel(t, dropCmd(p.Update(tt.shut)))
			if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != tt.opens {
				t.Errorf("Enter opened %q, want %q", m.Selected(), tt.opens)
			}
			*p.now = p.now.Add(moveSettle)
			if m, _ := pressKeys(p.Model, keyEnter); m.Selected() == "" {
				t.Error("Enter a moment later opened nothing")
			}
		})
	}
}

// What a group hidden by h leaves behind is not stepped through: each arrow
// moves, and no key reaches one of the group's.
func TestArrowsAfterHidingAGroup(t *testing.T) {
	p := watchedList(t, orderedSessions()...)
	p.sessionListMode, p.groupEditor = prefs.ModeByGroup, &groupHiderStub{}
	p.rebuildSessionList()
	p.moveSessionCursor("chart")
	p.Model = stood(p.Model)
	p.Model, _ = pressKeys(p.Model, keyH)
	hidden := orderedCatalog("Lumen")
	p.Model = asModel(t, dropCmd(p.Update(ProjectsLoadedMsg{Projects: hidden.Projects, Groups: hidden.Groups})))
	for range 6 {
		was := idOf(p.sessionList.SelectedItem())
		*p.now = p.now.Add(moveSettle / 3)
		p.Model, _ = pressKeys(p.Model, keyDown)
		if idOf(p.sessionList.SelectedItem()) == was {
			t.Errorf("the arrow stayed on %v", was)
		}
		if m, _ := pressKeys(p.Model, keyEnter); m.Selected() == "chart" || m.Selected() == "mast" {
			t.Errorf("Enter opened %s, of the hidden group", m.Selected())
		}
	}
}

// A run of taps, each a moment's third after the last, puts nothing off: one a
// second after the list changed means what is there now.
func TestTapsInARunMarkWhatIsThere(t *testing.T) {
	sessions := workingSessions(6)
	p := watchedList(t, sessions...)
	p.multiSelectMode = true
	row := p.firstListRow() + screenRow(t, p.Model, "s03")
	p.Model = listed(t, p.Model, without(sessions, "s00"))
	for range 10 {
		*p.now = p.now.Add(moveSettle / 3)
		p.Model, _ = tapAt(t, p.Model, row)
	}
	p.selectedSessions = nil
	if p.Model, _ = tapAt(t, p.Model, row); !p.IsSessionSelected("s04") {
		t.Errorf("the tap marked %v, want s04, on that row for a second", p.selectedSessions)
	}
}

func TestAResizeForgetsNothing(t *testing.T) {
	sessions := workingSessions(5)
	p := watchedList(t, sessions...)
	p.moveSessionCursor("s01")
	moved, still := p.firstListRow()+screenRow(t, p.Model, "s03"), p.firstListRow()+screenRow(t, p.Model, "s00")
	p.Model = resizedTo(t, listed(t, p.Model, without(sessions, "s01")), 120, 10)
	if lately := p.lately(); len(lately) != 2 || lately[1].height == p.termHeight {
		t.Fatal("setup: the resize left the list as it was")
	}
	if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "" {
		t.Errorf("Enter, meant for the one gone, opened %q", m.Selected())
	}
	if m, _ := tapAt(t, p.Model, moved); m.Selected() != "" {
		t.Errorf("a tap where s03 was opened %q", m.Selected())
	}
	if m, _ := tapAt(t, p.Model, still); m.Selected() != "s00" {
		t.Errorf("a tap where s00 has been throughout opened %q", m.Selected())
	}
}

// coldOver is a cold start, whose rows from before the restore show as the
// restored ones land.
func coldOver(t *testing.T, deps Deps, before, after []Session) (shown, m Model) {
	t.Helper()
	deps.InitialMode, deps.AgesAsOf = prefs.ModeByState, func() time.Time { return testNow }
	p := openedWith(deps, true)
	p.now = func() time.Time { return testNow }
	p.send(ProjectsLoadedMsg{Projects: bothProjects})
	p.dismissLoading()
	p.send(SessionsMsg{Sessions: before})
	shown = p.Model
	p.send(SessionsMsg{Sessions: after, afterRestore: true})
	return shown, p.Model
}

func TestAKeyAsThePickerOpens(t *testing.T) {
	t.Run("a launch filter, whose rows alone are opened", func(t *testing.T) {
		sessions := append(workingSessions(4), doing("fix-one", agents.Working, time.Hour), doing("fix-two", agents.Working, 2*time.Hour))
		_, m := coldOver(t, Deps{InitialFilter: "fix"}, sessions, sessions)
		for range 4 {
			m, _ = pressKeys(m, keyDown)
			if opened, _ := pressKeys(m, keyEnter); opened.Selected() != "" && !strings.HasPrefix(opened.Selected(), "fix") {
				t.Errorf("↓⏎ opened %s, which the filter hides", opened.Selected())
			}
		}
	})
	t.Run("an order the restore changed", func(t *testing.T) {
		before := workingSessions(4)
		_, m := coldOver(t, Deps{}, before, append(at(before, "s02", agents.Asking, 0), doing("new", agents.Asking, time.Hour)))
		if m, _ = pressKeys(m, keyDown, keyEnter); m.Selected() != "" {
			t.Errorf("↓⏎ opened %q, want nothing: the cursor had moved from s00 to s02, on no one's say", m.Selected())
		}
	})
	t.Run("a tap on a list longer than the screen", func(t *testing.T) {
		before := workingSessions(40)
		shown, m := coldOver(t, Deps{Capture: CaptureSeeds{Cursor: "s39"}}, before, before)
		row := shown.firstListRow() + screenRow(t, shown, "s04")
		if m, _ = tapAt(t, m, row); m.Selected() != "s04" {
			t.Errorf("the tap opened %q, want s04, drawn there as the finger came down", m.Selected())
		}
	})
	t.Run("the first list, which moved under no one", func(t *testing.T) {
		m := Build(Deps{Lister: fakeLister{}, ProjectStore: stubProjectStore{}, InitialMode: prefs.ModeByState, Capture: CaptureSeeds{Cursor: "s02"}, AgesAsOf: func() time.Time { return testNow }})
		m = listed(t, resizedTo(t, m, 100, 40), workingSessions(4))
		m = asModel(t, dropCmd(m.Update(ProjectsLoadedMsg{})))
		if opened, _ := pressKeys(m, keyEnter); opened.Selected() != "s02" {
			t.Errorf("Enter opened %q, want s02, which it opened on", opened.Selected())
		}
	})
}

// Each Enter was typed at no match, though one has come since.
func TestAFilterWhoseFirstMatchHasJustCome(t *testing.T) {
	p := watchedList(t, workingSessions(3)...)
	p.Model, _ = pressKeys(p.Model, keySlash, press('n'), press('e'), press('w'))
	p.Model = listed(t, p.Model, append(workingSessions(3), doing("new", agents.Working, 0)))
	p.Model, _ = pressKeys(p.Model, keyEnter)
	if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "" {
		t.Errorf("⏎⏎ opened %q, which was in no list the user saw", m.Selected())
	}
	*p.now = p.now.Add(moveSettle)
	if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "new" {
		t.Errorf("Enter a moment later opened %q, want new", m.Selected())
	}
}

// What closes the box or takes the band down gives the user the list as it now
// is, so an arrow after it goes by that. Typing does too, but a match that comes by
// itself is a change like any other, and an arrow goes by what was there.
func TestTheUsersOwnKeysForgetTheListBefore(t *testing.T) {
	sessions := workingSessions(5)
	between, first := at(sessions, "s04", agents.Working, 150*time.Second), append(slices.Clone(sessions), doing("s0-new", agents.Asking, 0))
	for name, tt := range map[string]struct {
		before []tea.KeyPressMsg
		now    []Session
		after  []tea.KeyPressMsg
		to     string
	}{
		"typed, nothing pressed since": {[]tea.KeyPressMsg{keySlash, press('s')}, first, nil, "s00"},
		"another letter":               {[]tea.KeyPressMsg{keySlash, press('s')}, first, []tea.KeyPressMsg{press('0')}, "s0-new"},
		"esc out of an empty box":      {[]tea.KeyPressMsg{keySlash}, between, []tea.KeyPressMsg{keyEsc}, "s04"},
		"the band's esc":               {nil, between, []tea.KeyPressMsg{keyEsc}, "s04"},
		"the band standing, no press":  {nil, between, nil, "s02"},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, sessions...)
			stop := restartedAt(testNow.Add(-time.Hour))
			with := func(rows []Session) SessionsMsg {
				return SessionsMsg{Sessions: append(slices.Clone(rows), ran("zed", agents.Waiting, time.Hour)), Stop: stop}
			}
			p.Model = stood(asModel(t, dropCmd(p.Update(with(sessions)))))
			if bandText(p.Model) == "" {
				t.Fatal("no band stands, want the stop's")
			}
			p.moveSessionCursor("s01")
			p.Model, _ = pressKeys(p.Model, tt.before...)
			p.Model = asModel(t, dropCmd(p.Update(with(tt.now))))
			p.Model, _ = pressKeys(p.Model, tt.after...)
			from := idOf(p.highlighted())
			if p.Model, _ = pressKeys(p.Model, keyDown); selectedSessionName(t, p.Model) != tt.to {
				t.Errorf("from %v the arrow went to %s, want %s", from, selectedSessionName(t, p.Model), tt.to)
			}
		})
	}
}

// The stop told of in another picker, its sessions opened there, moves rows as
// any change does: a key in that moment means the session it was pressed on.
func TestAStopToldOfElsewhereIsAChange(t *testing.T) {
	rows := []Session{ran("ledger", agents.Asking, time.Hour), ran("mast", agents.Waiting, time.Hour), doing("dock", agents.Working, time.Hour)}
	p := watchedList(t, rows...)
	stop := restartedAt(testNow.Add(-time.Hour))
	p.Model = stood(asModel(t, dropCmd(p.Update(SessionsMsg{Sessions: rows, Stop: stop}))))
	p.moveSessionCursor("ledger")
	row := p.firstListRow() + screenRow(t, p.Model, "mast")

	stop.Untold = false
	since := []Session{doing("ledger", agents.Shell, 0), rows[1], rows[2]}
	p.Model = asModel(t, dropCmd(p.Update(SessionsMsg{Sessions: since, Stop: stop})))
	if m, _ := pressKeys(p.Model, keyDown); selectedSessionName(t, m) != "mast" {
		t.Errorf("the arrow went to %s, want mast, which was below as it was pressed", selectedSessionName(t, m))
	}
	p.sessionRestorer = &restorerStub{}
	m, cmd := tapAt(t, p.Model, row)
	if cmd == nil {
		t.Fatalf("the tap on mast's row did nothing, the picker's pick %q", m.Selected())
	}
	if msg, ok := opened(cmd).(broughtBackMsg); !ok || msg.back.session.Name != "mast" {
		t.Errorf("the tap brought back %+v, want mast, drawn there as the finger came down", msg)
	}
}

// The band that tells of the stop stands over the list beside the preview, and under
// one over the whole screen, so opening that and closing it moves no row: a tap means
// the line drawn there, and the box is as tall as the list.
func TestATapAfterThePreviewUnderTheStopsBand(t *testing.T) {
	sessions := append(workingSessions(5), ran("zed", agents.Waiting, time.Hour))
	for form, width := range map[previewForm]int{previewBeside: 120, previewWhole: 73} {
		t.Run(fmt.Sprintf("at %d cells", width), func(t *testing.T) {
			p := watchedList(t, sessions...)
			p.history = newPreviewHistory(keymapParityHistory{})
			p.Model = resizedTo(t, p.Model, width, 36)
			p.Model = stood(asModel(t, dropCmd(p.Update(SessionsMsg{Sessions: sessions, Stop: restartedAt(testNow.Add(-time.Hour))}))))
			if bandText(p.Model) == "" {
				t.Fatal("no band stands, want the stop's")
			}
			row := screenRowOf(t, p.Model, "s02")
			opened, _ := pressKeys(p.Model, keySpace)
			if opened.previewForm() != form || len(screen(opened)) != 36 {
				t.Fatalf("setup: the preview is in form %d, the screen %d rows", opened.previewForm(), len(screen(opened)))
			}
			if form == previewBeside {
				if m, _ := tapAt(t, opened, row); m.Selected() != "s02" {
					t.Errorf("beside the preview a tap on s02 opened %q", m.Selected())
				}
			}
			shut, _ := pressKeys(opened, keySpace)
			if now := screenRowOf(t, shut, "s02"); now != row {
				t.Errorf("s02 is drawn on row %d, want %d still", now, row)
			}
			if m, _ := tapAt(t, shut, row); m.Selected() != "s02" {
				t.Errorf("the tap opened %q, want s02, drawn there", m.Selected())
			}
		})
	}
}

// An arrow with no match to go to means nothing on the list before the screen
// changed size and nothing on this one, so it rests no key.
func TestAnArrowOverNoMatchesRestsNothing(t *testing.T) {
	p := watchedList(t, workingSessions(5)...)
	p.Model, _ = pressKeys(p.Model, keySlash, press('q'))
	p.Model = resizedTo(t, p.Model, 90, 30)
	if m, _ := pressKeys(p.Model, keyDown, keyEsc, keyEnter); m.Selected() != "s00" {
		t.Errorf("Enter opened %q, want s00, which the filter began on", m.Selected())
	}
}

// The keys go from the find box to what it found as the user saw it: a match come since
// at the top isn't what Enter meant, nor an arrow either way.
func TestGoingToTheMatchesGoesByTheListTheUserSaw(t *testing.T) {
	sessions := workingSessions(5)
	for name, tt := range map[string]struct {
		key   tea.KeyPressMsg
		now   []Session
		to    string
		rests bool
	}{
		"Enter, another come first": {keyEnter, at(sessions, "s04", agents.Asking, 0), "s00", false},
		"tab, the same":             {keyTab, at(sessions, "s04", agents.Asking, 0), "s00", false},
		"down, the first gone":      {keyDown, without(sessions, "s00"), "s01", true},
		"up, another come first":    {keyUp, at(sessions, "s04", agents.Asking, 0), "s00", false},
		"up, the first gone":        {keyUp, without(sessions, "s00"), "s01", true},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, sessions...)
			p.Model, _ = pressKeys(p.Model, keySlash, press('s'))
			p.Model = listed(t, p.Model, tt.now)
			m, _ := pressKeys(p.Model, tt.key)
			requireCursorRow(t, m, tt.to)
			if m.keysRest() != tt.rests || m.Selected() != "" {
				t.Errorf("the keys rest: %v, want %v; opened %q", m.keysRest(), tt.rests, m.Selected())
			}
		})
	}
}

// An arrow held down goes round the list as it is, not on at one that has gone.
func TestAnArrowHeldOverAShortListReachesANewSession(t *testing.T) {
	sessions := workingSessions(2)
	p := watchedList(t, sessions...)
	p.Model = listed(t, p.Model, append(without(sessions, "s01"), doing("new", agents.Working, time.Hour)))
	reached := false
	for range 20 {
		*p.now = p.now.Add(moveSettle / 6)
		p.Model, _ = pressKeys(p.Model, keyDown)
		reached = reached || selectedSessionName(t, p.Model) == "new"
	}
	if !reached {
		t.Error("held for a second, the arrow never reached the new session")
	}
}

// z ↓ z puts to sleep the sessions that stood one under another as the user
// began, and none that came between them.
func TestSnoozingDownTheListTheUserSaw(t *testing.T) {
	sessions := workingSessions(5)
	p := watchedList(t, sessions...)
	snoozer := &snoozerStub{}
	p.sessionSnoozer = snoozer
	p.moveSessionCursor("s01")
	p.Model = listed(t, p.Model, at(sessions, "s04", agents.Working, 150*time.Second))
	m, _ := pressKeys(p.Model, press('z'), keyDown, press('z'))
	if got := strings.Join(snoozer.snoozed(m), " "); got != "s01 s02" {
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

// One folded into a line is on none of its own, so no key or tap reaches it.
func TestOneFoldedAwayIsNotActedOn(t *testing.T) {
	sessions := []Session{in(acmeAPI, doing("one", agents.Working, time.Minute)), in(acmeAPI, doing("two", agents.Working, 2*time.Minute))}
	p := watchedList(t, sessions...)
	p.sessionRestorer = &restorerStub{}
	p.sessionListMode = prefs.ModeByGroup
	p.rebuildSessionList()
	catalog := orderedCatalog()
	p.Model = asModel(t, dropCmd(p.Update(ProjectsLoadedMsg{Projects: catalog.Projects, Groups: catalog.Groups})))
	p.setFolded(groupLine("lumen"), true)
	p.moveSessionCursor("one")
	p.Model = stood(p.Model)
	row := p.firstListRow() + screenRow(t, p.Model, "two")
	moved := slices.Clone(sessions)
	moved[1] = in(lumenApp, moved[1])
	p.Model = listed(t, p.Model, moved)
	if m, cmd := pressKeys(p.Model, keyDown, keyEnter); cmd != nil || m.Selected() != "" {
		t.Errorf("↓⏎ acted, opening %q", m.Selected())
	}
	if m, cmd := tapAt(t, p.Model, row); cmd != nil || m.Selected() != "" {
		t.Errorf("a tap where it was acted, opening %q", m.Selected())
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

// Clearing a filter leaves the highlight on the neighbour a change put it on, so
// the keys go on resting.
func TestClearingAFilterEndsNoRest(t *testing.T) {
	sessions := workingSessions(4)
	p := watchedList(t, sessions...)
	snoozer := &snoozerStub{}
	p.sessionSnoozer = snoozer
	p.Model, _ = pressKeys(p.Model, keySlash, press('s'), keyTab)
	p.moveSessionCursor("s01")
	p.Model = listed(t, stood(p.Model), without(sessions, "s01"))
	m, _ := pressKeys(p.Model, keyEsc)
	if m.sessionList.FilterState() != list.Unfiltered {
		t.Fatal("setup: esc left the filter")
	}
	if opened, _ := pressKeys(m, keyEnter); opened.Selected() != "" {
		t.Errorf("Enter opened %q, want nothing", opened.Selected())
	}
	if zed, _ := pressKeys(m, press('z')); len(snoozer.snoozed(zed)) != 0 {
		t.Errorf("z snoozed %q, want nothing", snoozer.snoozed(zed))
	}
}

// What covers the list hides what changes, not what was last seen of it.
func TestTheListLastSeenBehindACover(t *testing.T) {
	sessions := workingSessions(4)
	between := append(slices.Clone(sessions), doing("new", agents.Working, 150*time.Second))
	for name, tt := range map[string]struct{ open, shut tea.Msg }{
		"help":       {press('?'), keyEsc},
		"the themes": {press('t'), keyEsc},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, sessions...)
			p.history = newPreviewHistory(keymapParityHistory{})
			p.themeState.source = themesIn(t, t.TempDir())
			p.moveSessionCursor("s01")
			row := p.firstListRow() + screenRow(t, p.Model, "s02")
			p.Model = asModel(t, dropCmd(p.Update(tt.open)))
			p.Model = listed(t, p.Model, between)
			*p.now = p.now.Add(time.Minute)
			p.Model = asModel(t, dropCmd(p.Update(tt.shut)))
			if m, _ := pressKeys(p.Model, keyDown, keyEnter); m.Selected() != "s02" {
				t.Errorf("↓⏎ opened %q, want s02, last seen below s01", m.Selected())
			}
			if m, _ := tapAt(t, p.Model, row); m.Selected() != "s02" {
				t.Errorf("a tap where s02 was last seen opened %q", m.Selected())
			}
			*p.now = p.now.Add(moveSettle)
			if m, _ := pressKeys(p.Model, keyDown, keyEnter); m.Selected() != "new" {
				t.Errorf("a moment later ↓⏎ opened %q, want new", m.Selected())
			}
		})
	}
}

// Each asks of the session it is on, one after another.
func TestSnoozingSeveralThatAskFirst(t *testing.T) {
	p := watchedList(t, workingSessions(4)...)
	snoozer := &snoozerStub{working: []string{"s01"}, untold: []string{"s02"}}
	p.sessionSnoozer = snoozer
	p.moveSessionCursor("s01")
	m := p.Model
	for range 2 {
		m, _ = pressKeys(m, press('z'))
		*p.now = p.now.Add(moveSettle)
		m, _ = pressKeys(m, press('y'), keyDown)
	}
	if got := strings.Join(snoozer.snoozed(m), " "); got != "s01 s02" {
		t.Errorf("z y ↓ z y snoozed %q, want s01 and s02", got)
	}
}

// Once the user has moved what is in view, a row is what is on it now. An arrow
// goes on by the list they saw.
func TestATapAfterTheUserScrolled(t *testing.T) {
	sessions := workingSessions(40)
	p := watchedList(t, sessions...)
	p.Model = stood(resizedTo(t, p.Model, 120, 20))
	p.moveSessionCursor("s01")
	p.Model = listed(t, p.Model, append(slices.Clone(sessions), doing("new", agents.Asking, 0)))
	m, _ := pressKeys(p.Model, pageDownKey)
	if m.sessionList.offset == p.sessionList.offset {
		t.Fatal("setup: the page down left the view as it was")
	}
	for _, y := range []int{3, 6} {
		row := m.firstListRow() + y
		want := m.look().on(pointerX, row).id
		if opened, _ := tapAt(t, m, row); want.kind != lineSession || opened.Selected() != want.key {
			t.Errorf("a tap on %q opened %q", want.key, opened.Selected())
		}
	}
}

// What went from behind its own prompt rests the keys: the highlight is on a
// neighbour the user never saw it on.
func TestSnoozingASessionThatWentBehindItsPrompt(t *testing.T) {
	sessions := workingSessions(5)
	p := watchedList(t, sessions...)
	snoozer := &snoozerStub{working: []string{"s01"}}
	p.sessionSnoozer = snoozer
	p.moveSessionCursor("s01")
	p.Model, _ = pressKeys(p.Model, press('z'))
	p.Model = listed(t, p.Model, without(sessions, "s01"))
	if m, _ := pressKeys(p.Model, press('y'), keyEnter); m.Selected() != "" {
		t.Errorf("z y⏎ opened %q, want nothing", m.Selected())
	}
}

// requireKeysRest holds Enter and z to doing nothing on m's highlight.
func requireKeysRest(t *testing.T, m Model) {
	t.Helper()
	snoozer := &snoozerStub{}
	m.sessionSnoozer = snoozer
	if opened, _ := pressKeys(m, keyEnter); opened.Selected() != "" {
		t.Errorf("Enter opened %q, want nothing", opened.Selected())
	}
	if zed, _ := pressKeys(m, press('z')); len(snoozer.snoozed(zed)) != 0 {
		t.Errorf("z snoozed %q, want nothing", snoozer.snoozed(zed))
	}
}

// Taking a filter away puts the highlight back where the user left it before they
// typed, which chooses nothing.
func TestTakingAFilterAwayChoosesNoLine(t *testing.T) {
	sessions := workingSessions(6)
	backspace := tea.KeyPressMsg{Code: tea.KeyBackspace}
	t.Run("its box closed, its one match ended", func(t *testing.T) {
		p := watchedList(t, sessions...)
		p.moveSessionCursor("s04")
		p.Model, _ = pressKeys(p.Model, keySlash, press('1'), keyTab)
		p.Model = listed(t, stood(p.Model), without(sessions, "s01"))
		m, _ := pressKeys(p.Model, keyEsc)
		requireCursorRow(t, m, "s04")
		requireKeysRest(t, m)
	})
	for name, taken := range map[string][]tea.KeyPressMsg{
		"esc in the box":                      {keySlash, press('0'), press('0'), keyEsc},
		"backspaced empty":                    {keySlash, press('0'), backspace, keyEsc},
		"backspaced empty, Tab doing nothing": {keySlash, press('0'), backspace, keyTab, keyEsc},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, sessions...)
			p.moveSessionCursor("s02")
			typed := slices.IndexFunc(taken[1:], func(k tea.KeyPressMsg) bool { return k.Text == "" }) + 1
			p.Model, _ = pressKeys(p.Model, taken[:typed]...)
			stays, _ := pressKeys(p.Model, taken[typed:]...)
			if m, _ := pressKeys(stays, keyEnter); m.Selected() != "s02" {
				t.Errorf("with nothing changed, Enter opened %q, want s02", m.Selected())
			}
			p.Model = listed(t, p.Model, without(sessions, "s02"))
			*p.now = p.now.Add(time.Minute)
			m, _ := pressKeys(p.Model, taken[typed:]...)
			if m.sessionList.FilterValue() != "" {
				t.Fatal("setup: the filter is still there")
			}
			requireKeysRest(t, m)
			*p.now = p.now.Add(moveSettle)
			if m, _ := pressKeys(m, keyEnter); m.Selected() == "" {
				t.Error("a moment later Enter opened nothing")
			}
		})
	}
	t.Run("typing that leaves text", func(t *testing.T) {
		p := watchedList(t, sessions...)
		p.moveSessionCursor("s02")
		p.Model = listed(t, stood(p.Model), without(sessions, "s02"))
		if m, _ := pressKeys(p.Model, keySlash, press('0'), press('4'), keyEnter, keyEnter); m.Selected() != "s04" {
			t.Errorf("Enter to it, then Enter, opened %q, want s04, which the user typed", m.Selected())
		}
	})
}

// A match no longer in view once its filter is taken away, folded or in a hidden group,
// takes the highlight off it, which is no choice of the user's, whichever way
// the filter came to be applied.
func TestTakingAnAppliedFilterAwayFromAMatchOffTheList(t *testing.T) {
	filtered := func(term string) func(*Model) { return func(m *Model) { m.initialFilter = term } }
	searched := func(term string) func(*Model) {
		return func(m *Model) { m.searchForm, m.searchTerm = true, term }
	}
	// byName is stage in an order that leaves a hidden group out.
	byName := func(stage func(*Model)) func(*Model) {
		return func(m *Model) { m.sessionListMode = prefs.ModeAll; stage(m) }
	}
	typed := func(term string) []tea.KeyPressMsg {
		keys := []tea.KeyPressMsg{keySlash}
		for _, r := range term {
			keys = append(keys, press(r))
		}
		return append(keys, keyTab)
	}
	for name, tt := range map[string]struct {
		stage func(*Model)
		keys  []tea.KeyPressMsg
		on    lineID
		rests bool
	}{
		"typed, in a hidden group":        {func(*Model) {}, typed("chart"), groupLine("lumen"), true},
		"typed and its box opened again":  {func(*Model) {}, append(typed("chart"), keySlash), groupLine("lumen"), true},
		"-f, in a hidden group":           {filtered("chart"), nil, groupLine("lumen"), true},
		"a term, in a hidden group":       {searched("chart"), nil, groupLine("lumen"), true},
		"by name, typed":                  {byName(func(*Model) {}), typed("chart"), lineID{lineSession, "ledger"}, true},
		"by name, its box opened again":   {byName(func(*Model) {}), append(typed("chart"), keySlash), lineID{lineSession, "ledger"}, true},
		"by name, -f":                     {byName(filtered("chart")), nil, lineID{lineSession, "banner"}, true},
		"by name, a term":                 {byName(searched("chart")), nil, lineID{lineSession, "banner"}, true},
		"typed, folded under its heading": {func(m *Model) { m.folds = folds{groupLine("acme"): true} }, typed("dock"), groupLine("acme"), true},
		"typed, on the list":              {func(*Model) {}, typed("hero"), lineID{lineSession, "hero"}, false},
		"a term, on the list":             {searched("hero"), nil, lineID{lineSession, "hero"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedListOn(t, func(m *Model) {
				m.sessionListMode = prefs.ModeByGroup
				tt.stage(m)
			}, orderedSessions()...)
			hidden := orderedCatalog("Lumen")
			p.Model = asModel(t, dropCmd(p.Update(ProjectsLoadedMsg{Projects: hidden.Projects, Groups: hidden.Groups})))
			if len(tt.keys) > 0 {
				p.moveSessionCursor("ledger")
			}
			p.Model, _ = pressKeys(stood(p.Model), tt.keys...)
			if p.sessionList.FilterState() == list.Unfiltered {
				t.Fatal("setup: no filter stands")
			}
			m, _ := pressKeys(p.Model, keyEsc)
			requireOn(t, m, tt.on)
			if m.keysRest() != tt.rests {
				t.Fatalf("the keys rest: %v, want %v", m.keysRest(), tt.rests)
			}
			if tt.rests {
				requireKeysRest(t, m)
			}
			*p.now = p.now.Add(moveSettle)
			if m.chosenItem() == nil {
				t.Error("a moment later the keys still rest")
			}
		})
	}
}

// Where the box goes back to is still there, however it came to be open, so the keys
// are awake on it.
func TestAFilterTakenAwayGoesBackToALineStillThere(t *testing.T) {
	sessions := workingSessions(6)
	backspace := tea.KeyPressMsg{Code: tea.KeyBackspace}
	requireOpens := func(t *testing.T, m Model, want string) {
		t.Helper()
		if m.sessionList.FilterState() != list.Unfiltered {
			t.Fatal("setup: the filter is still there")
		}
		if m, _ = pressKeys(m, keyEnter); m.Selected() != want {
			t.Errorf("Enter opened %q, want %q", m.Selected(), want)
		}
	}
	for name, keys := range map[string][]tea.KeyPressMsg{
		"esc": {keyEsc}, "backspaced empty": {backspace, backspace, keyEsc},
	} {
		t.Run("opened on a filter nothing matches, "+name, func(t *testing.T) {
			p := watchedListOn(t, func(m *Model) { m.initialFilter = "zz" }, sessions...)
			if !p.sessionList.SettingFilter() {
				t.Fatal("setup: the box is shut")
			}
			m, _ := pressKeys(p.Model, keys...)
			requireOpens(t, m, "s00")
		})
	}
	t.Run("opened on a filter whose match ended", func(t *testing.T) {
		p := watchedListOn(t, func(m *Model) { m.initialFilter = "4" }, sessions...)
		p.Model = listed(t, p.Model, without(sessions, "s04"))
		*p.now = p.now.Add(time.Minute)
		m, _ := pressKeys(p.Model, keyEsc)
		requireOpens(t, m, "s00")
	})
	t.Run("folded under a heading", func(t *testing.T) {
		m, _, _ := byGroupModel(t)
		m = folding(t, m, groupLine("lumen"))
		m.moveSessionCursor("ledger")
		m, _ = pressKeys(m, keySlash, press('l'))
		sessions := orderedSessions()
		i := slices.IndexFunc(sessions, func(s Session) bool { return s.Name == "ledger" })
		sessions[i] = in(lumenApp, doing("ledger", agents.Working, 0))
		m, _ = pressKeys(stood(listed(t, m, sessions)), keyEsc)
		requireOn(t, m, groupLine("lumen"))
		if m.chosenItem() == nil {
			t.Error("the keys rest")
		}
	})
}

// A tap chooses its line, whatever box is open over the list.
func TestATapWithTheFiltersBoxOpenBeginsNoRest(t *testing.T) {
	p := watchedList(t, workingSessions(4)...)
	p.moveSessionCursor("s01")
	p.Model, _ = pressKeys(p.Model, keySlash)
	m, _ := tapAt(t, p.Model, p.firstListRow()+screenRow(t, p.Model, "s02"))
	if got := idOf(m.chosenItem()).key; got != "s02" {
		t.Errorf("the keys act on %q, want s02, which was tapped", got)
	}
}

// The picker opens on a prompt over a list nobody has seen, but the prompt names
// the session highlighted. With that gone, its neighbour is no one's choice.
func TestASessionThatWentBehindWhatThePickerOpenedOn(t *testing.T) {
	sessions := workingSessions(5)
	left := without(sessions, "s02")
	for name, tt := range map[string]struct {
		stage         func(*Model)
		before, close []tea.Msg
		// opens is whether tt.close would leave for the session, were it still there.
		opens bool
		// wait is how long the screen takes no key for, having turned by itself.
		wait time.Duration
	}{
		"the kill key's prompt":   {func(m *Model) { m.sessionAsk = SessionAsk{Session: "s02", Kill: true} }, nil, []tea.Msg{press('y')}, false, 0},
		"the snooze key's prompt": {func(m *Model) { m.sessionAsk = SessionAsk{Session: "s02"} }, nil, []tea.Msg{press('y')}, false, 0},
		"the taken screen":        {func(m *Model) { m.signpostAsk = Signpost{Session: "s02"} }, nil, []tea.Msg{keyEnter}, true, moveSettle},
		"the taken screen, esc":   {func(m *Model) { m.signpostAsk = Signpost{Session: "s02"} }, nil, []tea.Msg{keyEsc}, false, moveSettle},
		"the watch over the taken screen": {
			func(m *Model) { m.signpostAsk = Signpost{Session: "s02"} }, []tea.Msg{keySpace}, []tea.Msg{keyEnter}, true, moveSettle,
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedListOn(t, func(m *Model) {
				m.sessionKiller, m.sessionSnoozer = &killerStub{}, &snoozerStub{working: []string{"s02"}}
				m.history = newPreviewHistory(keymapParityHistory{})
				tt.stage(m)
			}, sessions...)
			if p.modal == modalNone {
				t.Fatal("setup: the picker opened on no prompt")
			}
			send := func(m Model, msgs []tea.Msg) Model {
				for _, msg := range msgs {
					m = asModel(t, dropCmd(m.Update(msg)))
				}
				return m
			}
			covered := send(p.Model, tt.before)
			gone := listed(t, covered, left)
			*p.now = p.now.Add(tt.wait)
			gone = send(gone, tt.close)
			if gone.modal != modalNone || gone.activePage != PageSessions {
				t.Fatalf("setup: modal %v is still up", gone.modal)
			}
			requireKeysRest(t, gone)
			*p.now = p.now.Add(moveSettle)
			if m, _ := pressKeys(gone, keyEnter); m.Selected() == "" {
				t.Error("a moment later Enter opened nothing")
			}
			if !tt.opens && send(covered, tt.close).chosenItem() == nil {
				t.Error("with nothing gone, the keys rest")
			}
		})
	}
}

// No one has seen the list under what the picker opened on, so once it closes an
// kill steps off it by the list there is.
func TestTheListUnderWhatThePickerOpenedOnWasNeverSeen(t *testing.T) {
	sessions := workingSessions(5)
	p := watchedListOn(t, func(m *Model) { m.sessionAsk, m.sessionKiller = SessionAsk{Session: "s01", Kill: true}, &killerStub{} }, sessions...)
	p.Model = listed(t, p.Model, append(slices.Clone(sessions), doing("new", agents.Working, 150*time.Second)))
	if m, _ := pressKeys(stood(p.Model), keyY, keyEnter); m.Selected() != "new" {
		t.Errorf("y⏎ opened %q, want new, below s01", m.Selected())
	}
}

// An arrow in a rest goes by the picture from a line the user never chose, so the
// keys rest on from it.
func TestAnArrowPressedInARest(t *testing.T) {
	sessions := workingSessions(5)
	p := watchedList(t, sessions...)
	p.moveSessionCursor("s01")
	p.Model = listed(t, stood(p.Model), without(sessions, "s01"))
	*p.now = p.now.Add(250 * time.Millisecond)
	p.Model, _ = pressKeys(p.Model, keyDown)
	for _, tt := range []struct {
		wait time.Duration
		want string
	}{{60 * time.Millisecond, ""}, {239 * time.Millisecond, ""}, {time.Millisecond, "s03"}} {
		*p.now = p.now.Add(tt.wait)
		if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != tt.want {
			t.Errorf("%v after the change, Enter opened %q, want %q", p.now.Sub(testNow), m.Selected(), tt.want)
		}
	}
}

// Nor does one end a rest that no picture came with: it steps from a line the list
// picked.
func TestAnArrowPressedInARestWithNoPicture(t *testing.T) {
	sessions := workingSessions(6)
	for name, tt := range map[string]struct {
		stage         func(*Model)
		before, after []tea.KeyPressMsg
		wait          time.Duration
	}{
		"a filter taken away, the line it goes back to gone": {
			func(*Model) {}, []tea.KeyPressMsg{keySlash, press('0')}, []tea.KeyPressMsg{keyEsc}, time.Minute,
		},
		"an applied filter cleared, its line gone": {
			func(*Model) {}, []tea.KeyPressMsg{keySlash, press('s'), keyTab, keyDown, keyDown, keyDown}, []tea.KeyPressMsg{keyEsc}, 0,
		},
		"the prompt the picker opened on, its session gone": {
			func(m *Model) {
				m.sessionAsk, m.sessionSnoozer = SessionAsk{Session: "s03"}, &snoozerStub{working: []string{"s03"}}
			}, nil, []tea.KeyPressMsg{keyY}, 0,
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedListOn(t, tt.stage, sessions...)
			p.moveSessionCursor("s03")
			p.Model, _ = pressKeys(p.Model, tt.before...)
			p.Model = listed(t, stood(p.Model), without(sessions, "s03"))
			*p.now = p.now.Add(tt.wait)
			m, _ := pressKeys(p.Model, append(tt.after, keyDown)...)
			requireKeysRest(t, m)
			*p.now = p.now.Add(moveSettle)
			if m, _ := pressKeys(m, keyEnter); m.Selected() == "" {
				t.Error("a moment after the arrow, Enter opened nothing")
			}
		})
	}
}

// Arrows held down rest the keys no longer than 600 ms after the change.
func TestSteadyArrowsDontKeepTheKeysResting(t *testing.T) {
	sessions := workingSessions(9)
	p := watchedList(t, sessions...)
	p.moveSessionCursor("s01")
	p.Model = listed(t, stood(p.Model), without(sessions, "s01"))
	for at := 50 * time.Millisecond; at <= 700*time.Millisecond; at += 50 * time.Millisecond {
		*p.now = testNow.Add(at)
		p.Model, _ = pressKeys(p.Model, keyDown)
		if awake := p.chosenItem() != nil; awake != (at >= 2*moveSettle) {
			t.Errorf("%v after the change, arrows held down, the keys awake: %v", at, awake)
		}
	}
}

// The highlight has moved on already from a session gone from behind its prompt.
func TestSnoozingAGoneSessionStepsPastNoOther(t *testing.T) {
	sessions := workingSessions(5)
	p := watchedList(t, sessions...)
	p.sessionSnoozer = &snoozerStub{working: []string{"s01"}}
	p.moveSessionCursor("s01")
	p.Model, _ = pressKeys(p.Model, press('z'))
	p.Model = listed(t, p.Model, without(sessions, "s01"))
	behind := idOf(p.highlighted())
	m, _ := pressKeys(p.Model, press('y'))
	if got := idOf(m.highlighted()); got != behind {
		t.Errorf("y stepped on from %v to %v", behind, got)
	}
}

// A rename changes what the list will show, so nothing is read from before it:
// a tap means what is on its row, and not what was behind the prompt's.
func TestARenameLeavesNoPictureBehind(t *testing.T) {
	sessions := workingSessions(4)
	p := watchedList(t, sessions...)
	p.sessionLabeller = &recordingLabeller{}
	p.moveSessionCursor("s01")
	p.Model, _ = pressKeys(p.Model, press('r'))
	p.Model = listed(t, p.Model, append(slices.Clone(sessions), doing("new", agents.Working, 150*time.Second)))
	m, _ := pressKeys(p.Model, keyEnter)
	if len(m.lately()) != 0 {
		t.Error("the rename left a picture")
	}
	if opened, _ := pressKeys(m, keyDown, keyEnter); opened.Selected() != "new" {
		t.Errorf("↓⏎ opened %q, want new, below s01", opened.Selected())
	}
}

// Stepping the preview on is the user's own doing, so the keys are awake on the
// session it leaves them on.
func TestEnterOpensWhatThePreviewWasSteppedTo(t *testing.T) {
	p := watchedList(t, workingSessions(4)...)
	p.history = newPreviewHistory(keymapParityHistory{})
	p.moveSessionCursor("s01")
	p.Model = stood(resizedTo(t, p.Model, 73, 36))
	p.Model, _ = pressKeys(p.Model, keySpace, keyDown, keySpace)
	if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "s02" {
		t.Errorf("Enter opened %q, want s02, which the preview was stepped to", m.Selected())
	}
}
