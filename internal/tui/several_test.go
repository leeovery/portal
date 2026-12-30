package tui

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/spawntest"
	"github.com/leeovery/portal/internal/theme"
)

// pickedRows is a list by name: one at work, one at rest under a label, one asleep, and
// two at rest.
var pickedRows = []Session{
	{Name: "alpha"}, {Name: "bravo", Label: "build checklist"}, {Name: "charlie", Asleep: true}, {Name: "delta"}, {Name: "echo"},
}

// pickPicker is a picker over pickedRows, the sessions named picked and the highlight
// on on.
func pickPicker(t *testing.T, snoozer *snoozerStub, killer SessionKiller, on string, picked ...string) Model {
	t.Helper()
	m := listModel(t, prefs.ModeMostRecent, 120, 40, pickedRows, project.Catalog{})
	m.sessionSnoozer, m.sessionKiller = snoozer, killer
	WithInitialMultiSelect(picked)(&m)
	m.moveSessionCursor(on)
	return m
}

// asked are the sessions the prompt up asks of, as it names them after their bullets, each
// with what is said beside it.
func asked(t *testing.T, m Model) []string {
	t.Helper()
	var rows []string
	layout := m.severalLayout()
	for _, row := range layout.compartments[1][:len(layout.compartments[1])-layout.held] {
		rows = append(rows, strings.TrimPrefix(strings.Join(strings.Fields(ansi.Strip(row)), " "), listedBullet))
	}
	return rows
}

func TestActingOnSeveralPicked(t *testing.T) {
	t.Run("a snooze asks once of all of them, in the list's order, saying what each cuts short", func(t *testing.T) {
		snoozer := &snoozerStub{
			working: []string{"alpha"}, untold: []string{"echo"},
			runs: map[string]agents.Work{"delta": {Program: "make"}},
		}
		m := pickPicker(t, snoozer, nil, "charlie", "echo", "delta", "bravo", "alpha")
		m, _ = pressKeys(m, keyZ)
		if m.modal != modalSnoozeSeveral || len(snoozer.snoozed(m)) != 0 || snoozer.looks != 1 {
			t.Fatalf("modal %v, snoozed %q, looked for work %d times; want one prompt, one look and nothing begun", m.modal, snoozer.snoozed(m), snoozer.looks)
		}
		if got, want := asked(t, m), []string{"alpha its agent is working", "build checklist", "delta make is running", "echo can't tell"}; !slices.Equal(got, want) {
			t.Errorf("it lists %q, want %q", got, want)
		}
		if view := drawn(m); !strings.Contains(view, "? Snooze 4 sessions?") || !strings.Contains(view, "Snoozing ends what's running in them.") || !strings.Contains(view, "y snooze") || !strings.Contains(view, "esc cancel") {
			t.Errorf("the prompt reads\n%s", view)
		}
	})

	t.Run("and asks though none is at work", func(t *testing.T) {
		m, _ := pressKeys(pickPicker(t, &snoozerStub{}, nil, "alpha", "delta", "echo"), keyZ)
		if view := drawn(m); m.modal != modalSnoozeSeveral || !strings.Contains(view, "Open any of them to bring it back.") || strings.Contains(view, "Snoozing ends") {
			t.Errorf("modal %v:\n%s\nwant it to ask, and to say only how they come back", m.modal, view)
		}
	})

	t.Run("a kill marks those asleep, and says what becomes of each kind", func(t *testing.T) {
		m, _ := pressKeys(pickPicker(t, &snoozerStub{}, keymapParityKiller{}, "echo", "alpha", "charlie"), keyK)
		if got, want := asked(t, m), []string{"alpha", "charlie asleep"}; m.modal != modalKillSeveral || !slices.Equal(got, want) {
			t.Errorf("modal %v lists %q, want %q", m.modal, got, want)
		}
		if view := drawn(m); !strings.Contains(view, "▲ Kill 2 sessions?") || !strings.Contains(view, "y kill") {
			t.Errorf("the prompt reads\n%s", view)
		}
		for want, of := range map[string][]severalOf{
			"Ends the sessions. Can't be undone.":                           {{Session: Session{}}, {Session: Session{}}},
			"Deletes the sessions. Can't be undone.":                        {{Session: Session{Asleep: true}}, {Session: Session{Asleep: true}}},
			"Ends the session. Can't be undone.":                            {{Session: Session{}}},
			"Deletes the session. Can't be undone.":                         {{Session: Session{Asleep: true}}},
			"Ends the sessions, and deletes those asleep. Can't be undone.": {{Session: Session{}}, {Session: Session{Asleep: true}}},
		} {
			if got := (several{key: killKey, sessions: of}).costs(120); got != want {
				t.Errorf("a kill of %+v says %q, want %q", of, got, want)
			}
		}
	})

	t.Run("one the list has no row for is asked of all the same", func(t *testing.T) {
		m := pickPicker(t, &snoozerStub{}, keymapParityKiller{}, "alpha", "alpha", "echo")
		m, _ = pressKeys(m, keySlash, press('a'), press('l'), press('p'), keyEnter, keyK)
		if got := asked(t, m); !slices.Equal(got, []string{"alpha", "echo"}) {
			t.Errorf("with echo off the list it asks of %q, want both picked", got)
		}
	})

	t.Run("esc goes back to the pick as it was", func(t *testing.T) {
		for _, key := range []tea.KeyPressMsg{keyZ, keyK} {
			m := pickPicker(t, &snoozerStub{}, keymapParityKiller{}, "delta", "alpha", "echo")
			back, _ := pressKeys(m, key)
			back, _ = pressKeys(stood(back), keyEsc)
			if back.modal != modalNone || !back.MultiSelectActive() || !slices.Equal(back.orderedMarkedSessions(), []string{"alpha", "echo"}) || selectedSessionName(t, back) != "delta" || len(back.acts) != 0 {
				t.Errorf("%s, esc: modal %v, picked %q, the cursor on %q, %d things begun; want the pick as it was", key, back.modal, back.orderedMarkedSessions(), selectedSessionName(t, back), len(back.acts))
			}
		}
	})

	t.Run("y snoozes each, told the user was asked only of those the prompt said it cuts short", func(t *testing.T) {
		snoozer := &snoozerStub{working: []string{"alpha"}}
		m := pickPicker(t, snoozer, nil, "alpha", "alpha", "bravo", "echo")
		m, _ = pressKeys(m, keyZ)
		snoozer.working = []string{"alpha", "echo"} // Echo was at rest as it was asked of.
		m, _ = pressKeys(stood(m), keyY)
		if got, want := snoozer.snoozed(m), []string{"alpha", "bravo", "echo with asked false"}; !slices.Equal(got, want) || m.MultiSelectActive() {
			t.Errorf("it snoozed %q, still picking %v; want %q, the pick over", got, m.MultiSelectActive(), want)
		}
	})

	t.Run("y leaves out what has gone, or fallen asleep, since it was asked", func(t *testing.T) {
		snoozer := &snoozerStub{}
		m := pickPicker(t, snoozer, nil, "alpha", "alpha", "bravo", "delta", "echo")
		m, _ = pressKeys(m, keyZ)
		m = deliver(t, m, SessionsMsg{Sessions: []Session{{Name: "alpha", Asleep: true}, pickedRows[1], pickedRows[4]}})
		m, _ = pressKeys(stood(m), keyY)
		if got := snoozer.snoozed(m); !slices.Equal(got, []string{"bravo", "echo"}) {
			t.Errorf("it snoozed %q, want those still running", got)
		}
	})

	t.Run("y with none of them left says so, the pick over", func(t *testing.T) {
		m, _ := pressKeys(pickPicker(t, &snoozerStub{}, nil, "alpha", "alpha", "bravo"), keyZ)
		m = deliver(t, m, SessionsMsg{Sessions: pickedRows[3:]})
		m, _ = pressKeys(stood(m), keyY)
		if len(m.acts) != 0 || m.flashText != "Nothing picked is left to snooze." || m.modal != modalNone || m.MultiSelectActive() {
			t.Errorf("%d things begun, saying %q, modal %v", len(m.acts), m.flashText, m.modal)
		}
	})
}

// One picked is acted on as it is outside a pick, wherever the highlight is.
func TestActingOnTheOnePicked(t *testing.T) {
	t.Run("a snooze asks nothing of one at rest, and the pick is over", func(t *testing.T) {
		snoozer := &snoozerStub{}
		m, cmd := pressKeys(pickPicker(t, snoozer, nil, "delta", "bravo"), keyZ)
		if got := snoozer.snoozed(m); !slices.Equal(got, []string{"bravo"}) || m.MultiSelectActive() || selectedSessionName(t, m) != "delta" {
			t.Fatalf("snoozed %q, still picking %v, the cursor on %q; want bravo, the pick over and the cursor left", got, m.MultiSelectActive(), selectedSessionName(t, m))
		}
		if m, _ = land(t, m, cmd); m.flashText != snoozedChecklist {
			t.Errorf("it says %q, want %q", m.flashText, snoozedChecklist)
		}
	})
	t.Run("a snooze asks of one at work under its own prompt, whose esc keeps the pick", func(t *testing.T) {
		m, _ := pressKeys(pickPicker(t, &snoozerStub{working: []string{"bravo"}}, nil, "delta", "bravo"), keyZ)
		if m.modal != modalSnooze || m.pendingSnooze.Name != "bravo" {
			t.Fatalf("modal %v of %q, want the one session's prompt, of bravo", m.modal, m.pendingSnooze.Name)
		}
		if m, _ = pressKeys(m, keyEsc); !m.IsSessionSelected("bravo") {
			t.Error("esc lost the pick")
		}
	})
	t.Run("a snooze leaves one asleep as it is", func(t *testing.T) {
		if m, _ := pressKeys(pickPicker(t, &snoozerStub{}, nil, "delta", "charlie"), keyZ); m.modal != modalNone || len(m.acts) != 0 || m.flashText != "" || !m.IsSessionSelected("charlie") {
			t.Errorf("modal %v, %d things begun, saying %q", m.modal, len(m.acts), m.flashText)
		}
	})
	t.Run("a kill asks under its own prompt, and y ends the pick", func(t *testing.T) {
		m, _ := pressKeys(pickPicker(t, nil, keymapParityKiller{}, "delta", "bravo"), keyK)
		if m.modal != modalKillConfirm || m.pendingKill.Name != "bravo" {
			t.Fatalf("modal %v of %q, want the one session's prompt, of bravo", m.modal, m.pendingKill.Name)
		}
		if m, _ = pressKeys(stood(m), keyY); m.MultiSelectActive() || len(m.acts) != 1 || selectedSessionName(t, m) != "delta" {
			t.Errorf("still picking %v, %d things begun, the cursor on %q", m.MultiSelectActive(), len(m.acts), selectedSessionName(t, m))
		}
	})
	t.Run("nothing picked, neither does anything", func(t *testing.T) {
		m, _ := pressKeys(pickPicker(t, &snoozerStub{}, keymapParityKiller{}, "alpha", "alpha"), pressM)
		for _, key := range []tea.KeyPressMsg{keyZ, keyK} {
			if after, cmd := pressKeys(m, key); after.modal != modalNone || len(after.acts) != 0 || after.flashText != "" || cmd != nil || !after.MultiSelectActive() {
				t.Errorf("%s did something: modal %v, saying %q", key, after.modal, after.flashText)
			}
		}
	})
}

// What is of no more use a key on is left out, and with none left nothing is asked.
func TestActingOnSeveralLeavesOutThoseItIsNoUseOn(t *testing.T) {
	for name, tt := range map[string]struct {
		key            tea.KeyPressMsg
		kills, snoozes []string // under way already
		picked, asks   []string
	}{
		"a snooze, those asleep and on their way out": {keyZ, []string{"alpha"}, []string{"bravo"}, []string{"alpha", "bravo", "charlie", "delta", "echo"}, []string{"delta", "echo"}},
		"a kill, only one being killed":               {keyK, []string{"alpha"}, []string{"bravo"}, []string{"alpha", "bravo", "charlie"}, []string{"build checklist", "charlie asleep"}},
		"a snooze, one left":                          {keyZ, nil, nil, []string{"alpha", "charlie"}, []string{"alpha"}},
		"a snooze, none left":                         {keyZ, []string{"alpha"}, []string{"bravo"}, []string{"alpha", "bravo", "charlie"}, nil},
		"a kill, none left":                           {keyK, []string{"alpha", "delta"}, nil, []string{"alpha", "delta"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			m := pickPicker(t, &snoozerStub{}, keymapParityKiller{}, "alpha", tt.picked...)
			for _, s := range tt.kills {
				m.acts = append(m.acts, actOf(Session{Name: s}, "killing", "killed", dies, nil))
			}
			for _, s := range tt.snoozes {
				m.acts = append(m.acts, actOf(Session{Name: s}, "snoozing", "snoozed", sleeps, nil))
			}
			m, _ = pressKeys(m, tt.key)
			if len(tt.asks) == 0 {
				does := map[string]string{"z": "snooze", "k": "kill"}[tt.key.Text]
				if m.modal != modalNone || m.flashText != "Nothing picked is left to "+does+"." || m.flashRole != bandInfo || m.SelectedSessionCount() != len(tt.picked) {
					t.Errorf("modal %v, saying %q, %d picked; want nothing asked, that said to inform, and the pick kept", m.modal, m.flashText, m.SelectedSessionCount())
				}
				return
			}
			if got := asked(t, m); !slices.Equal(got, tt.asks) {
				t.Errorf("it asks of %q, want %q", got, tt.asks)
			}
			if want := sessionsCounted(len(tt.asks)) + "?"; !strings.Contains(drawn(m), want) {
				t.Errorf("the title doesn't count %q:\n%s", want, drawn(m))
			}
		})
	}
}

// The highlight on one of those that go moves on past any other going too, and none is
// left below, back up to the nearest that isn't.
func TestTheHighlightMovesPastAllThatGo(t *testing.T) {
	for name, tt := range map[string]struct {
		on     string
		picked []string
		goes   string
	}{
		"to the next, past those going": {"alpha", []string{"alpha", "bravo", "charlie"}, "delta"},
		"up, none left below":           {"delta", []string{"charlie", "delta", "echo"}, "bravo"},
		"nowhere, all going":            {"bravo", []string{"alpha", "bravo", "charlie", "delta", "echo"}, "bravo"},
		"nowhere, off them all":         {"bravo", []string{"alpha", "echo"}, "bravo"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := pressKeys(pickPicker(t, nil, keymapParityKiller{}, tt.on, tt.picked...), keyK, keyY)
			if got := selectedSessionName(t, m); got != tt.goes || len(m.acts) != len(tt.picked) {
				t.Errorf("the cursor is on %q with %d going, want %q with %d", got, len(m.acts), tt.goes, len(tt.picked))
			}
		})
	}
}

// contendedActs is what the picker does to sessions, over a lock that only one holds at a
// time, for a second each, and that one waits for up to 5.
type contendedActs struct {
	lock chan struct{}

	mu           sync.Mutex
	under, most  int
	begun, ended []string
	fails        map[string]error
}

func (c *contendedActs) do(name string) error {
	c.mu.Lock()
	c.under++
	c.most = max(c.most, c.under)
	c.begun = append(c.begun, name)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.under--
		c.ended = append(c.ended, name)
	}()
	select {
	case c.lock <- struct{}{}:
	case <-time.After(5 * time.Second):
		return errors.New("timed out waiting for the lock")
	}
	time.Sleep(time.Second)
	<-c.lock
	return c.fails[name]
}

func (c *contendedActs) KillSession(s Session, _ bool) error { return c.do(s.Name) }
func (c *contendedActs) DeleteKilled(s Session) error        { return c.do(s.Name) }
func (c *contendedActs) Snooze(s Session, _ bool) error      { return c.do(s.Name) }
func (c *contendedActs) Work(sessions ...Session) []agents.Work {
	return make([]agents.Work, len(sessions))
}

// pickingMany runs test on a picker with n sessions, every one picked, acted on through
// acts.
func pickingMany(t *testing.T, n int, acts *contendedActs, test func(p *livePicker, names []string)) {
	t.Helper()
	var names []string
	for i := range n {
		names = append(names, fmt.Sprintf("s%02d", i))
	}
	live(t, 120, stepSessions(names...), func(p *livePicker) {
		acts.lock = make(chan struct{}, 1)
		p.sessionKiller, p.sessionSnoozer = acts, acts
		p.sessionLister = &rowActionLister{sessions: p.sessions}
		p.projectStore, p.projectsLoaded = &memoryProjects{}, true
		WithInitialMultiSelect(names)(&p.Model)
		test(p, names)
		time.Sleep(time.Hour) // Whatever was given up on is over.
	})
}

// Many at once wait for the locks they share, each only so long, so they begin a few at
// a time, in the list's order.
func TestManyActedOnAtOnceBeginAFewAtATime(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{keyZ, keyK} {
		t.Run(key.String(), func(t *testing.T) {
			acts := &contendedActs{}
			pickingMany(t, 30, acts, func(p *livePicker, names []string) {
				listed := p.orderedMarkedSessions()
				p.press(key)
				p.wait(moveSettle)
				p.press(keyY)
				p.wait(29 * time.Second)
				if p.says("Snoozed") {
					t.Errorf("it says so with some still to be:\n%s", strings.Join(screen(p.Model), "\n"))
				}
				p.wait(1500 * time.Millisecond)
				if len(p.acts) != 0 || len(p.failures.untold) != 0 {
					t.Errorf("%d are still under way, and it has to tell of %q", len(p.acts), p.failures.untold)
				}
				if acts.most != actsAtOnce || !slices.Equal(slices.Sorted(slices.Values(acts.begun)), slices.Sorted(slices.Values(listed))) {
					t.Errorf("%d at once, %q in all; want %d, and each of %q once", acts.most, acts.begun, actsAtOnce, listed)
				}
				for i, name := range acts.begun { // Those given a turn together may begin in any order.
					if slices.Index(listed, name) >= i+actsAtOnce {
						t.Errorf("%s began before its turn: %q", name, acts.begun)
					}
				}
				if says := p.says("Snoozed 30 sessions."); says != (key == keyZ) {
					t.Errorf("it says how many were snoozed: %v\n%s", says, strings.Join(screen(p.Model), "\n"))
				}
			})
		})
	}
}

// Each that fails is told of by its name, and the one line for the rest counts only
// those.
func TestSomeOfSeveralFailing(t *testing.T) {
	acts := &contendedActs{fails: map[string]error{"s01": errors.New("s01 has begun something"), "s02": errors.New("s02 isn't answering")}}
	pickingMany(t, 4, acts, func(p *livePicker, _ []string) {
		p.press(keyZ)
		p.wait(moveSettle)
		p.press(keyY)
		p.wait(4500 * time.Millisecond)
		if !p.says("Snoozed 2 sessions.") || len(p.failures.untold) != 2 {
			t.Errorf("it has to tell of %q, and shows\n%s", p.failures.untold, strings.Join(screen(p.Model), "\n"))
		}
	})
}

// A picker that closes waits six seconds for all of them: one not begun by then never
// is, and is said not to have been done.
func TestClosingWithSeveralUnderWay(t *testing.T) {
	acts := &contendedActs{}
	pickingMany(t, 12, acts, func(p *livePicker, names []string) {
		p.press(keyZ)
		p.wait(moveSettle)
		p.press(keyY, press('q'))
		began := time.Now()
		told, _ := p.SeeThrough(io.Discard)
		if took := time.Since(began); took != SeeThroughWait {
			t.Errorf("it was waited for %v, want %v", took, SeeThroughWait)
		}
		synctest.Wait()
		begun := slices.Clone(acts.begun)
		var unbegun, unknown []string
		for _, err := range told {
			for _, name := range names {
				switch err.Error() {
				case "Portal stopped waiting before it could begin on " + name + ", so it won't be snoozed.":
					unbegun = append(unbegun, name)
				case "Portal stopped waiting for " + name + " to be snoozed, and doesn't know whether it was.":
					unknown = append(unknown, name)
				}
			}
		}
		if len(unbegun)+len(unknown) != len(told) || len(unbegun)+len(begun) != len(names) || slices.ContainsFunc(unbegun, func(name string) bool { return slices.Contains(begun, name) }) {
			t.Errorf("it tells of %q, with %q begun", told, begun)
		}
		if len(unbegun) == 0 || len(unknown) == 0 {
			t.Errorf("%d never began and %d were under way, want some of each", len(unbegun), len(unknown))
		}
		time.Sleep(time.Hour)
		if !slices.Equal(acts.begun, begun) {
			t.Errorf("given up on, it began %q", acts.begun[len(begun):])
		}
	})
}

// More names than there is room for scroll, what it costs and the keys held in place.
func TestThePromptOfManyScrolls(t *testing.T) {
	var rows []Session
	for i := range 40 {
		rows = append(rows, Session{Name: fmt.Sprintf("s%02d", i)})
	}
	m := listModel(t, prefs.ModeMostRecent, 73, 36, rows, project.Catalog{})
	m.sessionKiller = keymapParityKiller{}
	names := make([]string, len(rows))
	for i, s := range rows {
		names[i] = s.Name
	}
	WithInitialMultiSelect(names)(&m)
	m, _ = pressKeys(m, keyK)
	holds := func(m Model, what string) {
		t.Helper()
		if view := drawn(m); !strings.Contains(view, "Can't be undone.") || !strings.Contains(view, "↑↓ scroll") || !strings.Contains(view, "Kill 40 sessions?") {
			t.Errorf("%s it reads\n%s", what, view)
		}
	}
	if holds(m, "at its top"); !strings.Contains(drawn(m), "s00") || strings.Contains(drawn(m), "s39") {
		t.Errorf("it opens on\n%s", drawn(m))
	}
	for range 60 {
		m, _ = pressKeys(m, keyDown)
	}
	if holds(m, "at its foot"); strings.Contains(drawn(m), "s00") || !strings.Contains(drawn(m), "s39") {
		t.Errorf("scrolled down it shows\n%s", drawn(m))
	}
	at := drawn(m)
	if m, _ = pressKeys(m, keyUp); drawn(m) == at {
		t.Error("an arrow up from the foot moves nothing")
	}

	m.termHeight = 60
	if view := drawn(m); strings.Contains(view, "scroll") || !strings.Contains(view, "s00") || !strings.Contains(view, "s39") {
		t.Errorf("with room for them all it shows\n%s", view)
	}
}

// windowless puts m on a terminal Portal opens no window in.
func windowless(m *Model) {
	m.detectIdentity, m.detectResolution, m.detectResolved = spawn.Identity{}, spawn.ResolutionUnsupported, true
}

// killing has a kill of the session name under way.
func killing(name string) func(m *Model) {
	return func(m *Model) {
		m.acts = append(m.acts, actOf(Session{Name: name}, "killing", "killed", dies, nil))
	}
}

// The footer of a pick leads with the keys for those picked, each with how many it would
// act on, and names one only while it is of use.
func TestTheFooterOfAPick(t *testing.T) {
	const rest = "m toggle · ␣ preview · esc cancel · ↑↓ navigate"
	for name, tt := range map[string]struct {
		picked []string
		stage  func(m *Model)
		want   string
	}{
		"none picked":                     {want: "⏎ open · "},
		"one":                             {picked: []string{"alpha"}, want: "⏎ open 1 · z snooze 1 · k kill 1 · "},
		"one asleep":                      {picked: []string{"charlie"}, want: "⏎ open 1 · k kill 1 · "},
		"several awake":                   {picked: []string{"alpha", "bravo", "delta"}, want: "⏎ open 3 · z snooze 3 · k kill 3 · "},
		"several, one asleep":             {picked: []string{"alpha", "bravo", "charlie", "delta"}, want: "⏎ open 4 · z snooze 3 · k kill 4 · "},
		"none picked, where none opens":   {stage: windowless, want: "⏎ open · "},
		"one, where no window opens":      {picked: []string{"alpha"}, stage: windowless, want: "⏎ open 1 · z snooze 1 · k kill 1 · "},
		"several, where no window opens":  {picked: []string{"alpha", "echo"}, stage: windowless, want: "z snooze 2 · k kill 2 · "},
		"while its windows open":          {picked: []string{"alpha", "echo"}, stage: func(m *Model) { m.burstPending, m.burstTotal = true, 2 }, want: "⏎ open 2 · "},
		"the one being killed":            {picked: []string{"alpha"}, stage: killing("alpha")},
		"one of several being killed":     {picked: []string{"alpha", "charlie", "delta"}, stage: killing("alpha"), want: "z snooze 1 · k kill 2 · "},
		"one of several being put asleep": {picked: []string{"alpha", "delta"}, stage: func(m *Model) { m.acts = append(m.acts, snoozeOf(&snoozerStub{}, Session{Name: "alpha"}, false)) }, want: "z snooze 1 · k kill 2 · "},
	} {
		t.Run(name, func(t *testing.T) {
			m := pickPicker(t, &snoozerStub{}, keymapParityKiller{}, "alpha", tt.picked...)
			m.multiSelectMode = true
			if tt.stage != nil {
				tt.stage(&m)
			}
			if got, _ := splitFooterRow(footerRowVisible(t, sessionsFooterOf(m))); got != tt.want+rest {
				t.Errorf("the footer names %q, want %q", got, tt.want+rest)
			}
		})
	}
}

// Enter opens every session picked or none, so while one is on its way out its key is
// named by neither footer, and says why.
func TestNoOpenIsNamedOverAPickItWouldNotOpen(t *testing.T) {
	m := pickPicker(t, &snoozerStub{}, keymapParityKiller{}, "echo", "alpha", "echo")
	killing("alpha")(&m)
	if after, _ := pressKeys(m, keyEnter); after.burstPending || after.pendingBurstEnter || after.flashText != "alpha is being killed." {
		t.Fatalf("Enter began a burst %v, waits to %v, and says %q", after.burstPending, after.pendingBurstEnter, after.flashText)
	}
	m.history = newPreviewHistory(keymapParityHistory{})
	m, _ = pressKeys(resizedTo(t, m, 73, 36), keySpace)
	if view := drawn(m); m.previewForm() != previewWhole || strings.Contains(view, "⏎") {
		t.Errorf("the whole-screen preview names it:\n%s", view)
	}
}

// What the footer counts follows the list with no key pressed.
func TestTheFooterOfAPickFollowsTheList(t *testing.T) {
	m := pickPicker(t, &snoozerStub{}, keymapParityKiller{}, "alpha", "alpha", "delta", "echo")
	asleep, gone := slices.Clone(pickedRows), slices.Clone(pickedRows)
	asleep[3].Asleep, gone[3].Asleep = true, true
	for _, tt := range []struct {
		listed []Session
		want   string
	}{
		{pickedRows, "⏎ open 3 · z snooze 3 · k kill 3 · "},
		{asleep, "⏎ open 3 · z snooze 2 · k kill 3 · "},
		{gone[:4], "⏎ open 2 · z snooze 1 · k kill 2 · "},
	} {
		m = deliver(t, m, SessionsMsg{Sessions: tt.listed})
		if foot := footerRowVisible(t, sessionsFooterOf(m)); !strings.HasPrefix(foot, tt.want) {
			t.Errorf("the footer names %q, want it to begin %q", foot, tt.want)
		}
	}
}

// Every session ending elsewhere leaves a pick with nothing to act on, and only its end.
func TestTheFooterOfAPickWhoseListEmptied(t *testing.T) {
	m := listModel(t, prefs.ModeAll, 120, 30, []Session{doing("alpha", agents.Idle, time.Hour)}, project.Catalog{})
	m, _ = pressKeys(m, press('m'))
	m.applySessions(nil)
	if got := ansi.Strip(m.sessionsFooter()); !strings.HasSuffix(strings.TrimRight(got, " "), "\nesc cancel") {
		t.Errorf("the footer is %q, want esc alone", got)
	}
	m, _ = pressKeys(m, keyEsc)
	if m.multiSelectMode {
		t.Error("esc left the pick on")
	}
	if got := ansi.Strip(m.sessionsFooter()); !strings.Contains(got, "n new") {
		t.Errorf("with the pick over the footer is %q, want the empty list's", got)
	}
}

// On a phone the keys for those picked, the toggle and the way out all keep their place,
// at two figures each too.
func TestTheFooterOfAPickOnAPhone(t *testing.T) {
	var rows []Session
	var names []string
	for i := range 12 {
		rows = append(rows, Session{Name: fmt.Sprintf("s%02d", i)})
		names = append(names, rows[i].Name)
	}
	for _, tt := range []struct {
		picked int
		stage  func(m *Model)
		want   string
	}{
		{4, func(*Model) {}, "⏎ open 4 · z snooze 4 · k kill 4 · m toggle · esc cancel · …"},
		{12, func(*Model) {}, "⏎ open 12 · z snooze 12 · k kill 12 · m toggle · esc cancel · …"},
		{4, windowless, "z snooze 4 · k kill 4 · m toggle · ␣ preview · esc cancel · …"},
		{12, windowless, "z snooze 12 · k kill 12 · m toggle · ␣ preview · esc cancel · …"},
	} {
		m := listModel(t, prefs.ModeMostRecent, 73, 36, rows, project.Catalog{})
		WithInitialMultiSelect(names[:tt.picked])(&m)
		tt.stage(&m)
		if got, _ := splitFooterRow(footerRowVisible(t, sessionsFooterOf(m))); got != tt.want {
			t.Errorf("the footer names %q, want %q", got, tt.want)
		}
	}
}

// The rules under the header and over the footer have the marks' colour for as long as
// sessions are picked, however that ends, and no other rule or colour changes.
func TestAPicksRulesHaveTheMarksColour(t *testing.T) {
	th := testDarkTheme(t)
	ruled := func(t *testing.T, m Model, want theme.Token) {
		t.Helper()
		var rules []string
		for row := range strings.SplitSeq(m.viewSessionList(), "\n") {
			if text := ansi.Strip(row); strings.Contains(text, headerRuleGlyph) || strings.Contains(text, footerRuleGlyph) {
				rules = append(rules, row)
			}
		}
		if len(rules) != 2 {
			t.Fatalf("%d rules are drawn, want 2:\n%s", len(rules), drawn(m))
		}
		for _, rule := range rules {
			if !strings.Contains(rule, tokenFgSeq(t, want)) {
				t.Errorf("a rule is drawn %q, want it in %s", rule[:min(len(rule), 60)], want.Color())
			}
		}
	}
	list := func(t *testing.T, keys ...tea.KeyPressMsg) Model {
		t.Helper()
		m := pickPicker(t, &snoozerStub{}, keymapParityKiller{}, "alpha")
		m, _ = pressKeys(m, keys...)
		return m
	}
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		want theme.Token
	}{
		"on the list":                  {nil, th.Border},
		"as picking starts":            {[]tea.KeyPressMsg{pressM}, th.AccentPrimary},
		"with none picked":             {[]tea.KeyPressMsg{pressM, pressM}, th.AccentPrimary},
		"finding in a pick":            {[]tea.KeyPressMsg{pressM, keySlash, press('a')}, th.AccentPrimary},
		"a pick's prompt left":         {[]tea.KeyPressMsg{pressM, keyK, keyEsc}, th.AccentPrimary},
		"left by esc":                  {[]tea.KeyPressMsg{pressM, keyEsc}, th.Border},
		"left by Enter on none":        {[]tea.KeyPressMsg{pressM, pressM, keyEnter}, th.Border},
		"over by a snooze":             {[]tea.KeyPressMsg{pressM, keyZ}, th.Border},
		"over by a kill":               {[]tea.KeyPressMsg{pressM, keyK, keyY}, th.Border},
		"finding with nothing picking": {[]tea.KeyPressMsg{keySlash, press('a')}, th.Border},
	} {
		t.Run(name, func(t *testing.T) { ruled(t, list(t, tt.keys...), tt.want) })
	}

	t.Run("while its windows open", func(t *testing.T) {
		m := pickPicker(t, &snoozerStub{}, keymapParityKiller{}, "alpha", "alpha", "echo")
		WithInitialBurstOpening(1, 2)(&m)
		ruled(t, m, th.AccentPrimary)
	})

	t.Run("without colour neither has any", func(t *testing.T) {
		m := list(t, pressM)
		m.colourless = true
		rows, w := strings.Split(m.viewSessionList(), "\n"), m.contentWidth()
		for _, glyph := range []string{headerRuleGlyph, footerRuleGlyph} {
			if !slices.Contains(rows, strings.Repeat(glyph, w)) {
				t.Errorf("no rule of bare %s is drawn:\n%s", glyph, drawn(m))
			}
		}
	})
}

// The whole-screen preview in a pick opens those picked, where it can, and snoozes none.
func TestTheWholePreviewInAPick(t *testing.T) {
	m := pickPicker(t, &snoozerStub{}, keymapParityKiller{}, "alpha", "alpha", "echo")
	m.history = newPreviewHistory(keymapParityHistory{})
	m = resizedTo(t, m, 73, 36)
	m, _ = pressKeys(m, keySpace)
	if m.previewForm() != previewWhole {
		t.Fatal("precondition: the preview must have the whole screen")
	}
	if !strings.Contains(drawn(m), "⏎ open 2 selected") {
		t.Errorf("it doesn't name the open:\n%s", drawn(m))
	}
	windowless(&m)
	if view := drawn(m); strings.Contains(view, "⏎") {
		t.Errorf("where no window opens it names it:\n%s", view)
	}
	for _, key := range []tea.KeyPressMsg{keyZ, keyK} {
		if after, _ := pressKeys(m, key); after.modal != modalNone || len(after.acts) != 0 {
			t.Errorf("%s did something there", key)
		}
	}
}

// Once y has ended a pick, the header names the orders again, and a tap on one is for
// that, though the list changed behind the prompt and the highlight goes nowhere.
func TestAnOrderTappedAsAPicksPromptCloses(t *testing.T) {
	m := listModel(t, prefs.ModeMostRecent, 120, 40, pickedRows, project.Catalog{})
	m.sessionKiller = keymapParityKiller{}
	m, _ = pressKeys(m, pressM, keyDown, pressM, keyDown, keyK)
	m = deliver(t, m, SessionsMsg{Sessions: append(slices.Clone(pickedRows), Session{Name: "foxtrot"})})
	m, _ = pressKeys(m, keyY)
	x, y := orderAt(t, m, "by state")
	if m, _ = tappedAt(t, m, x, y); m.sessionListMode != prefs.ModeByState {
		t.Errorf("the list is in %s, want the order tapped", m.sessionListMode)
	}
}

// The band a pick hides comes back as its prompt closes, which is the user's own doing: a
// page down goes by the list as it then is, and rests no key.
func TestAPageDownAsAPicksPromptCloses(t *testing.T) {
	var rows []Session
	for i := range 60 {
		rows = append(rows, Session{Name: fmt.Sprintf("s%02d", i)})
	}
	rows[59].Asleep = true
	m, _ := stoppedList(t, prefs.ModeMostRecent, 120, 30, restartedAt(testNow), rows...)
	m.sessionKiller = keymapParityKiller{}
	m, _ = pressKeys(m, pressM, keyDown, keyDown, keyK, keyY)
	if !m.tellsOfStop() {
		t.Fatal("precondition: the band must be back once the pick is over")
	}
	if m, _ = pressKeys(m, pageDownKey); m.keysRest() {
		t.Error("a page down rests the keys, though the user has seen no other list")
	}
}

// Enter waiting to hear which terminal it is in is over once something else is asked of
// those picked: no window opens behind the prompt.
func TestAnEnterStillWaitingIsDroppedByWhatIsAskedNext(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{keyZ, keyK} {
		m := pickPicker(t, &snoozerStub{}, keymapParityKiller{}, "alpha", "alpha", "echo")
		wireBurstSeams(&m, &spawntest.FakeAdapter{}, spawn.ResolutionNative, allPresent, &spawntest.FakeAckChannel{})
		m.detectDispatched = true
		m, _ = pressKeys(m, keyEnter)
		if !m.pendingBurstEnter {
			t.Fatal("precondition: Enter must wait for the terminal to be told")
		}
		m, _ = pressKeys(m, key)
		if m = deliver(t, m, terminalDetectedMsg{identity: ghosttyIdentity()}); m.burstPending || m.modal == modalNone {
			t.Errorf("%s: a burst begun %v, under modal %v", key, m.burstPending, m.modal)
		}
	}
}

// A yes to deleting what was saved of a session asleep is none to ending what it runs
// now: the prompt asks again, of things as they are, and hears nothing at first.
func TestAKillOfOneWokenSinceItWasAskedOfAsksAgain(t *testing.T) {
	woken := slices.Clone(pickedRows)
	woken[2].Asleep = false
	for name, tt := range map[string]struct {
		picked       []string
		prompt       modalState
		first, again string
		kills        int
	}{
		"one":                      {nil, modalKillConfirm, "Deletes the session.", "It has woken up. Ends the session.", 1},
		"the one picked":           {[]string{"charlie"}, modalKillConfirm, "Deletes the session.", "It has woken up. Ends the session.", 1},
		"one of several":           {[]string{"alpha", "charlie"}, modalKillSeveral, "deletes those asleep.", "charlie has woken up. Ends the sessions. Can't", 2},
		"one of several, one gone": {[]string{"charlie", "zulu"}, modalKillSeveral, "deletes those asleep.", "It has woken up. Ends the session. Can't", 1},
	} {
		t.Run(name, func(t *testing.T) {
			m := listModel(t, prefs.ModeMostRecent, 120, 40, append(slices.Clone(pickedRows), Session{Name: "zulu"}), project.Catalog{})
			m.sessionKiller = keymapParityKiller{}
			if tt.picked != nil {
				WithInitialMultiSelect(tt.picked)(&m)
			}
			m.moveSessionCursor("charlie")
			m, _ = pressKeys(m, keyK)
			if view := said(m); m.modal != tt.prompt || !strings.Contains(view, tt.first) || strings.Contains(view, "woken") {
				t.Fatalf("it asks under modal %v:\n%s", m.modal, view)
			}

			m = deliver(t, m, SessionsMsg{Sessions: woken})
			m, _ = pressKeys(m, keyY)
			if view := said(m); len(m.acts) != 0 || m.modal != tt.prompt || !strings.Contains(view, tt.again) || strings.Contains(view, "asleep") {
				t.Errorf("y began %d kills, leaving modal %v:\n%s\nwant it to ask again", len(m.acts), m.modal, view)
			}
			if m, _ = pressKeys(m, keyY); len(m.acts) != 0 {
				t.Error("a second y already on its way answered what it now asks")
			}
			if m, _ = pressKeys(stood(m), keyY); len(m.acts) != tt.kills || m.modal != modalNone {
				t.Errorf("a yes to what it now asks began %d kills, want %d", len(m.acts), tt.kills)
			}
			if m, _ = pressKeys(m, keyK); m.modal != modalKillConfirm || strings.Contains(said(m), "woken") {
				t.Errorf("the next prompt, under modal %v, reads\n%s\nwant nothing of what woke", m.modal, drawn(m))
			}
		})
	}
}

// said is what m says, a space for each break between its rows and its frame's sides.
func said(m Model) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(drawn(m), "│", " ")), " ")
}

// What woke is all that tells the prompt from the one just answered, so it shows whatever
// the size, however far the names are scrolled, for as long as the prompt is up.
func TestAKillPromptThatAsksAgainSaysWhatWokeWhereItAlwaysShows(t *testing.T) {
	var rows []Session
	for i := range 26 {
		rows = append(rows, Session{Name: fmt.Sprintf("s%02d", i), Asleep: i > 20})
	}
	awake := func(rows []Session, names ...string) []Session {
		rows = slices.Clone(rows)
		for i, s := range rows {
			rows[i].Asleep = s.Asleep && !slices.Contains(names, s.Name)
		}
		return rows
	}
	for _, size := range []struct{ w, h int }{{120, 40}, {73, 36}, {45, 20}, {40, 20}, {138, 15}, {73, 12}, {40, 12}, {120, 10}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			m := listModel(t, prefs.ModeByState, size.w, size.h, rows, project.Catalog{})
			m.sessionKiller = keymapParityKiller{}
			var names []string
			for _, s := range rows {
				names = append(names, s.Name)
			}
			WithInitialMultiSelect(names)(&m)
			m, _ = pressKeys(m, keyK, keyDown, keyDown)
			at := asked(t, m)[m.several.top]

			m = deliver(t, m, SessionsMsg{Sessions: awake(rows, "s24")})
			m, _ = pressKeys(m, keyY)
			if view := drawn(m); !strings.Contains(said(m), "s24 has woken up.") || len(m.acts) != 0 {
				t.Fatalf("it doesn't say what woke, %d kills begun:\n%s", len(m.acts), view)
			}
			if got := asked(t, m)[m.several.top]; got != at {
				t.Errorf("the names are scrolled to %q, want %q as they were", got, at)
			}
			for range 30 {
				if m, _ = pressKeys(stood(m), keyDown); !strings.Contains(said(m), "s24 has woken up.") {
					t.Fatalf("scrolled to %d it doesn't say what woke:\n%s", m.several.top, drawn(m))
				}
			}

			m = deliver(t, m, SessionsMsg{Sessions: awake(rows, "s24", "s22")[:25]})
			if m, _ = pressKeys(m, keyY); !strings.Contains(said(m), "2 of them have woken up.") || len(m.acts) != 0 {
				t.Errorf("with a second awake, %d kills begun, it reads\n%s", len(m.acts), drawn(m))
			}
			if furthest := m.severalLayout().maxOffset(modalRoom(m.contentHeight())); m.several.top != furthest {
				t.Errorf("one of them gone, the names are scrolled to %d, want their foot, %d", m.several.top, furthest)
			}
		})
	}

	t.Run("in amber, over what the kill does", func(t *testing.T) {
		th := testDarkTheme(t)
		for name, layout := range map[string]panelLayout{
			"one": destructiveConfirmLayout(killModalSpec(Session{Name: "alpha"}, false, true), 73, 36, th, false),
			"several": destructiveConfirmLayout(several{key: killKey, sessions: []severalOf{
				{Session: Session{Name: "alpha"}, woken: true}, {Session: Session{Name: "bravo"}},
			}}.spec(73, th, false), 73, 36, th, false),
		} {
			body := layout.compartments[1]
			ink := headerStyle(th.AccentAttention, th, false)
			if row := body[len(body)-2]; row != ink.Render("It has woken up.") && row != ink.Render("alpha has woken up.") {
				t.Errorf("%s: over its last row is %q", name, row)
			}
		}
	})

	t.Run("one alone, though its name fills the screen", func(t *testing.T) {
		long := Session{Name: "alpha", Label: strings.Repeat("a long label ", 40), Asleep: true}
		m := listModel(t, prefs.ModeMostRecent, 45, 14, []Session{long}, project.Catalog{})
		m.sessionKiller = keymapParityKiller{}
		m, _ = pressKeys(m, keyK)
		long.Asleep = false
		m = deliver(t, m, SessionsMsg{Sessions: []Session{long}})
		if m, _ = pressKeys(m, keyY); !strings.Contains(said(m), "It has woken up.") {
			t.Errorf("it reads\n%s", drawn(m))
		}
	})

	t.Run("by no name that would take it two rows", func(t *testing.T) {
		a := several{key: killKey, sessions: []severalOf{{Session: Session{Name: strings.Repeat("x", 30)}, woken: true}, {}}}
		for width, want := range map[int]string{73: strings.Repeat("x", 30) + " has woken up.", 45: "One of them has woken up."} {
			if got := a.woke(width); got != want {
				t.Errorf("%d cells wide it says %q, want %q", width, got, want)
			}
		}
	})
}

// A snooze of several that is of use on one alone says what the prompt of one does.
func TestASnoozeOfSeveralLeftWithOneSaysWhatItCosts(t *testing.T) {
	for want, work := range map[string]agents.Work{
		"Open it to bring it back.":                agents.NotAtWork,
		"Its agent is working. Snoozing stops it.": agents.AtWork,
		"make is running. Snoozing ends it.":       {Program: "make"},
	} {
		if got := (several{key: snoozeKey, sessions: []severalOf{{work: work}}}).costs(120); got != want {
			t.Errorf("of %+v it says %q, want %q", work, got, want)
		}
	}
}

// The kill is told of each whether the prompt called it asleep, as it called it last.
func TestAKillIsToldWhatThePromptCalledAsleep(t *testing.T) {
	for name, tt := range map[string]struct {
		picked []string
		wakes  bool
		want   []string
	}{
		"one":                     {nil, false, []string{"charlie asleep"}},
		"one woken":               {nil, true, []string{"charlie"}},
		"several":                 {[]string{"alpha", "charlie"}, false, []string{"alpha", "charlie asleep"}},
		"several, of which woken": {[]string{"alpha", "charlie"}, true, []string{"alpha", "charlie"}},
	} {
		t.Run(name, func(t *testing.T) {
			told := &toldKiller{}
			m := pickPicker(t, nil, told, "charlie", tt.picked...)
			m, _ = pressKeys(m, keyK)
			if tt.wakes {
				woken := slices.Clone(pickedRows)
				woken[2].Asleep = false
				m = deliver(t, m, SessionsMsg{Sessions: woken})
				m, _ = pressKeys(m, keyY)
			}
			m, _ = pressKeys(stood(m), keyY)
			done(m)
			if got := slices.Sorted(slices.Values(told.of)); !slices.Equal(got, tt.want) {
				t.Errorf("it was told of %q, want %q", got, tt.want)
			}
		})
	}
}

// toldKiller notes each kill, and whether it was told the session is asleep.
type toldKiller struct {
	mu sync.Mutex
	of []string
}

func (k *toldKiller) DeleteKilled(Session) error { return nil }

func (k *toldKiller) KillSession(s Session, _ bool) error {
	name := s.Name
	if s.Asleep {
		name += " asleep"
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.of = append(k.of, name)
	return nil
}

// The one picked being snoozed unasked, a second z was for that too: it does nothing to
// the session highlighted, which was never picked.
func TestASecondZAfterAPickOfOneIsForNoOther(t *testing.T) {
	for on, next := range map[string]string{"alpha": "alpha", "delta": "echo"} {
		snoozer := &snoozerStub{}
		m, _ := pressKeys(pickPicker(t, snoozer, nil, on, "delta"), keyZ, keyZ)
		if got := snoozer.snoozed(m); !slices.Equal(got, []string{"delta"}) || selectedSessionName(t, m) != next {
			t.Errorf("with %s highlighted z z snoozed %q, and left the cursor on %q; want delta alone, and %s", on, got, selectedSessionName(t, m), next)
		}
		if m, _ = pressKeys(stood(m), keyZ); len(snoozer.snoozed(m)) != 2 {
			t.Errorf("a moment on, z snoozed %q, want %s too", snoozer.snoozed(m), next)
		}
	}
}

// The highlight goes past a session on its way out by an earlier key, as past one going
// by the same.
func TestTheHighlightMovesPastWhatIsGoingAlready(t *testing.T) {
	for name, tt := range map[string]struct {
		on     string
		picked []string
		going  []string
		goes   string
	}{
		"one killed":                      {"alpha", nil, []string{"bravo"}, "charlie"},
		"one killed, none left below":     {"delta", nil, []string{"echo"}, "delta"},
		"several killed":                  {"alpha", []string{"alpha", "bravo"}, []string{"charlie"}, "delta"},
		"several killed, none left below": {"delta", []string{"delta", "echo"}, []string{"charlie"}, "bravo"},
	} {
		t.Run(name, func(t *testing.T) {
			m := listModel(t, prefs.ModeMostRecent, 120, 40, pickedRows, project.Catalog{})
			m.sessionKiller = keymapParityKiller{}
			for _, s := range tt.going {
				m.acts = append(m.acts, actOf(Session{Name: s}, "snoozing", "snoozed", sleeps, nil))
			}
			if tt.picked != nil {
				WithInitialMultiSelect(tt.picked)(&m)
			}
			m.moveSessionCursor(tt.on)
			m, _ = pressKeys(m, keyK, keyY)
			if got := selectedSessionName(t, m); got != tt.goes {
				t.Errorf("the cursor is on %q, want %q", got, tt.goes)
			}
		})
	}
	t.Run("but not past one being renamed", func(t *testing.T) {
		m := pickPicker(t, nil, keymapParityKiller{}, "alpha", "alpha", "echo")
		m.acts = append(m.acts, actOf(Session{Name: "bravo"}, "renaming", "renamed", stays, nil))
		if m, _ = pressKeys(m, keyK, keyY); selectedSessionName(t, m) != "bravo" {
			t.Errorf("the cursor is on %q, want bravo", selectedSessionName(t, m))
		}
	})
}

// Each session has one row where its name and what is said beside it fit on one: the
// prompt is as wide as that needs, up to a width of its own. What doesn't fit goes under
// the name, whole.
func TestTheRowsOfAPromptOfSeveral(t *testing.T) {
	runs := func(name string, suspended bool) agents.Work { return agents.Work{Program: name, Suspended: suspended} }
	of := []severalOf{
		{Session: Session{Name: "move secrets out of the cluster"}, work: agents.NotAtWork},
		{Session: Session{Name: "worker shutdown breaks jobs"}, work: agents.AtWork},
		{Session: Session{Name: "dev server"}, work: runs("terraform-provider-docs", true)},
	}
	narrow := append(slices.Clone(of), severalOf{Session: Session{Name: "sort the inbox"}, work: agents.WorkUntold})
	for name, tt := range map[string]struct {
		width int
		of    []severalOf
		rows  []string
		wide  int
	}{
		"with room": {width: 116, of: of, wide: 73, rows: []string{
			"• move secrets out of the cluster",
			"• worker shutdown breaks jobs  its agent is working",
			"• dev server                   terraform-provider-docs is suspended",
		}},
		"too narrow for them all in one column": {width: 57, of: narrow, wide: 57, rows: []string{
			"• move secrets out of the cluster",
			"• worker shutdown breaks jobs  its agent is working",
			"• dev server",
			"    terraform-provider-docs is suspended",
			"• sort the inbox               can't tell",
		}},
		"too narrow for one row": {width: 38, of: of, wide: 37, rows: []string{
			"• move secrets out of the",
			"  cluster",
			"• worker shutdown breaks jobs",
			"    its agent is working",
			"• dev server",
			"    terraform-provider-docs is",
			"    suspended",
		}},
		"too narrow for a bullet": {width: 10, of: []severalOf{
			{Session: Session{Name: "ab"}, work: agents.NotAtWork}, {Session: Session{Name: "cd"}, work: agents.NotAtWork},
		}, wide: 16, rows: []string{"ab", "cd"}},
		"one alone, no list": {width: 40, of: of[2:], wide: 34, rows: []string{
			"dev server",
			"  terraform-provider-docs is",
			"  suspended",
		}},
		"short ones, no wider than a prompt of one": {width: 116, of: of[:1], wide: 37, rows: []string{"move secrets out of the cluster"}},
		"never past its own width": {
			width: 200, wide: 76, rows: []string{"• " + strings.Repeat("x", 68), "• " + strings.Repeat("y", 68), "  yyy"},
			of: []severalOf{
				{Session: Session{Name: strings.Repeat("x", 68)}, work: agents.NotAtWork},
				{Session: Session{Name: strings.Repeat("y", 71)}, work: agents.NotAtWork},
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			th := testDarkTheme(t)
			layout := destructiveConfirmLayout(several{key: snoozeKey, sessions: tt.of}.spec(tt.width, th, true), tt.width, 40, th, true)
			var rows []string
			for _, row := range layout.compartments[1][:len(layout.compartments[1])-layout.held] {
				rows = append(rows, strings.TrimRight(ansi.Strip(row), " "))
			}
			if !slices.Equal(rows, tt.rows) {
				t.Errorf("its rows are\n%s\nwant\n%s", strings.Join(rows, "\n"), strings.Join(tt.rows, "\n"))
			}
			if _, inner := framedPanelRows(layout.compartments, th.Border, th, true); inner+2 != tt.wide {
				t.Errorf("it is %d cells wide, want %d", inner+2, tt.wide)
			}
		})
	}
}

// The bullet is quieter than the name it is before.
func TestTheInkOfAListedSession(t *testing.T) {
	th := testDarkTheme(t)
	for name, tt := range map[string]struct {
		key string
		ink theme.Token
	}{"a snooze": {snoozeKey, th.AccentPrimary}, "a kill": {killKey, th.StateDestructive}} {
		spec := several{key: tt.key, sessions: []severalOf{
			{Session: Session{Name: "alpha"}, work: agents.NotAtWork}, {Session: Session{Name: "bravo"}},
		}}.spec(73, th, false)
		want := headerStyle(th.TextMuted, th, false).Render("• ") + headerStyle(tt.ink, th, false).Bold(true).Render("alpha")
		if got := destructiveNameRows(spec, 60, th, false)[0]; got != want {
			t.Errorf("%s: the row is %q, want %q", name, got, want)
		}
	}
}
