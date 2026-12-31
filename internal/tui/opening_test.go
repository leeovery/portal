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

// slowRestorer brings back what it is asked to only after a while.
type slowRestorer struct {
	takes time.Duration
	err   error
	// running has it find each session running already, made by another.
	running               bool
	done, unopened, woken []string
}

func (r *slowRestorer) BringBack(s Session) (bool, error) {
	time.Sleep(r.takes)
	r.done = append(r.done, s.Name)
	return r.err == nil && !r.running, r.err
}

func (r *slowRestorer) Unopened(s Session) { r.unopened = append(r.unopened, s.Name) }

func (r *slowRestorer) Wake(s Session) error {
	time.Sleep(r.takes)
	r.woken = append(r.woken, s.Name)
	return r.err
}

// slowReader finds each session answering, after a while.
type slowReader struct{ takes time.Duration }

func (r *slowReader) ReadSession(name string) (Session, bool, error) {
	time.Sleep(r.takes)
	return Session{Name: name}, true, nil
}

// opensSlowly runs test on a picker over three sessions, alpha asleep and under
// the cursor, that takes a second to come back.
func opensSlowly(t *testing.T, w int, err error, test func(p *livePicker, restorer *slowRestorer)) {
	sessions := stepSessions("alpha", "bravo", "charlie")
	sessions[0].Label, sessions[0].Asleep = "reading notes", true
	live(t, w, sessions, func(p *livePicker) {
		restorer := &slowRestorer{takes: time.Second, err: err}
		p.sessionRestorer = restorer
		p.moveSessionCursor("alpha")
		test(p, restorer)
	})
}

const openingAlpha = "Opening reading notes…"

func (p *livePicker) says(text string) bool {
	return strings.Contains(strings.Join(screen(p.Model), "\n"), text)
}

func TestOpening_SaysSoOnceItHasTakenAWhile(t *testing.T) {
	for name, width := range map[string]int{"on the list": 120, "over the whole screen": 73} {
		t.Run(name, func(t *testing.T) {
			opensSlowly(t, width, nil, func(p *livePicker, _ *slowRestorer) {
				if width < besideWidth {
					p.press(keySpaceMsg())
				}
				p.press(keyEnter)
				p.wait(openingSaidAfter - 2*time.Millisecond)
				if p.says(openingAlpha) {
					t.Error("it says so at once")
				}
				p.wait(2 * time.Millisecond)
				if !p.says(openingAlpha) || !p.says("esc cancel") {
					t.Errorf("after %s it doesn't say so, and what drops it:\n%s", openingSaidAfter, strings.Join(screen(p.Model), "\n"))
				}
				if rows := screen(p.Model); len(rows) != 30 {
					t.Errorf("the page is %d rows, want its 30", len(rows))
				}
				p.wait(time.Second)
				if p.Selected() != "alpha" {
					t.Errorf("once back, it opened %q, want alpha", p.Selected())
				}
			})
		})
	}
}

// The last row has none below for a snooze to go on to, so the highlight, and with it
// the user, stays.
func TestOpening_IsDroppedAsItsSessionIsSnoozed(t *testing.T) {
	silent := []Session{{Name: "alpha", NotAnswering: true}}
	stage := func(t *testing.T, test func(p *livePicker)) {
		t.Helper()
		live(t, 120, silent, func(p *livePicker) {
			acts := &slowActs{takes: map[string]time.Duration{"snooze alpha": 3 * time.Second}}
			p.sessionLister, p.sessionSnoozer = &rowActionLister{sessions: silent}, &slowSnoozer{acts: acts}
			p.sessionReader = &slowReader{takes: time.Second}
			test(p)
			p.wait(10 * time.Second)
		})
	}
	t.Run("on the only row", func(t *testing.T) {
		stage(t, func(p *livePicker) {
			p.press(keyEnter)
			p.wait(openingSaidAfter)
			if p.press(press('z')); p.says("Opening") {
				t.Errorf("it is said to be opening still:\n%s", strings.Join(screen(p.Model), "\n"))
			}
			if p.wait(2 * time.Second); p.Selected() != "" {
				t.Errorf("read to answer, %q was opened as it is snoozed", p.Selected())
			}
		})
	})
	t.Run("asked again as it lands", func(t *testing.T) {
		stage(t, func(p *livePicker) {
			p.press(press('z'))
			p.Model, _ = p.beginOpen("alpha", nil)
			if p.send(openReadMsg{gen: p.opening.gen, name: "alpha", session: Session{Name: "alpha"}, found: true}); p.Selected() != "" {
				t.Errorf("%q was opened, on its way asleep", p.Selected())
			}
		})
	})
}

func TestOpening_NamesASessionThatHasNoRowAnyMore(t *testing.T) {
	opensSlowly(t, 120, nil, func(p *livePicker, _ *slowRestorer) {
		p.press(keyEnter)
		p.wait(openingSaidAfter)
		p.send(SessionsMsg{Sessions: without(p.sessions, "alpha")})
		if !p.says("Opening alpha…") {
			t.Errorf("its row gone, it is opened as:\n%s", strings.Join(screen(p.Model), "\n"))
		}
		p.wait(5 * time.Second) // It is back, and nothing ticks.
	})
}

// By the time a session is back its user may be on another: they asked for the
// open of the one they were on.
func TestOpening_IsDroppedOnceTheUserMovesOn(t *testing.T) {
	for name, tt := range map[string]struct {
		width int
		keys  []tea.KeyPressMsg
	}{
		"to another row":                    {120, []tea.KeyPressMsg{keyDown}},
		"to another and back":               {120, []tea.KeyPressMsg{keyDown, keyUp}},
		"to another previewed":              {73, []tea.KeyPressMsg{keyDown}},
		"to the list, out of the preview":   {73, []tea.KeyPressMsg{keySpaceMsg()}},
		"to the help, and back":             {120, []tea.KeyPressMsg{keyRune('?'), keyEsc}},
		"to a card, and back":               {120, []tea.KeyPressMsg{keyRune('n'), keyEsc}},
		"to a filter that keeps the cursor": {120, []tea.KeyPressMsg{keySlash, keyRune('r')}},
		"to a pick":                         {120, []tea.KeyPressMsg{keyRune('m')}},
		"to a pick, and back":               {120, []tea.KeyPressMsg{keyRune('m'), keyEsc}},
	} {
		for _, failing := range []error{nil, errors.New("Couldn't bring back reading notes")} {
			t.Run(name, func(t *testing.T) {
				opensSlowly(t, tt.width, failing, func(p *livePicker, restorer *slowRestorer) {
					if tt.width < besideWidth {
						p.press(keySpaceMsg())
					}
					p.press(keyEnter)
					p.press(tt.keys...)
					p.wait(2 * time.Second)

					if p.Selected() != "" {
						t.Errorf("it opened %q, want nothing", p.Selected())
					}
					if !slices.Equal(restorer.done, []string{"alpha"}) {
						t.Errorf("brought back %v, want alpha left to come back", restorer.done)
					}
					if (len(restorer.unopened) == 1) != (failing == nil) {
						t.Errorf("%q are gone on with unopened, alpha having come back %v", restorer.unopened, failing == nil)
					}
					if p.flashText != "" || p.says("Opening") {
						t.Errorf("it says %q of it, want nothing:\n%s", p.flashText, strings.Join(screen(p.Model), "\n"))
					}
				})
			})
		}
	}
}

// One marked is opened as any session is, and marking another goes on with the pick.
func TestOpening_InAPickIsDroppedOnceAnotherIsMarked(t *testing.T) {
	opensSlowly(t, 120, nil, func(p *livePicker, _ *slowRestorer) {
		p.press(keyRune('m'), keyEnter)
		p.press(keyRune('m'))
		p.wait(2 * time.Second)
		if p.Selected() != "" || !p.MultiSelectActive() {
			t.Errorf("it opened %q, picking %v; want nothing, the pick going on", p.Selected(), p.MultiSelectActive())
		}
	})
}

func TestOpening_EscDropsItOnceItIsSaid(t *testing.T) {
	for name, width := range map[string]int{"on the list": 120, "over the whole screen": 73} {
		t.Run(name, func(t *testing.T) {
			opensSlowly(t, width, nil, func(p *livePicker, _ *slowRestorer) {
				if width < besideWidth {
					p.press(keySpaceMsg())
				}
				p.press(keyEnter)
				p.wait(openingSaidAfter)
				form := p.previewForm()

				p.press(keyEsc)

				if p.says("Opening") || p.previewForm() != form {
					t.Errorf("esc left it said, or did more:\n%s", strings.Join(screen(p.Model), "\n"))
				}
				p.wait(2 * time.Second)
				if p.Selected() != "" {
					t.Errorf("it opened %q after esc", p.Selected())
				}
			})
		})
	}
}

// A program is told as it starts that it is heard, by its user's terminal or by one that
// stands in for it, so a session an open made goes on with the second wherever its user
// isn't after all, and with that alone.
func TestOpening_ASessionItMadeThatNobodyOpensIsGoneOnWithUnopened(t *testing.T) {
	for name, tt := range map[string]struct {
		keys              []tea.KeyPressMsg
		running, unopened bool
		picks             string
	}{
		"opened":                             {keys: nil, picks: "alpha"},
		"asked for twice":                    {keys: []tea.KeyPressMsg{keyEnter}, picks: "alpha"},
		"left, then opened again":            {keys: []tea.KeyPressMsg{keyDown, keyUp, keyEnter}, picks: "alpha"},
		"opened again, then left":            {keys: []tea.KeyPressMsg{keyDown, keyUp, keyEnter, keyDown}, unopened: true},
		"woken meanwhile":                    {keys: []tea.KeyPressMsg{keyZ}, unopened: true},
		"left for another that runs":         {keys: []tea.KeyPressMsg{keyDown, keyEnter}, unopened: true, picks: "bravo"},
		"left for another that is asleep":    {keys: []tea.KeyPressMsg{keyDown, keyDown, keyEnter}, unopened: true, picks: "charlie"},
		"left as the picker quits":           {keys: []tea.KeyPressMsg{press('q')}, unopened: true},
		"moved on from, found running by it": {keys: []tea.KeyPressMsg{keyDown}, running: true},
	} {
		t.Run(name, func(t *testing.T) {
			opensSlowly(t, 120, nil, func(p *livePicker, restorer *slowRestorer) {
				p.sessions = slices.Clone(p.sessions)
				p.sessions[2].Asleep = true
				p.rebuildSessionList()
				p.moveSessionCursor("alpha")
				restorer.takes, restorer.running = 900*time.Millisecond, tt.running
				p.press(append([]tea.KeyPressMsg{keyEnter}, tt.keys...)...)
				p.wait(time.Second)
				var says strings.Builder
				told, rest := p.SeeThrough(&says)

				if told = append(told, rest.SeeThrough(&says)...); p.Selected() != tt.picks || len(told) != 0 || says.String() != "" {
					t.Errorf("it opened %q, saying %q and %v; want %q, and nothing said", p.Selected(), says.String(), told, tt.picks)
				}
				if got := slices.Equal(restorer.unopened, []string{"alpha"}); got != tt.unopened || !got && len(restorer.unopened) != 0 {
					t.Errorf("%q are gone on with unopened, want alpha alone %v", restorer.unopened, tt.unopened)
				}
				if made := slices.DeleteFunc(slices.Clone(restorer.done), func(name string) bool { return name != "alpha" }); len(made) != 1 {
					t.Errorf("alpha was brought back %d times, want once", len(made))
				}
			})
		})
	}
}

// The listing may show a session running before what makes it is done.
func TestOpening_AsItsRowComesToRun(t *testing.T) {
	for name, tt := range map[string]struct {
		keys     []tea.KeyPressMsg
		closed   bool
		unopened int
	}{
		"enter opens it at once":                        {keys: []tea.KeyPressMsg{keyEnter}},
		"enter opens it, once left":                     {keys: []tea.KeyPressMsg{keyDown, keyUp, keyEnter}},
		"enter opens it, but the window has closed":     {keys: []tea.KeyPressMsg{keyEnter}, closed: true, unopened: 1},
		"enter on another that runs leaves it unopened": {keys: []tea.KeyPressMsg{keyDown, keyEnter}, unopened: 1},
	} {
		t.Run(name, func(t *testing.T) {
			opensSlowly(t, 120, nil, func(p *livePicker, restorer *slowRestorer) {
				p.press(keyEnter)
				runs := slices.Clone(p.sessions)
				runs[0].Asleep = false
				p.send(SessionsMsg{Sessions: runs})
				p.wait(moveSettle)
				p.press(tt.keys...)
				if want := p.chosenItem().(SessionItem).Session.Name; p.Selected() != want {
					t.Fatalf("it opened %q, want %q at once", p.Selected(), want)
				}
				if tt.closed {
					p.Model = p.Unpicked()
				}
				_, rest := p.SeeThrough(io.Discard)
				rest.SeeThrough(io.Discard)
				if p.wait(time.Second); len(restorer.unopened) != tt.unopened || len(restorer.done) != 1 {
					t.Errorf("%q are gone on with unopened, and %q was brought back", restorer.unopened, restorer.done)
				}
			})
		})
	}
}

// What closes the picker's window ends it with no word to the picker.
func TestOpening_LeftAsTheWindowCloses(t *testing.T) {
	t.Run("on its way back, it is waited for", func(t *testing.T) {
		opensSlowly(t, 120, nil, func(p *livePicker, restorer *slowRestorer) {
			restorer.takes = 2 * time.Second
			p.press(keyEnter)
			var says strings.Builder
			told, _ := p.Unpicked().SeeThrough(&says)
			if want := "Waiting for reading notes to be brought back…\n"; len(told) != 0 || says.String() != want || !slices.Equal(restorer.unopened, []string{"alpha"}) {
				t.Errorf("%q are gone on with unopened, saying %q and %v; want alpha, and %q", restorer.unopened, says.String(), told, want)
			}
		})
	})
	t.Run("for so long", func(t *testing.T) {
		opensSlowly(t, 120, nil, func(p *livePicker, restorer *slowRestorer) {
			restorer.takes = time.Minute
			p.press(keyEnter)
			told, _ := p.Unpicked().SeeThrough(io.Discard)
			if want := "Portal stopped waiting for reading notes to be brought back, and doesn't know whether it was."; len(told) != 1 || told[0].Error() != want {
				t.Errorf("it says %v, want %q", told, want)
			}
			time.Sleep(time.Minute)
		})
	})
	t.Run("picked, but not attached", func(t *testing.T) {
		opensSlowly(t, 120, nil, func(p *livePicker, restorer *slowRestorer) {
			p.press(keyEnter)
			if p.wait(2 * time.Second); p.Selected() != "alpha" {
				t.Fatalf("it opened %q, want alpha", p.Selected())
			}
			if _, _ = p.Unpicked().SeeThrough(io.Discard); !slices.Equal(restorer.unopened, []string{"alpha"}) {
				t.Errorf("%q are gone on with unopened, want alpha", restorer.unopened)
			}
		})
	})
}

// Left, it is on its way back as one woken is.
func TestOpening_OneLeftIsSaidToBeOnItsWayBack(t *testing.T) {
	opensSlowly(t, 120, nil, func(p *livePicker, restorer *slowRestorer) {
		p.press(keyEnter, keyDown, keyUp, keyZ)
		if !p.says("reading notes is being brought back.") {
			t.Errorf("z on it says:\n%s", strings.Join(screen(p.Model), "\n"))
		}
		p.wait(5 * time.Second) // It is back, and nothing ticks.
		if len(restorer.woken) != 0 || len(p.acts) != 0 || p.flashText != "" {
			t.Errorf("woke %q too, %d still under way, saying %q", restorer.woken, len(p.acts), p.flashText)
		}
	})
}

// What the user does that takes them nowhere leaves it be.
func TestOpening_StandsWhileTheUserStaysOnItsSession(t *testing.T) {
	opensSlowly(t, 120, nil, func(p *livePicker, _ *slowRestorer) {
		p.press(keySpaceMsg(), keyEnter)
		p.press(shiftUp, keySpaceMsg())
		p.send(tea.WindowSizeMsg{Width: 90, Height: 24})
		p.wait(time.Second)
		if p.Selected() != "alpha" {
			t.Errorf("it opened %q, want alpha", p.Selected())
		}
	})
}

// The list moving its row, or another's news, is none of the user's doing.
func TestOpening_StandsAsTheListChanges(t *testing.T) {
	opensSlowly(t, 120, nil, func(p *livePicker, _ *slowRestorer) {
		p.press(keyEnter)
		p.send(SessionsMsg{Sessions: append(stepSessions("zulu"), p.sessions...)})
		p.wait(time.Second)
		if p.Selected() != "alpha" {
			t.Errorf("it opened %q, want alpha", p.Selected())
		}
	})
}

func TestOpening_AReadOfASessionNotAnsweringIsDroppedToo(t *testing.T) {
	sessions := []Session{{Name: "alpha", NotAnswering: true}, {Name: "bravo"}}
	m := listModel(t, prefs.ModeMostRecent, 120, 30, sessions, orderedCatalog())
	m.sessionReader = &sessionReaderStub{found: true}
	m.moveSessionCursor("alpha")
	m, cmd := pressKeys(m, keyEnter)
	m, _ = pressKeys(m, keyUp)
	if m, next := landReread(t, m, cmd); m.Selected() != "" || quits(next) {
		t.Errorf("it opened %q, want nothing", m.Selected())
	}
}
