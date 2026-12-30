package tui

import (
	"errors"
	"image/color"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// slowActs does to a session what it is asked, each taking as long as takes has it
// take, or else a second.
type slowActs struct {
	takes map[string]time.Duration
	err   error

	mu       sync.Mutex
	hasBegun []string
	hasEnded []string
}

func (a *slowActs) begun() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.hasBegun)
}

func (a *slowActs) done() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.hasEnded)
}

func (a *slowActs) do(what string) error {
	a.mu.Lock()
	a.hasBegun = append(a.hasBegun, what)
	a.mu.Unlock()
	takes, said := a.takes[what]
	if !said {
		takes = time.Second
	}
	time.Sleep(takes)
	if a.err == nil {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.hasEnded = append(a.hasEnded, what)
	}
	return a.err
}

func (a *slowActs) KillSession(s Session, _ bool) error { return a.do("kill " + s.Name) }
func (a *slowActs) DeleteKilled(s Session) error        { return a.do("delete " + s.Name) }
func (a *slowActs) SetLabel(name, label string) error   { return a.do("label " + name + " " + label) }

// slowSnoozer is slowActs' snoozes, of sessions never at work.
type slowSnoozer struct {
	snoozerStub
	acts *slowActs
}

func (z *slowSnoozer) Snooze(s Session, _ bool) error { return z.acts.do("snooze " + s.Name) }

// ListSessions is alpha, bravo and charlie, but for those killed.
func (a *slowActs) ListSessions() ([]Session, error) {
	done := a.done()
	return slices.DeleteFunc(actedOn(), func(s Session) bool { return slices.Contains(done, "kill "+s.Name) }), nil
}

func actedOn() []Session {
	sessions := stepSessions("alpha", "bravo", "charlie")
	sessions[0].Label = "auth notes"
	return sessions
}

// acting runs test on a picker over three sessions, the cursor on alpha, that does
// what it is asked to them through acts.
func acting(t *testing.T, acts *slowActs, test func(p *livePicker)) {
	t.Helper()
	live(t, 120, actedOn(), func(p *livePicker) {
		p.sessionKiller, p.sessionLabeller, p.sessionLister = acts, acts, acts
		p.sessionSnoozer = &slowSnoozer{acts: acts}
		p.projectStore, p.projectsLoaded = &memoryProjects{}, true
		p.moveSessionCursor("alpha")
		test(p)
		p.wait(10 * time.Second) // What is under way, and what is said of it, is over.
	})
}

func TestKill_MovesTheCursorToTheNextSession(t *testing.T) {
	t.Run("at once, as a snooze does", func(t *testing.T) {
		acts := &slowActs{}
		acting(t, acts, func(p *livePicker) {
			p.press(press('k'))
			if got := selectedSessionName(t, p.Model); got != "bravo" || !slices.Equal(acts.begun(), []string{"kill alpha"}) || !p.says("auth notes") {
				t.Errorf("begun %q with the cursor on %q; want alpha being killed, listed still, and the cursor on bravo:\n%s", acts.begun(), got, strings.Join(screen(p.Model), "\n"))
			}
			p.wait(time.Second)
			if got := selectedSessionName(t, p.Model); got != "bravo" || slices.Contains(visibleSessionNames(p.Model), "alpha") {
				t.Errorf("the cursor is on %q once it has gone, want bravo still, and alpha listed no more:\n%s", got, strings.Join(screen(p.Model), "\n"))
			}
		})
	})
	t.Run("staying on the last, with none below", func(t *testing.T) {
		acting(t, &slowActs{}, func(p *livePicker) {
			p.press(keyUp, press('k'))
			if got := selectedSessionName(t, p.Model); got != "charlie" {
				t.Errorf("the cursor is on %q, want it kept rather than sent to the top", got)
			}
			p.wait(time.Second)
			if got := selectedSessionName(t, p.Model); got != "bravo" {
				t.Errorf("the cursor is on %q once charlie has gone, want the last left", got)
			}
		})
	})
}

// A second go at a session on its way out does nothing but say that it is.
func TestASessionOnItsWayOutIsSaidToBe(t *testing.T) {
	const killed, snoozed = "auth notes is being killed.", "auth notes is being snoozed."
	kills, snoozes := []tea.KeyPressMsg{press('k'), press('y'), keyUp}, []tea.KeyPressMsg{press('z'), keyUp}
	for name, tt := range map[string]struct {
		first []tea.KeyPressMsg
		again tea.KeyPressMsg
		says  string
	}{
		"killed, k again":         {kills, press('k'), killed},
		"killed, enter":           {kills, keyEnter, killed},
		"killed, z":               {kills, press('z'), killed},
		"killed, r":               {kills, press('r'), killed},
		"killed, enter in a pick": {append(kills, press('m')), keyEnter, killed},
		"killed, enter on several picked": {
			append(kills, keyDown, press('m'), keyUp, press('m')), keyEnter, killed,
		},
		"snoozed, z again":             {snoozes, press('z'), snoozed},
		"snoozed, enter":               {snoozes, keyEnter, snoozed},
		"snoozed then killed, k again": {append(snoozes, kills...), press('k'), killed},
		"snoozed then killed, enter":   {append(snoozes, kills...), keyEnter, killed},
	} {
		t.Run(name, func(t *testing.T) {
			acts := &slowActs{}
			acting(t, acts, func(p *livePicker) {
				p.press(tt.first...)
				begun := len(acts.begun())
				p.press(tt.again)
				if !p.says(tt.says) || p.says(flashWarningGlyph) {
					t.Errorf("it doesn't say %q, warning of nothing:\n%s", tt.says, strings.Join(screen(p.Model), "\n"))
				}
				if p.modal != modalNone || p.Selected() != "" || len(acts.begun()) != begun || selectedSessionName(t, p.Model) != "alpha" {
					t.Errorf("modal %v, selected %q, begun %q, the cursor on %q; want nothing done", p.modal, p.Selected(), acts.begun(), selectedSessionName(t, p.Model))
				}
			})
		})
	}
}

// Once it is over, that its session is on its way out isn't so, and hides why it failed.
func TestThatASessionIsOnItsWayOutIsSaidOnlyWhileItIs(t *testing.T) {
	const killing = "auth notes is being killed."
	for name, why := range map[string]error{"killed": nil, "not killed": errDisk} {
		t.Run(name, func(t *testing.T) {
			acting(t, &slowActs{err: why}, func(p *livePicker) {
				p.press(press('k'), press('y'), keyUp, press('k'))
				if !p.says(killing) {
					t.Fatalf("it doesn't say %q:\n%s", killing, strings.Join(screen(p.Model), "\n"))
				}
				p.wait(time.Second)
				if p.says(killing) || why != nil && !p.says(why.Error()) {
					t.Errorf("once it is over it draws:\n%s\nwant only why it failed, if it did", strings.Join(screen(p.Model), "\n"))
				}
			})
		})
	}
}

// What is asked of one session is done in the order it was asked for, and holds up
// nothing asked of another.
func TestWhatIsDoneToASessionWaitsForWhatWasAskedOfItBefore(t *testing.T) {
	rename := func(r rune) []tea.KeyPressMsg { return []tea.KeyPressMsg{press('r'), press(r), keyEnter} }
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		done []string
	}{
		"two renames": {append(rename('1'), rename('2')...), []string{"label alpha auth notes1", "label alpha auth notes2"}},
		"a third thing": {
			append(append(rename('1'), rename('2')...), press('k'), press('y')),
			[]string{"label alpha auth notes1", "label alpha auth notes2", "kill alpha"},
		},
		"a rename, then a kill": {append(rename('1'), press('k'), press('y')), []string{"label alpha auth notes1", "kill alpha"}},
		"a snooze, then a kill": {[]tea.KeyPressMsg{press('z'), keyUp, press('k'), press('y')}, []string{"snooze alpha", "kill alpha"}},
		"a rename, then a kill of another": {
			append(rename('1'), keyDown, press('k'), press('y')), []string{"kill bravo", "label alpha auth notes1"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			acts := &slowActs{takes: map[string]time.Duration{"label alpha auth notes1": 2 * time.Second, "label alpha auth notes2": 2 * time.Second, "snooze alpha": 2 * time.Second}}
			acting(t, acts, func(p *livePicker) {
				p.press(tt.keys...)
				p.wait(5 * time.Second)
				if !slices.Equal(acts.done(), tt.done) {
					t.Errorf("done %q, want %q", acts.done(), tt.done)
				}
			})
		})
	}
}

// saves has a save of the projects under way until stored returns.
func (p *livePicker) saves(stored func()) {
	unchanged := func(c project.Catalog, _ func(string) string) project.Catalog { return c }
	p.run(p.saveProjects(saving("api's group"), unchanged, func() error { stored(); return nil }))
}

func TestAKillWaitsForNoSaveOfTheProjects(t *testing.T) {
	acts := &slowActs{}
	acting(t, acts, func(p *livePicker) {
		held := make(chan struct{})
		p.saves(func() { <-held })
		p.press(press('k'), press('y'))
		if !slices.Equal(acts.begun(), []string{"kill alpha"}) {
			t.Errorf("begun %q with the projects' lock held, want the kill", acts.begun())
		}
		close(held)
		p.wait(2 * time.Second)
	})
}

// Why a row's action failed is told as any failure is: until it has been read, in
// this picker or, once that has closed, by whoever sees it through.
func TestAnActThatFailedIsToldUntilItIsRead(t *testing.T) {
	refused := errors.New("session alpha is not answering; the kill may still land")
	t.Run("one the picker saw end", func(t *testing.T) {
		acting(t, &slowActs{err: refused}, func(p *livePicker) {
			p.press(press('k'), press('y'))
			p.wait(time.Second)
			if p.press(keyDown, keyEsc); !p.says(refused.Error()) {
				t.Errorf("a key and the first esc took it down unread:\n%s", strings.Join(screen(p.Model), "\n"))
			}
			if told, _ := p.SeeThrough(io.Discard); len(told) != 1 {
				t.Errorf("%v are left to tell, want it alone", told)
			}
		})
	})
	t.Run("one it closed before", func(t *testing.T) {
		acting(t, &slowActs{err: refused}, func(p *livePicker) {
			p.press(press('k'), press('y'))
			if told, _ := p.SeeThrough(io.Discard); len(told) != 1 || !errors.Is(told[0], refused) {
				t.Errorf("told %v, want %v", told, refused)
			}
		})
	})
}

// Portal attaches a session itself, and lives on, so what is being done to the others
// isn't waited for, but for as long as is left of the wait, once it is to go.
func TestAPickerClosedOnAPickLeavesWhatItDoesToOthers(t *testing.T) {
	const wait = 6 * time.Second
	for name, tt := range map[string]struct {
		saveTakes, killTakes time.Duration
		meanwhile            time.Duration
		waited, rest         time.Duration
		given                bool // whether the kill was given up on
	}{
		"with no save":                 {killTakes: 4 * time.Second, rest: 4 * time.Second},
		"over by the time it is asked": {killTakes: 4 * time.Second, meanwhile: time.Minute},
		"after a save that took a while": {
			saveTakes: 4 * time.Second, killTakes: 20 * time.Second, waited: 4 * time.Second, rest: 2 * time.Second, given: true,
		},
		"after one that took nearly all of the wait": {
			saveTakes: 5500 * time.Millisecond, killTakes: 20 * time.Second, waited: 5500 * time.Millisecond, rest: 500 * time.Millisecond, given: true,
		},
		"one that never ends": {killTakes: time.Hour, meanwhile: time.Minute, rest: wait, given: true},
	} {
		t.Run(name, func(t *testing.T) {
			acts := &slowActs{takes: map[string]time.Duration{"kill alpha": tt.killTakes}}
			acting(t, acts, func(p *livePicker) {
				if tt.saveTakes > 0 {
					p.saves(func() { time.Sleep(tt.saveTakes) })
				}
				p.press(press('k'), press('y'), keyEnter)
				if p.Selected() != "bravo" {
					t.Fatalf("picked %q, want bravo", p.Selected())
				}
				began := time.Now()
				told, rest := p.SeeThrough(io.Discard)
				if waited := time.Since(began).Round(10 * time.Millisecond); waited != tt.waited || len(told) != 0 {
					t.Errorf("waited %v, told %v; want %v and nothing", waited, told, tt.waited)
				}
				time.Sleep(tt.meanwhile)
				began = time.Now()
				told = rest.SeeThrough(io.Discard)
				if waited := time.Since(began).Round(10 * time.Millisecond); waited != tt.rest || (len(told) != 0) != tt.given {
					t.Errorf("then waited %v, told %v; want %v, given up on %v", waited, told, tt.rest, tt.given)
				}
				time.Sleep(time.Hour)
			})
		})
	}
}

// What the user asked to open and couldn't be is told as any failure is.
func TestAnOpenThatFailedIsToldUntilItIsRead(t *testing.T) {
	const stillAsleep, notAnswering = "Couldn't bring back auth notes: refused. It's still asleep.", "session auth notes is not answering; nothing was opened"
	for name, tt := range map[string]struct {
		stage func(p *livePicker)
		why   string
	}{
		"one that couldn't be brought back": {func(p *livePicker) {
			p.sessions = slices.Clone(p.sessions)
			p.sessions[0].Asleep = true
			p.sessionRestorer = &restorerStub{err: errors.New(stillAsleep)}
		}, stillAsleep},
		"one listed as not answering": {func(p *livePicker) {
			p.sessions = slices.Clone(p.sessions)
			p.sessions[0].NotAnswering = true
		}, notAnswering},
		"one not answering when read again": {func(p *livePicker) {
			p.sessions = slices.Clone(p.sessions)
			p.sessions[0].NotAnswering = true
			p.sessionReader = &sessionReaderStub{err: errDisk}
		}, notAnswering},
	} {
		t.Run(name, func(t *testing.T) {
			acting(t, &slowActs{}, func(p *livePicker) {
				tt.stage(p)
				p.sessionLister = &rowActionLister{sessions: p.sessions}
				p.press(keyEnter)
				p.press(keyDown, keyUp, keyEsc)
				if !p.says(tt.why) || p.Selected() != "" {
					t.Errorf("it opened %q, and a key and the first esc on it leave:\n%s", p.Selected(), strings.Join(screen(p.Model), "\n"))
				}
				if _, cmd := pressKeys(p.Model, keyEsc); !quits(cmd) {
					t.Error("a second esc doesn't quit")
				}
				p.wait(flashAutoClearDuration)
				if p.says(tt.why) {
					t.Errorf("read and answered, it is up still:\n%s", strings.Join(screen(p.Model), "\n"))
				}
			})
		})
	}

	t.Run("one that failed again once its picker had closed, once", func(t *testing.T) {
		m := NewModelWithSessions(actedOn())
		WithFailures([]error{errors.New(notAnswering), errDisk, errors.New(notAnswering)})(&m)
		if told, _ := m.SeeThrough(io.Discard); len(told) != 2 || told[0].Error() != errDisk.Error() || told[1].Error() != notAnswering {
			t.Errorf("the next is to tell of %v, want each once, the last to fail last", told)
		}
	})

	t.Run("one tried again and failed again, once, from then", func(t *testing.T) {
		acting(t, &slowActs{}, func(p *livePicker) {
			p.sessions = slices.Clone(p.sessions)
			p.sessions[0].NotAnswering = true
			p.press(keyEnter)
			p.wait(2 * time.Second)
			p.press(keyEnter)
			p.wait(2 * time.Second)
			p.press(keyDown)
			if told, _ := p.SeeThrough(io.Discard); !p.says(notAnswering) || len(told) != 1 {
				t.Errorf("2s on, %v are left to tell; want it once, and up still:\n%s", told, strings.Join(screen(p.Model), "\n"))
			}
			if p.wait(time.Second); p.says(notAnswering) {
				t.Errorf("read and answered, it is up still:\n%s", strings.Join(screen(p.Model), "\n"))
			}
		})
	})
}

// Nothing that reaches a picker on its way out changes where it goes, but for the colour
// it is to give the terminal back.
func TestAPickerOnItsWayOutTakesNothingMoreIn(t *testing.T) {
	for how, tt := range map[string]struct {
		key   tea.KeyPressMsg
		picks string
	}{"picked": {keyEnter, "alpha"}, "quit": {press('q'), ""}} {
		for what, too := range map[string]func(t *testing.T, m Model) Model{
			"a key": func(_ *testing.T, m Model) Model { m, _ = pressKeys(m, keyDown, keyEnter); return m },
			"a tap": func(t *testing.T, m Model) Model {
				m, _ = tapAt(t, m, slices.IndexFunc(screen(m), func(row string) bool { return strings.Contains(row, "bravo") }))
				return m
			},
			"an open read since": func(t *testing.T, m Model) Model {
				return deliver(t, m, openReadMsg{gen: m.opening.gen, name: "bravo", session: Session{Name: "bravo"}, found: true})
			},
			"a session made since": func(t *testing.T, m Model) Model {
				return deliver(t, m, SessionCreatedMsg{SessionName: "bravo", start: m.newSession.start.gen})
			},
		} {
			t.Run(how+", then "+what, func(t *testing.T) {
				m := listModel(t, prefs.ModeMostRecent, 120, 30, stepSessions("alpha", "bravo"), project.Catalog{})
				m.moveSessionCursor("alpha")
				waits, _ := m.beginOpen("bravo", nil)
				if quit, cmd := pressKeys(waits.(Model), tt.key); !quits(cmd) || too(t, quit).Selected() != tt.picks {
					t.Errorf("quit %v, it goes to %q, want %q", quits(cmd), too(t, quit).Selected(), tt.picks)
				}
			})
		}
	}
	m, _ := pressKeys(listModel(t, prefs.ModeMostRecent, 120, 30, stepSessions("alpha"), project.Catalog{}), press('q'))
	if answered := deliver(t, m, tea.BackgroundColorMsg{Color: color.White}); answered.originalBg == "" {
		t.Error("the terminal's own colour, told as the picker went, was not taken in")
	}
}

// leftFor closes p on bravo, with first asked of alpha, and is the picker after, on the
// same sessions, once meanwhile has gone by.
func (p *livePicker) leftFor(acts *slowActs, meanwhile time.Duration, first ...tea.KeyPressMsg) *livePicker {
	p.t.Helper()
	p.press(first...)
	p.moveSessionCursor("bravo")
	p.press(keyEnter)
	failed, rest := p.SeeThrough(io.Discard)
	if p.Selected() != "bravo" || len(failed) != 0 {
		p.t.Fatalf("picked %q, told %v; want bravo picked and nothing told", p.Selected(), failed)
	}
	time.Sleep(meanwhile)
	m := Build(Deps{Lister: acts, Killer: acts, Labeller: acts, Snoozer: &slowSnoozer{acts: acts}, History: p.history, InitialMode: prefs.ModeMostRecent, Failures: failed, Unfinished: rest})
	next := &livePicker{t: p.t, Model: resizedTo(p.t, m, 120, 30), history: p.history, msgs: make(chan tea.Msg, 100)}
	next.run(next.Init())
	next.wait(time.Millisecond)
	next.moveSessionCursor("alpha")
	return next
}

// What a picker left under way for a session is the next one's too: it refuses what it
// would there, has what is asked next wait for it, and tells how it ended.
func TestTheNextPickerHasWhatTheLastLeftUnderWay(t *testing.T) {
	kill, snooze := []tea.KeyPressMsg{press('k'), press('y')}, []tea.KeyPressMsg{press('z')}
	t.Run("a session being killed is opened, snoozed, renamed and killed no more", func(t *testing.T) {
		acts := &slowActs{takes: map[string]time.Duration{"kill alpha": 20 * time.Second}}
		acting(t, acts, func(p *livePicker) {
			next := p.leftFor(acts, time.Second, kill...)
			for _, key := range []tea.KeyPressMsg{keyEnter, press('z'), press('r'), press('k')} {
				next.press(key)
				if !next.says("auth notes is being killed.") || next.Selected() != "" || next.modal != modalNone || len(acts.begun()) != 1 {
					t.Errorf("%s picked %q and opened modal %v, %q begun; want only that it is being killed:\n%s", key, next.Selected(), next.modal, acts.begun(), strings.Join(screen(next.Model), "\n"))
				}
				next.wait(flashAutoClearDuration)
			}
			if next.wait(20 * time.Second); next.says("auth notes") || len(next.acts) != 0 {
				t.Errorf("killed, it is listed still:\n%s", strings.Join(screen(next.Model), "\n"))
			}
		})
	})
	t.Run("one snoozed is said to be", func(t *testing.T) {
		acts := &slowActs{takes: map[string]time.Duration{"snooze alpha": 3 * time.Second}}
		acting(t, acts, func(p *livePicker) {
			next := p.leftFor(acts, time.Second, snooze...)
			if next.wait(3 * time.Second); !next.says("Snoozed auth notes.") {
				t.Errorf("it doesn't say so:\n%s", strings.Join(screen(next.Model), "\n"))
			}
			next.wait(5 * time.Second)
		})
	})
	t.Run("one asleep before it opened has no more said of it", func(t *testing.T) {
		acts := &slowActs{takes: map[string]time.Duration{"snooze alpha": time.Second}}
		acting(t, acts, func(p *livePicker) {
			next := p.leftFor(acts, 5*time.Second, snooze...)
			if next.wait(time.Second); next.says("Snoozed") || len(next.acts) != 0 {
				t.Errorf("it is news still:\n%s", strings.Join(screen(next.Model), "\n"))
			}
		})
	})
	t.Run("what is asked of it next waits its turn", func(t *testing.T) {
		acts := &slowActs{takes: map[string]time.Duration{"label alpha auth notes1": 5 * time.Second}}
		acting(t, acts, func(p *livePicker) {
			next := p.leftFor(acts, time.Second, press('r'), press('1'), keyEnter)
			next.press(kill...)
			next.wait(10 * time.Second)
			if want := []string{"label alpha auth notes1", "kill alpha"}; !slices.Equal(acts.done(), want) {
				t.Errorf("done %q, want %q", acts.done(), want)
			}
		})
	})
	t.Run("why it failed is told, once", func(t *testing.T) {
		for name, meanwhile := range map[string]time.Duration{"since": 100 * time.Millisecond, "before it opened": 5 * time.Second} {
			t.Run(name, func(t *testing.T) {
				acts := &slowActs{err: errDisk}
				acting(t, acts, func(p *livePicker) {
					next := p.leftFor(acts, meanwhile, kill...)
					next.wait(2 * time.Second)
					if told, _ := next.SeeThrough(io.Discard); !next.says(errDisk.Error()) || len(told) != 1 || len(next.acts) != 0 {
						t.Errorf("%v are left to tell; want it, on screen:\n%s", told, strings.Join(screen(next.Model), "\n"))
					}
				})
			})
		}
	})
	t.Run("a session killed from inside it is not asked about again", func(t *testing.T) {
		acts := &slowActs{}
		acting(t, acts, func(p *livePicker) {
			p.press(kill...)
			p.sessionKiller, p.sessionAsk = acts, SessionAsk{Session: "alpha", Kill: true}
			p.send(SessionsMsg{Sessions: actedOn()})
			if p.modal != modalNone || !p.says("auth notes is being killed.") {
				t.Errorf("it opened modal %v:\n%s", p.modal, strings.Join(screen(p.Model), "\n"))
			}
		})
	})
}

// The same thing failing in the same words is one failure, and another called the same
// is not.
func TestFailuresAreToldApartByWhatFailed(t *testing.T) {
	alike := []Session{{Name: "s1", Label: "api"}, {Name: "s2", Label: "api"}}
	refused := errors.New("session api is not answering; the kill may still land")
	synctest.Test(t, func(t *testing.T) {
		m := NewModelWithSessions(alike)
		var held []*underWay
		for _, s := range []Session{alike[0], alike[1], alike[0]} {
			failed := actOf(s, "killing", "killed", dies, nil)
			failed.begin(nil, func() error { return refused })
			stuck := actOf(s, "renaming", "renamed", stays, nil)
			stuck.begin(nil, func() error { time.Sleep(time.Hour); return nil })
			held = append(held, &failed.underWay, &stuck.underWay)
			m.acts = append(m.acts, failed, stuck)
		}
		for _, folder := range []string{"/code/api", "/work/api", "/code/api"} {
			save := &underWay{act: savingOf(project.Project{Name: "api", Path: folder}, "group")}
			save.begin(nil, func() error { return errDisk })
			m.saves = append(m.saves, save)
		}
		told, _ := m.SeeThrough(io.Discard)
		counts := map[string]int{}
		for _, err := range told {
			counts[err.Error()]++
		}
		want := map[string]int{errDisk.Error(): 2, refused.Error(): 2, "Portal stopped waiting for api to be renamed, and doesn't know whether it was.": 2}
		if !maps.Equal(counts, want) {
			t.Errorf("told %v, want each of two sessions and two projects called the same once: %v", counts, want)
		}
		for _, u := range held {
			<-u.ended
		}
	})
}

func TestAFatalLeavesNoThemesOpen(t *testing.T) {
	m := pressSession(t, themeGuardModel(t, sessionsGuardModel(t)), press('t'))
	if m.modal != modalThemes {
		t.Fatal("fixture: t opened no themes")
	}
	m.createFatal = func(err error) error { return err }
	m = deliver(t, m, sessionCreateErrMsg{Err: errors.New("zmx speaks another protocol")})
	if view := drawn(m); m.modal != modalNone || !strings.Contains(view, "zmx speaks another protocol") {
		t.Errorf("%v is open over the error frame:\n%s", m.modal, view)
	}
	if _, cmd := pressKeys(m, press('q')); !quits(cmd) {
		t.Error("q on the error frame doesn't quit")
	}
}
