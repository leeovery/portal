package tui

import (
	"errors"
	"fmt"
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
	m.sessionKiller = killer
	if snoozer != nil {
		m.sessionSnoozer = snoozer
	}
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

	t.Run("a kill asks once only where one is at work, listing them all, those asleep marked", func(t *testing.T) {
		snoozer := &snoozerStub{working: []string{"alpha", "charlie"}, untold: []string{"echo"}}
		m, kills := killPicker(t, prefs.ModeMostRecent, pickedRows, snoozer, "delta")
		WithInitialMultiSelect([]string{"echo", "alpha", "charlie", "bravo"})(&m)
		m, _ = pressKeys(m, keyK)
		if got, want := asked(t, m), []string{"alpha its agent is working", "build checklist", "charlie asleep", "echo can't tell"}; m.modal != modalKillSeveral || !slices.Equal(got, want) || snoozer.looks != 1 {
			t.Errorf("modal %v lists %q after %d looks, want %q", m.modal, got, snoozer.looks, want)
		}
		if view := drawn(m); !strings.Contains(view, "? Kill 4 sessions?") || !strings.Contains(view, "Killing ends what's running in them.") || !strings.Contains(view, "y kill") {
			t.Errorf("the prompt reads\n%s", view)
		}
		if m, _ = pressKeys(m, keyY); len(m.acts) != 0 {
			t.Error("a y already on its way answered it")
		}
		m, _ = pressKeys(stood(m), keyY)
		if got, want := kills.told(m), []string{"kill alpha asked", "kill bravo", "kill charlie asleep", "kill echo asked"}; !slices.Equal(got, want) || m.MultiSelectActive() {
			t.Errorf("it killed %q, want %q", got, want)
		}
	})

	t.Run("and with none at work it asks nothing, the pick over and the keys at rest", func(t *testing.T) {
		m, kills := killPicker(t, prefs.ModeMostRecent, pickedRows, &snoozerStub{}, "alpha")
		WithInitialMultiSelect([]string{"alpha", "bravo", "charlie"})(&m)
		m, cmd := pressKeys(m, keyK, keyK)
		if got, want := kills.told(m), []string{"kill alpha", "kill bravo", "kill charlie asleep"}; !slices.Equal(got, want) || m.modal != modalNone || m.MultiSelectActive() || selectedSessionName(t, m) != "delta" {
			t.Fatalf("it killed %q under modal %v, the highlight on %q; want %q alone, the second k for them too", got, m.modal, selectedSessionName(t, m), want)
		}
		_ = cmd
	})

	t.Run("one the list has no row for is asked of all the same", func(t *testing.T) {
		m := pickPicker(t, &snoozerStub{working: []string{"echo"}}, keymapParityKiller{}, "alpha", "alpha", "echo")
		m, _ = pressKeys(m, keySlash, press('a'), press('l'), press('p'), keyEnter, keyK)
		if got := asked(t, m); !slices.Equal(got, []string{"alpha", "echo its agent is working"}) {
			t.Errorf("with echo off the list it asks of %q, want both picked", got)
		}
	})

	t.Run("esc goes back to the pick as it was", func(t *testing.T) {
		for _, key := range []tea.KeyPressMsg{keyZ, keyK} {
			m := pickPicker(t, &snoozerStub{working: []string{"echo"}}, keymapParityKiller{}, "delta", "alpha", "echo")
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
		if m.modal != modalSnooze || m.endPrompt.session.Name != "bravo" {
			t.Fatalf("modal %v of %q, want the one session's prompt, of bravo", m.modal, m.endPrompt.session.Name)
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
		if m.modal != modalKillConfirm || m.endPrompt.session.Name != "bravo" {
			t.Fatalf("modal %v of %q, want the one session's prompt, of bravo", m.modal, m.endPrompt.session.Name)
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
		"a snooze, those asleep and on their way out": {keyZ, []string{"alpha"}, []string{"bravo"}, []string{"alpha", "bravo", "charlie", "delta", "echo"}, []string{"delta can't tell", "echo"}},
		"a kill, only one being killed":               {keyK, []string{"alpha"}, []string{"bravo"}, []string{"alpha", "bravo", "charlie"}, []string{"build checklist can't tell", "charlie asleep"}},
		"a snooze, one left":                          {keyZ, nil, nil, []string{"alpha", "charlie"}, []string{"alpha can't tell"}},
		"a snooze, none left":                         {keyZ, []string{"alpha"}, []string{"bravo"}, []string{"alpha", "bravo", "charlie"}, nil},
		"a kill, none left":                           {keyK, []string{"alpha", "delta"}, nil, []string{"alpha", "delta"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			m := pickPicker(t, &snoozerStub{untold: []string{"alpha", "bravo", "delta"}}, keymapParityKiller{}, "alpha", tt.picked...)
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
			m, _ := pressKeys(pickPicker(t, &snoozerStub{}, keymapParityKiller{}, tt.on, tt.picked...), keyK)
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
// is, and is said not to have been done. Of those killed it says where they went, beside.
func TestClosingWithSeveralUnderWay(t *testing.T) {
	for _, way := range []endWay{snoozing, killing} {
		t.Run(way.verb(), func(t *testing.T) { closeWithSeveralUnderWay(t, way) })
	}
}

func closeWithSeveralUnderWay(t *testing.T, way endWay) {
	acts := &contendedActs{}
	pickingMany(t, 12, acts, func(p *livePicker, names []string) {
		p.press(press(rune(way.words().key[0])))
		p.wait(moveSettle)
		p.press(keyY, press('q'))
		began := time.Now()
		var says strings.Builder
		told, _ := p.SeeThrough(&says)
		if took := time.Since(began); took != SeeThroughWait {
			t.Errorf("it was waited for %v, want %v", took, SeeThroughWait)
		}
		synctest.Wait()
		begun := slices.Clone(acts.begun)
		var unbegun, unknown []string
		for _, err := range told {
			for _, name := range names {
				switch err.Error() {
				case "Portal stopped waiting before it could begin on " + name + ", so it won't be " + way.words().done + ".":
					unbegun = append(unbegun, name)
				case "Portal stopped waiting for " + name + " to be " + way.words().done + ", and doesn't know whether it was.":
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
		done := len(names) - len(told)
		if where := killing.severalNotice(done).text + "\n"; done < 2 || strings.HasSuffix(says.String(), where) != (way == killing) || strings.Contains(says.String(), "Snoozed") {
			t.Errorf("with %d done it says\n%s", done, says.String())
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
	m.sessionKiller, m.sessionSnoozer = keymapParityKiller{}, &snoozerStub{working: []string{"s20"}}
	names := make([]string, len(rows))
	for i, s := range rows {
		names[i] = s.Name
	}
	WithInitialMultiSelect(names)(&m)
	m, _ = pressKeys(m, keyK)
	m = stood(m)
	holds := func(m Model, what string) {
		t.Helper()
		if view := drawn(m); !strings.Contains(view, "Killing ends what's running in them.") || !strings.Contains(view, "↑↓ scroll") || !strings.Contains(view, "Kill 40 sessions?") {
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

// beingKilled has a kill of the session name under way.
func beingKilled(name string) func(m *Model) {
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
		"none picked":                    {want: "⏎ open · "},
		"one":                            {picked: []string{"alpha"}, want: "⏎ open 1 · z snooze 1 · k kill 1 · "},
		"one asleep":                     {picked: []string{"charlie"}, want: "⏎ open 1 · k kill 1 · "},
		"several awake":                  {picked: []string{"alpha", "bravo", "delta"}, want: "⏎ open 3 · z snooze 3 · k kill 3 · "},
		"several, one asleep":            {picked: []string{"alpha", "bravo", "charlie", "delta"}, want: "⏎ open 4 · z snooze 3 · k kill 4 · "},
		"none picked, where none opens":  {stage: windowless, want: "⏎ open · "},
		"one, where no window opens":     {picked: []string{"alpha"}, stage: windowless, want: "⏎ open 1 · z snooze 1 · k kill 1 · "},
		"several, where no window opens": {picked: []string{"alpha", "echo"}, stage: windowless, want: "z snooze 2 · k kill 2 · "},
		"while its windows open":         {picked: []string{"alpha", "echo"}, stage: func(m *Model) { m.burstPending, m.burstTotal = true, 2 }, want: "⏎ open 2 · "},
		"the one being killed":           {picked: []string{"alpha"}, stage: beingKilled("alpha")},
		"one of several being killed":    {picked: []string{"alpha", "charlie", "delta"}, stage: beingKilled("alpha"), want: "z snooze 1 · k kill 2 · "},
		"one of several being put asleep": {picked: []string{"alpha", "delta"}, stage: func(m *Model) {
			m.acts = append(m.acts, actOf(Session{Name: "alpha"}, "snoozing", "snoozed", sleeps, nil))
		}, want: "z snooze 1 · k kill 2 · "},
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
	beingKilled("alpha")(&m)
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
		"a pick's card left":           {[]tea.KeyPressMsg{pressM, press('?'), keyEsc}, th.AccentPrimary},
		"left by esc":                  {[]tea.KeyPressMsg{pressM, keyEsc}, th.Border},
		"left by Enter on none":        {[]tea.KeyPressMsg{pressM, pressM, keyEnter}, th.Border},
		"over by a snooze":             {[]tea.KeyPressMsg{pressM, keyZ}, th.Border},
		"over by a kill":               {[]tea.KeyPressMsg{pressM, keyK}, th.Border},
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
	m = deliver(t, stood(m), SessionsMsg{Sessions: append(slices.Clone(pickedRows), Session{Name: "foxtrot"})})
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
	m, _ = pressKeys(m, pressM, keyDown, keyDown, keyK)
	m, _ = pressKeys(stood(m), keyY)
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
		m := pickPicker(t, &snoozerStub{working: []string{"echo"}}, keymapParityKiller{}, "alpha", "alpha", "echo")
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

// A snooze of several that is of use on one alone says what the prompt of one does.
func TestASnoozeOfSeveralLeftWithOneSaysWhatItCosts(t *testing.T) {
	for want, work := range map[string]agents.Work{
		"Open it to bring it back.":                agents.NotAtWork,
		"Its agent is working. Snoozing stops it.": agents.AtWork,
		"make is running. Snoozing ends it.":       {Program: "make"},
	} {
		if got := (several{way: snoozing, sessions: []severalOf{{work: work}}}).costs(120); got != want {
			t.Errorf("of %+v it says %q, want %q", work, got, want)
		}
	}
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
			m.sessionSnoozer = &snoozerStub{}
			m, _ = pressKeys(m, keyK)
			if got := selectedSessionName(t, m); got != tt.goes {
				t.Errorf("the cursor is on %q, want %q", got, tt.goes)
			}
		})
	}
	t.Run("but not past one being renamed", func(t *testing.T) {
		m := pickPicker(t, &snoozerStub{}, keymapParityKiller{}, "alpha", "alpha", "echo")
		m.acts = append(m.acts, actOf(Session{Name: "bravo"}, "renaming", "renamed", stays, nil))
		if m, _ = pressKeys(m, keyK); selectedSessionName(t, m) != "bravo" {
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
			layout := destructiveConfirmLayout(several{way: snoozing, sessions: tt.of}.spec(tt.width, th, true), tt.width, 40, th, true)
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
		way endWay
		ink theme.Token
	}{"a snooze": {snoozing, th.AccentPrimary}, "a kill": {killing, th.AccentPrimary}} {
		spec := several{way: tt.way, sessions: []severalOf{
			{Session: Session{Name: "alpha"}, work: agents.NotAtWork}, {Session: Session{Name: "bravo"}},
		}}.spec(73, th, false)
		want := headerStyle(th.TextMuted, th, false).Render("• ") + headerStyle(tt.ink, th, false).Bold(true).Render("alpha")
		if got := destructiveNameRows(spec, 60, th, false)[0]; got != want {
			t.Errorf("%s: the row is %q, want %q", name, got, want)
		}
	}
}
