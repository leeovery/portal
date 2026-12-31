package tui

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
)

// BringBack and Wake have slowActs a SessionRestorer too.
func (a *slowActs) BringBack(s Session) (bool, error) { return true, a.do("open " + s.Name) }
func (a *slowActs) Unopened(s Session)                { _ = a.do("leave " + s.Name) }
func (a *slowActs) Wake(s Session) error              { return a.do("wake " + s.Name) }

// wakePicker is snoozePicker with bravo asleep and the cursor on it, waking through the
// restorer returned, which has it running in the next listing.
func wakePicker(t *testing.T, snoozer *snoozerStub) (Model, *restorerStub) {
	t.Helper()
	rows := slices.Clone(snoozeRows)
	rows[1].Asleep = true
	restorer, lister := &restorerStub{}, &rowActionLister{sessions: rows}
	restorer.woke = func(string) { lister.sessions = snoozeRows }
	m := snoozePicker(t, rows, snoozer, "bravo-d4e5f6")
	m.sessionRestorer, m.sessionLister = restorer, lister
	return m, restorer
}

func TestWake(t *testing.T) {
	t.Run("z on a sleeping session wakes it, the picker staying on it and saying nothing", func(t *testing.T) {
		snoozer := &snoozerStub{working: []string{"bravo-d4e5f6"}}
		m, restorer := wakePicker(t, snoozer)
		m, cmd := pressKeys(m, keyZ)
		if got := restorer.woken(m); !slices.Equal(got, []string{"bravo-d4e5f6"}) || m.modal != modalNone || snoozer.looks != 0 || len(restorer.asked) != 0 {
			t.Fatalf("woke %q, modal %v after %d looks at its work; want it woken unasked, and not opened", got, m.modal, snoozer.looks)
		}
		m, next := land(t, m, cmd)
		if on := selectedSessionName(t, m); quits(next) || m.Selected() != "" || on != "bravo-d4e5f6" || m.rowOf(on).Asleep {
			t.Errorf("it selected %q, the cursor on %q; want the picker still, on the session, which runs:\n%s", m.Selected(), on, drawn(m))
		}
		requireNothingSaid(t, m)
	})

	t.Run("one that can't be is told of as a failure, asleep still", func(t *testing.T) {
		m, restorer := wakePicker(t, &snoozerStub{})
		restorer.err = errors.New(stillAsleep)
		m, cmd := pressKeys(m, keyZ)
		m, next := land(t, m, cmd)
		assertSaidAndOpen(t, m, next, stillAsleep, []string{"alpha-a1b2c3", "bravo-d4e5f6", "charlie-g7h8i9"})
		if told, _ := m.SeeThrough(io.Discard); len(told) != 1 {
			t.Errorf("%v are left to tell, want it alone", told)
		}
	})

	t.Run("a killed session is left as it is", func(t *testing.T) {
		m, _ := killPicker(t, prefs.ModeByState, killRows, &snoozerStub{}, "alpha")
		m = openKilled(t, m)
		m.highlight(lineID{lineKilledSession, "zulu"})
		if m, _ = pressKeys(m, keyZ); len(m.acts) != 0 || m.modal != modalNone || m.flashText != "" {
			t.Errorf("%d things begun, modal %v, saying %q", len(m.acts), m.modal, m.flashText)
		}
	})
}

// While a session wakes, z and k say so, and all that doesn't undo it goes ahead.
func TestASessionBeingWoken(t *testing.T) {
	waking := func(t *testing.T, test func(p *livePicker, acts *slowActs)) {
		acts := &slowActs{takes: map[string]time.Duration{"wake alpha": 5 * time.Second}}
		acting(t, acts, func(p *livePicker) {
			p.sessions = slices.Clone(p.sessions)
			p.sessions[0].Asleep = true
			p.sessionRestorer = acts
			p.rebuildSessionList()
			p.moveSessionCursor("alpha")
			p.press(keyZ)
			test(p, acts)
		})
	}
	for _, key := range []tea.KeyPressMsg{keyZ, keyK} {
		t.Run(key.String()+" says it is", func(t *testing.T) {
			waking(t, func(p *livePicker, acts *slowActs) {
				p.press(keyDown, keyUp, key)
				if !p.says("auth notes is being woken.") || p.says(flashWarningGlyph) || p.modal != modalNone || !slices.Equal(acts.begun(), []string{"wake alpha"}) {
					t.Errorf("modal %v, begun %q:\n%s", p.modal, acts.begun(), strings.Join(screen(p.Model), "\n"))
				}
			})
		})
	}
	t.Run("enter opens it", func(t *testing.T) {
		waking(t, func(p *livePicker, acts *slowActs) {
			p.press(keyEnter)
			if p.wait(time.Second); p.Selected() != "alpha" || !slices.Equal(acts.begun(), []string{"wake alpha", "open alpha"}) {
				t.Errorf("begun %q, it picked %q; want alpha opened", acts.begun(), p.Selected())
			}
		})
	})
	t.Run("a rename waits for it", func(t *testing.T) {
		waking(t, func(p *livePicker, acts *slowActs) {
			p.press(press('r'), press('1'), keyEnter)
			if p.wait(6 * time.Second); !slices.Equal(acts.done(), []string{"wake alpha", "label alpha auth notes1"}) {
				t.Errorf("done %q, want the wake, then the rename", acts.done())
			}
		})
	})
	t.Run("a picker that quits waits for it, and says so", func(t *testing.T) {
		waking(t, func(p *livePicker, acts *slowActs) {
			p.press(press('q'))
			var says strings.Builder
			if told, _ := p.SeeThrough(&says); len(told) != 0 || !slices.Equal(acts.done(), []string{"wake alpha"}) || says.String() != "Waiting for auth notes to be woken…\n" {
				t.Errorf("done %q, having to tell of %v, saying %q", acts.done(), told, says.String())
			}
		})
	})
}

// A snooze is over in a moment with the highlight still on its session, so a z held down
// would snooze and wake by turns.
func TestAZAfterOneThatActed(t *testing.T) {
	// began is what was begun by the keys pressed, the rows being read again as each ends.
	stage := func(t *testing.T) (press func(after time.Duration, keys ...tea.KeyPressMsg), began func() []string) {
		snoozer, restorer := &snoozerStub{}, &restorerStub{}
		m := snoozePicker(t, snoozeRows, snoozer, "bravo-d4e5f6")
		at := testNow
		lister := m.sessionLister.(*rowActionLister)
		m.now, m.sessionRestorer = func() time.Time { return at }, restorer
		restorer.woke = func(string) { lister.sessions = snoozeRows }
		var all []string
		press = func(after time.Duration, keys ...tea.KeyPressMsg) {
			at = at.Add(after)
			for _, key := range keys {
				m, _ = pressKeys(m, key)
				for _, a := range m.acts {
					<-a.ended
					all = append(all, map[fate]string{sleeps: "snooze ", wakes: "wake ", dies: "kill "}[a.fate]+a.session.Name[:5])
					m = deliver(t, m, sessionActedMsg{act: a, listing: m.readListing()})
				}
			}
		}
		return press, func() []string { return all }
	}
	t.Run("does nothing however long it is held, and once let go of for 600 ms acts again", func(t *testing.T) {
		press, began := stage(t)
		press(0, keyZ)
		for range 20 {
			press(599*time.Millisecond, keyZ)
		}
		if got := began(); !slices.Equal(got, []string{"snooze bravo"}) {
			t.Fatalf("held down it did %q, want one snooze", got)
		}
		press(600*time.Millisecond, keyZ, keyZ)
		press(599*time.Millisecond, keyZ)
		press(600*time.Millisecond, keyZ)
		if got := began(); !slices.Equal(got, []string{"snooze bravo", "wake bravo", "snooze bravo"}) {
			t.Errorf("let go of between, it did %q, want a wake, then a snooze", got)
		}
	})
	t.Run("but an arrow between them is the user choosing", func(t *testing.T) {
		press, began := stage(t)
		press(0, keyZ, keyDown, keyZ)
		if got := began(); !slices.Equal(got, []string{"snooze bravo", "snooze charl"}) {
			t.Errorf("z ↓ z did %q", got)
		}
	})
	t.Run("and k's rest is none of z's, nor z's of k's", func(t *testing.T) {
		press, began := stage(t)
		press(0, keyZ, keyK, keyZ)
		if got := began(); !slices.Equal(got, []string{"snooze bravo", "kill bravo"}) {
			t.Errorf("z k z did %q, want the kill, and the last z left out", got)
		}
	})
}

// z is for the session as the user saw it as they reached for the key.
func TestZIsForTheSessionAsTheUserSawIt(t *testing.T) {
	flipped := func(rows []Session) []Session {
		rows = slices.Clone(rows)
		for i := range rows {
			rows[i].Asleep = !rows[i].Asleep
		}
		return rows
	}
	for name, tt := range map[string]struct {
		on     string
		picked []string
		does   map[bool]int // things begun, by whether a moment has gone by
	}{
		"seen asleep, running by now":              {on: "charlie", does: map[bool]int{false: 0, true: 1}},
		"seen running, asleep by now":              {on: "alpha", does: map[bool]int{false: 0, true: 1}},
		"the one picked, seen asleep, running":     {on: "alpha", picked: []string{"charlie"}, does: map[bool]int{false: 0, true: 1}},
		"several picked, seen running, all asleep": {on: "alpha", picked: []string{"alpha", "bravo"}, does: map[bool]int{false: 0, true: 2}},
	} {
		for _, late := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				m := pickPicker(t, &snoozerStub{}, &killerStub{}, tt.on, tt.picked...)
				if tt.picked == nil {
					m.multiSelectMode = false
				}
				m.sessionRestorer = &restorerStub{}
				now := testNow
				m.now = func() time.Time { return now }
				m = deliver(t, stood(m), SessionsMsg{Sessions: flipped(pickedRows)})
				if now = now.Add(moveSettle - 1); late {
					now = now.Add(1)
				}
				if m, _ = pressKeys(m, keyZ); len(m.acts) != tt.does[late] || m.modal != modalNone {
					t.Errorf("a moment gone by %v, %d things are begun under modal %v, want %d", late, len(m.acts), m.modal, tt.does[late])
				}
			})
		}
	}
}

// In a pick z is for those that run, and only where none does wakes them all.
func TestWakingThosePicked(t *testing.T) {
	rows := append(slices.Clone(pickedRows), Session{Name: "foxtrot", Asleep: true}, Session{Name: "golf", Asleep: true})
	stage := func(t *testing.T, picked ...string) (Model, *restorerStub) {
		m, _ := killPicker(t, prefs.ModeMostRecent, rows, &snoozerStub{}, "golf")
		WithInitialMultiSelect(picked)(&m)
		return m, m.sessionRestorer.(*restorerStub)
	}
	for name, picked := range map[string][]string{"one": {"charlie"}, "several": {"charlie", "foxtrot", "golf"}} {
		t.Run(name+", asleep, at once, the highlight left, and no other by a second z", func(t *testing.T) {
			m, restorer := stage(t, picked...)
			m, _ = pressKeys(m, keyZ, keyZ)
			if got := restorer.woken(m); !slices.Equal(got, picked) || m.modal != modalNone || m.MultiSelectActive() || selectedSessionName(t, m) != "golf" {
				t.Errorf("woke %q under modal %v, still picking %v, the cursor on %q; want %q", got, m.modal, m.MultiSelectActive(), selectedSessionName(t, m), picked)
			}
		})
	}
	t.Run("any running, those alone are asked of", func(t *testing.T) {
		m, restorer := stage(t, "alpha", "charlie", "foxtrot")
		m, _ = pressKeys(m, keyZ)
		if got := asked(t, m); m.modal != modalSnoozeSeveral || !slices.Equal(got, []string{"alpha"}) || len(restorer.woken(m)) != 0 {
			t.Errorf("under modal %v it asks of %q, having woken %q", m.modal, got, restorer.woken(m))
		}
	})
	t.Run("each on its way back already, it says none is left", func(t *testing.T) {
		m, _ := stage(t, "charlie", "foxtrot")
		for _, name := range []string{"charlie", "foxtrot"} {
			m.acts = append(m.acts, actOf(Session{Name: name}, "waking", "woken", wakes, nil))
		}
		if m, _ = pressKeys(m, keyZ); len(m.acts) != 2 || m.flashText != "Nothing picked is left to wake." || !m.MultiSelectActive() {
			t.Errorf("%d things are under way, saying %q", len(m.acts), m.flashText)
		}
	})
	for name, tt := range map[string]struct {
		picked []string
		want   string
	}{
		"several asleep":      {[]string{"charlie", "foxtrot"}, "z wake 2"},
		"some asleep, one up": {[]string{"alpha", "charlie", "foxtrot"}, "z snooze 1"},
	} {
		t.Run("the footer says what it does to "+name, func(t *testing.T) {
			m, _ := stage(t, tt.picked...)
			if got, _ := splitFooterRow(footerRowVisible(t, sessionsFooterOf(m))); !strings.Contains(got, tt.want+" · ") {
				t.Errorf("it names %q, want %q", got, tt.want)
			}
		})
	}
}

// A tap on z over the whole screen is for the session as it was when the finger came down,
// however long that takes to lift, and a second tap undoes nothing.
func TestATapOnZOverTheWholeScreen(t *testing.T) {
	m, _, now := previewedList(t, 73, 36, false)
	snoozer, restorer := &snoozerStub{}, &restorerStub{}
	m.sessionSnoozer, m.sessionRestorer = snoozer, restorer
	m = openPreviewOn(t, m)
	x := footerColumn(m, "snooze")
	asleep := slices.Clone(m.sessions)
	asleep[0].Asleep = true
	down, up := tea.MouseClickMsg{X: x, Y: 35, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x, Y: 35, Button: tea.MouseLeft}

	held, _ := pointerUpdate(t, m, down)
	held = asModel(t, dropCmd(held.Update(SessionsMsg{Sessions: asleep})))
	*now = now.Add(time.Second)
	if held, _ = pointerUpdate(t, held, up); len(held.acts) != 0 {
		t.Errorf("held as its session fell asleep, the tap began %d things", len(held.acts))
	}

	m, _ = tapAtColumn(t, m, x, 35)
	if !slices.Equal(snoozer.snoozed(m), []string{"alpha"}) {
		t.Fatalf("the tap snoozed %q, want alpha", snoozer.snoozed(m))
	}
	m = asModel(t, dropCmd(m.Update(sessionActedMsg{act: m.acts[0], listing: SessionsMsg{Sessions: asleep}})))
	*now = now.Add(pressSettle - 1)
	if m, _ = tapAtColumn(t, m, x, 35); len(m.acts) != 0 {
		t.Error("a second tap undid the first")
	}
	*now = now.Add(pressSettle)
	if m, _ = tapAtColumn(t, m, x, 35); !slices.Equal(restorer.woken(m), []string{"alpha"}) {
		t.Errorf("a moment on, the tap woke %q, want alpha", restorer.woken(m))
	}
}
