package tui

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

// waitingSnoozer is a snoozerStub whose snoozes each take until over says how it went.
type waitingSnoozer struct {
	*snoozerStub
	over chan error
}

func (z waitingSnoozer) Snooze(s Session, asked bool) error {
	_ = z.snoozerStub.Snooze(s, asked)
	return <-z.over
}

// insidePicker is a picker opened by a snooze key from inside the release checklist.
type insidePicker struct {
	*followedPicker
	snoozer waitingSnoozer
	killer  *killerStub
}

var (
	snoozeInside     = SessionAsk{Session: checklist}
	errStillRunning  = errors.New("Couldn't snooze release checklist: it isn't answering. It's still running.") //nolint:staticcheck // user-facing message
	snoozingScreen   = []string{"⏾ Snoozing", "release checklist", "", "", "space preview   esc picker"}
	stillRunningSays = []string{"⚠ Couldn't snooze release checklist: it isn't", "answering. It's still running."}
)

// fromInside has a picker open on ask, its list holding the release checklist as row, just
// as that is first drawn. with changes what it is built on.
func fromInside(t *testing.T, ask SessionAsk, row Session, with ...func(*Deps, *insidePicker)) *insidePicker {
	t.Helper()
	p := &insidePicker{
		followedPicker: &followedPicker{
			reader:   &sightings{seen: []*Sighting{nil}},
			lister:   &rowActionLister{},
			restorer: &restorerStub{},
		},
		snoozer: waitingSnoozer{&snoozerStub{}, make(chan error, 1)},
		killer:  &killerStub{},
	}
	p.lists(row)
	deps := Deps{
		Lister: p.lister, Theme: theme.ConstantNomination(testDarkTheme(t)), History: historyFor(t, "the session's screen", p.lister.sessions[:1]),
		Transcripts: fakeTranscripts{by: map[string]string{checklist: "what was saved"}}, Restorer: p.restorer,
		SessionAsk: ask, Left: checklist, Snoozer: p.snoozer, Killer: p.killer,
		SignpostReader: p.reader, SignpostEvery: SignpostEvery,
	}
	for _, change := range with {
		change(&deps, p)
	}
	p.tickedPicker = ticked(t, Build(deps))
	t.Cleanup(func() { p.StopWatching() })
	t.Cleanup(func() { close(p.snoozer.over) })
	p.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	p.send(SessionsMsg{Sessions: p.lister.sessions})
	p.send(ProjectsLoadedMsg{})
	return p
}

// atWork has the release checklist at work, so its snooze asks first.
func atWork(_ *Deps, p *insidePicker) { p.snoozer.working = []string{checklist} }

// ends has the snooze end, the next listing and read showing its session as it then is.
func (p *insidePicker) ends(err error, row Session, sight *Sighting) {
	p.lists(row)
	p.reader.then(sight)
	p.snoozer.over <- err
	p.after(time.Millisecond)
}

func (p *insidePicker) sleeps() {
	asleep := snoozedAt(time.Now())
	p.ends(nil, asleep, &Sighting{Where: Snoozed, Session: asleep})
}

func (p *insidePicker) fails() {
	p.ends(errStillRunning, takenSessions[1], &Sighting{Where: InBackground, Session: takenSessions[1]})
}

// box is where the screen's box is drawn: each row of its border, by its place.
func (p *insidePicker) box() map[int]string {
	rows := map[int]string{}
	for i, row := range strings.Split(ansi.Strip(p.View().Content), "\n") {
		if at := strings.IndexAny(row, "╭│├╰"); at >= 0 {
			rows[i] = fmt.Sprint(at, ansi.StringWidth(strings.TrimSpace(row)))
		}
	}
	return rows
}

func TestASnoozeFromInsideLandsOnItsScreen(t *testing.T) {
	live := takenSessions[1]

	runInBubble(t, "which says so, then that the session is asleep", func(t *testing.T) {
		p := fromInside(t, snoozeInside, live)
		p.requireReads(snoozingScreen...)
		p.sleeps()
		p.requireReads(snoozedScreen("just now")...)
		if got := p.snoozer.snoozed(p.Model); !slices.Equal(got, []string{checklist}) {
			t.Errorf("snoozed %q, want the session, once", got)
		}
	})

	for _, width := range []int{120, 73, 45, 40, 30} {
		runInBubble(t, fmt.Sprintf("its box staying as it is, %d wide", width), func(t *testing.T) {
			p := fromInside(t, snoozeInside, live)
			p.send(tea.WindowSizeMsg{Width: width, Height: 36})
			was := p.box()
			p.sleeps()
			if got := p.box(); len(was) == 0 || !maps.Equal(got, was) {
				t.Errorf("the box went from %v to %v:\n%s", was, got, drawn(p.Model))
			}
		})
	}

	runInBubble(t, "once y says so, where it is at work", func(t *testing.T) {
		p := fromInside(t, snoozeInside, live, atWork)
		if p.modal != modalSnooze {
			t.Fatalf("modal %v, want the question first", p.modal)
		}
		p.after(moveSettle)
		p.press(keyY)
		p.requireReads(snoozingScreen...)
		p.sleeps()
		p.requireReads(snoozedScreen("just now")...)
	})

	runInBubble(t, "that the session runs still, and why, where it couldn't be snoozed", func(t *testing.T) {
		p := fromInside(t, snoozeInside, live)
		p.fails()
		p.requireReads(slices.Concat(backgroundScreen[:2], []string{""}, stillRunningSays, backgroundScreen[2:])...)
		p.after(moveSettle)
		if p.press(keyEnter); p.Selected() != checklist {
			t.Errorf("Enter then opened %q, want the session", p.Selected())
		}
	})

	t.Run("but not with one asked to the shell, or killed, or nothing to snooze it through", func(t *testing.T) {
		for name, tt := range map[string]struct {
			ask  SessionAsk
			with func(*Deps, *insidePicker)
			quit bool
		}{
			"to the shell":              {SessionAsk{Session: checklist, ToShell: true}, func(*Deps, *insidePicker) {}, true},
			"killed":                    {SessionAsk{Session: checklist, Kill: true}, func(*Deps, *insidePicker) {}, false},
			"nothing to snooze through": {snoozeInside, func(d *Deps, _ *insidePicker) { d.Snoozer = nil }, false},
			"no longer listed":          {SessionAsk{Session: "gone-x9y8z7"}, func(*Deps, *insidePicker) {}, false},
		} {
			runInBubble(t, name, func(t *testing.T) {
				if p := fromInside(t, tt.ask, live, tt.with); p.modal != modalNone || p.leaving != tt.quit {
					t.Errorf("modal %v, quit %v; want no screen, and quit %v", p.modal, p.leaving, tt.quit)
				}
			})
		}
	})
}

// The session is marked asleep before it is ended, and runs until then, so what a listing
// or a read has of it meanwhile says nothing.
func TestOnlyTheEndOfItsSnoozeTurnsTheScreen(t *testing.T) {
	for name, row := range map[string]Session{
		"running still": takenSessions[1],
		"marked asleep": snoozedAt(testNow),
		"killed":        killedAt(testNow),
		"gone":          {Name: "delta-j1k2l3"},
	} {
		runInBubble(t, "listed "+name, func(t *testing.T) {
			p := fromInside(t, snoozeInside, takenSessions[1])
			p.lists(row)
			p.send(SessionsMsg{Sessions: p.lister.sessions})
			p.requireReads(snoozingScreen...)
		})
	}

	runInBubble(t, "nor is it read, until that is over", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1])
		p.reader.then(&Sighting{Where: InBackground, Session: takenSessions[1]})
		p.after(time.Minute)
		p.requireReads(snoozingScreen...)
		if len(p.reader.asked) != 0 {
			t.Errorf("its session was read %d times as it was snoozed", len(p.reader.asked))
		}
		p.sleeps()
		if p.after(SignpostEvery); len(p.reader.asked) != 1 {
			t.Errorf("its session was read %d times once it was over, want it followed", len(p.reader.asked))
		}
	})

	runInBubble(t, "the end of something else asked of it does not", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1])
		p.send(sessionActedMsg{act: actOf(takenSessions[1], "renaming", "renamed", stays, nil), listing: SessionsMsg{Sessions: p.lister.sessions}})
		p.requireReads(snoozingScreen...)
	})
}

func TestTheEndOfItsSnoozeIsHeldToTheListingAfter(t *testing.T) {
	ended := &Sighting{Where: Ended}
	for name, tt := range map[string]struct {
		err   error
		row   func() Session
		reads []string
	}{
		"killed meanwhile":               {nil, func() Session { return killedAt(time.Now()) }, killedScreen("just now")},
		"gone":                           {nil, func() Session { return Session{Name: "delta-j1k2l3"} }, endedScreen("It has ended.")},
		"failed, though asleep since":    {errStillRunning, func() Session { return snoozedAt(time.Now()) }, snoozedScreen("just now")},
		"asleep, by a listing behind it": {nil, func() Session { return takenSessions[1] }, []string{"⏾ Snoozed", "release checklist", "⏎ open   space preview   esc picker"}},
	} {
		runInBubble(t, name, func(t *testing.T) {
			p := fromInside(t, snoozeInside, takenSessions[1])
			p.ends(tt.err, tt.row(), ended)
			p.requireReads(tt.reads...)
		})
	}

	runInBubble(t, "asleep, the listing having failed, until it is read", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1])
		p.lister.err = errors.New("the sessions can't be listed")
		p.sleeps()
		if got := modalRows(ansi.Strip(p.View().Content)); got[0] != "⏾ Snoozed" || p.says("can't be listed") {
			t.Errorf("the screen reads %q, want its session snoozed and nothing of the listing", got)
		}
		p.after(SignpostEvery)
		p.requireReads(snoozedScreen("just now")...)
	})
}

func TestEnterAsItIsBeingSnoozedSaysSo(t *testing.T) {
	said := slices.Concat(snoozingScreen[:4], []string{"", "release checklist is being snoozed."}, snoozingScreen[4:])

	for name, over := range map[string]struct {
		end   func(*insidePicker)
		reads []string
	}{
		"it is asleep": {(*insidePicker).sleeps, snoozedScreen("just now")},
		"it failed":    {(*insidePicker).fails, slices.Concat(backgroundScreen[:2], []string{""}, stillRunningSays, backgroundScreen[2:])},
	} {
		runInBubble(t, "until "+name, func(t *testing.T) {
			p := fromInside(t, snoozeInside, takenSessions[1])
			p.after(moveSettle)
			p.press(keyEnter)
			p.requireReads(said...)
			p.after(10 * time.Second)
			p.requireReads(said...)
			if p.Selected() != "" || p.opening.name != "" || len(p.restorer.asked) != 0 {
				t.Errorf("Enter opened %q, %q on its way", p.Selected(), p.opening.name)
			}
			over.end(p)
			if p.signpost.saysSo {
				t.Error("it is still held to say so")
			}
			p.requireReads(over.reads...)
		})
	}

	runInBubble(t, "over its preview too, and that stays", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1])
		p.after(moveSettle)
		p.press(keySpace)
		if p.says("⏎ attach") {
			t.Error("the preview names Enter, which does nothing there yet")
		}
		if p.press(keyEnter); !p.signpost.watching || !p.says("release checklist is being snoozed.") {
			t.Errorf("watching %v, the screen\n%s\nwant it said over the preview", p.signpost.watching, drawn(p.Model))
		}
		if p.sleeps(); p.says("is being snoozed") {
			t.Error("it is said still, once that is over")
		}
	})

	runInBubble(t, "and nothing else that passes", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1])
		p.setFlash("something else")
		p.requireReads(snoozingScreen...)
	})
}

// Nobody on a screen they put up is typing into the session it covered.
func TestEscIsHeardAtOnceOnAScreenTheUserPutUp(t *testing.T) {
	runInBubble(t, "as it comes up, and no other key", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1])
		p.press(keyEnter, keySpace, press('q'))
		p.requireReads(snoozingScreen...)
		if p.leaving {
			t.Fatal("q quit")
		}
		p.press(keyEsc)
		if p.modal != modalNone || selectedSessionName(t, p.Model) != checklist {
			t.Errorf("modal %v, the cursor on %q; want the list, on the session", p.modal, selectedSessionName(t, p.Model))
		}
	})

	runInBubble(t, "twice, which leaves Portal, the snooze seen through", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1])
		p.press(keyEsc, keyEsc)
		p.requireSeenThrough()
	})

	runInBubble(t, "as the session is taken elsewhere, where Enter isn't", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1])
		p.sleeps()
		p.reader.then(&Sighting{By: takenOverSSHAsk.By, Session: takenSessions[1]})
		p.after(SignpostEvery)
		p.requireReads(takenScreen...)
		if p.press(keyEnter); p.leaving {
			t.Fatal("Enter took it back as the screen turned")
		}
		if p.press(keyEsc); p.modal != modalNone {
			t.Error("Esc did nothing as the screen turned")
		}
	})

	runInBubble(t, "but not on one that came up by itself", func(t *testing.T) {
		p := fromInside(t, SessionAsk{}, takenSessions[1], func(d *Deps, _ *insidePicker) { d.Signpost = takenOverSSHAsk })
		if p.press(keyEsc); p.modal != modalSignpost {
			t.Error("Esc closed it, though it may have been typed into the session")
		}
	})
}

// requireSeenThrough holds the picker to having quit, and to waiting for the snooze under
// way, which then fails, to tell of it.
func (p *insidePicker) requireSeenThrough() {
	p.t.Helper()
	if !p.leaving {
		p.t.Fatalf("it hasn't quit, under modal %v", p.modal)
	}
	told := make(chan []error, 1)
	go func() {
		failed, _ := p.SeeThrough(io.Discard)
		told <- failed
	}()
	synctest.Wait()
	select {
	case failed := <-told:
		p.t.Fatalf("it told %v before the snooze was over", failed)
	default:
	}
	p.snoozer.over <- errStillRunning
	if failed := <-told; len(failed) != 1 || !errors.Is(failed[0], errStillRunning) {
		p.t.Errorf("it told %v, want why the snooze failed", failed)
	}
}

func TestLeavingAsItIsBeingSnoozedSeesItThrough(t *testing.T) {
	runInBubble(t, "by ctrl+c, as its window closing does", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1])
		p.press(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		p.requireSeenThrough()
	})
}

// The user waits for that, and Enter means the same after.
func TestTheEndOfItsSnoozeRestsNoKey(t *testing.T) {
	for name, over := range map[string]func(*insidePicker){"asleep": (*insidePicker).sleeps, "running still": (*insidePicker).fails} {
		runInBubble(t, name, func(t *testing.T) {
			p := fromInside(t, snoozeInside, takenSessions[1])
			p.after(moveSettle)
			over(p)
			if p.press(keyEnter); p.Selected() != checklist {
				t.Errorf("Enter opened %q, want the session at once", p.Selected())
			}
		})
	}
}

func TestPreviewingASessionAsItIsSnoozed(t *testing.T) {
	previewing := func(t *testing.T) *insidePicker {
		t.Helper()
		p := fromInside(t, snoozeInside, takenSessions[1])
		p.after(moveSettle)
		if p.press(keySpace); !p.signpost.watching {
			t.Fatal("setup: no preview is up")
		}
		return p
	}

	runInBubble(t, "it stays as that ends, and closes to the screen saying so", func(t *testing.T) {
		p := previewing(t)
		p.sleeps()
		if !p.signpost.watching || !p.says("what was saved") || !p.says("⏎ attach") {
			t.Errorf("watching %v, the screen\n%s\nwant what was saved of it, for Enter to open", p.signpost.watching, drawn(p.Model))
		}
		p.press(keyEsc)
		p.requireReads(snoozedScreen("just now")...)
	})

	runInBubble(t, "closed before then it is back on the screen that waits for it", func(t *testing.T) {
		p := previewing(t)
		p.press(keyEsc)
		p.requireReads(snoozingScreen...)
	})
}

// What was asked may have been done elsewhere by the time the list is read.
func TestASnoozeOfOneThatHadEnded(t *testing.T) {
	stopped := snoozedAt(testNow)
	stopped.Snoozed = false
	for name, tt := range map[string]struct {
		row   func() Session
		reads []string
	}{
		"snoozed":           {func() Session { return snoozedAt(time.Now()) }, snoozedScreen("just now")},
		"killed":            {func() Session { return killedAt(time.Now()) }, killedScreen("just now")},
		"asleep by no such": {func() Session { return stopped }, endedScreen("It has ended.")},
	} {
		runInBubble(t, name, func(t *testing.T) {
			p := fromInside(t, snoozeInside, tt.row())
			p.requireReads(tt.reads...)
			if got := p.snoozer.snoozed(p.Model); len(got) != 0 {
				t.Errorf("snoozed %q", got)
			}
			if p.press(keyEsc); p.modal != modalNone {
				t.Error("its Esc isn't heard at once")
			}
		})
	}
}

// Only a take since the snooze was asked for is why the session is somewhere else.
func TestATakeIsNamedOnlySinceTheSnoozeWasAskedFor(t *testing.T) {
	runInBubble(t, "as the picker opens, or y says so", func(t *testing.T) {
		for _, with := range [][]func(*Deps, *insidePicker){nil, {atWork}} {
			p := fromInside(t, snoozeInside, takenSessions[1], with...)
			p.after(time.Minute)
			asked := time.Now().Add(-time.Minute)
			if p.modal == modalSnooze {
				asked = time.Now()
				p.press(keyY)
			}
			p.sleeps()
			p.after(SignpostEvery)
			if got := p.reader.asked[0].Since; !got.Equal(asked) {
				t.Errorf("a take is asked for since %v, want %v", got, asked)
			}
		}
	})
}

// One run of open can have a session snoozed, opened again and snoozed again, with no
// picker between to take in the end of the first.
func TestASecondSnoozeFromInsideIsItsOwn(t *testing.T) {
	runInBubble(t, "the first over by then", func(t *testing.T) {
		first := fromInside(t, snoozeInside, takenSessions[1])
		first.snoozer.over <- nil
		synctest.Wait()

		p := fromInside(t, snoozeInside, takenSessions[1], func(d *Deps, _ *insidePicker) { d.Unfinished = Unfinished{acts: first.acts} })

		p.requireReads(snoozingScreen...)
		p.sleeps()
		p.requireReads(snoozedScreen("just now")...)
		if got := p.snoozer.snoozed(p.Model); !slices.Equal(got, []string{checklist}) {
			t.Errorf("the second picker snoozed %q, want the session", got)
		}
	})
}

// The screen holds the session as its snooze was asked, whatever has become of the row.
func TestOneKilledAsItsSnoozeIsAskedOfIsWatchedAsItWas(t *testing.T) {
	runInBubble(t, "Enter in its preview says it is being snoozed, at once", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1], atWork)
		p.lists(killedAt(time.Now()))
		p.send(SessionsMsg{Sessions: p.lister.sessions})
		p.after(moveSettle)
		p.press(keyY)
		p.requireReads(snoozingScreen...)
		if line := p.signpost.session.line(); line != takenSessions[1].line() {
			t.Errorf("the screen holds %v, want it as it ran", line)
		}
		if p.press(keySpace, keyEnter); !p.signpost.watching || !p.says("release checklist is being snoozed.") {
			t.Errorf("watching %v, the screen\n%s\nwant it said over the preview", p.signpost.watching, drawn(p.Model))
		}
	})
}

func TestThePreviewOfOneBeingSnoozedNamesItThoughItIsListedNoMore(t *testing.T) {
	runInBubble(t, "", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1])
		p.press(keySpace)
		p.after(moveSettle)
		p.press(keySpace)
		p.lister.sessions = without(p.lister.sessions, checklist)
		p.send(SessionsMsg{Sessions: p.lister.sessions})
		if !p.signpost.watching || !p.says("◉ preview release checklist ") {
			t.Errorf("watching %v, the screen\n%s\nwant its name over the preview", p.signpost.watching, drawn(p.Model))
		}
	})
}

// Its cursor comes to the session only as the screen closes, so an Enter on its way then
// was for what had been highlighted.
func TestTheKeysRestAsTheScreenOfOneBroughtBackCloses(t *testing.T) {
	runInBubble(t, "", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1], atWork)
		p.lists(killedAt(time.Now()))
		p.send(SessionsMsg{Sessions: p.lister.sessions})
		p.after(moveSettle)
		p.press(keyY)
		p.fails()
		p.after(2 * moveSettle)
		if p.press(keyEsc); p.modal != modalNone || idOf(p.highlighted()).key != checklist || !p.keysRest() {
			t.Errorf("modal %v, on %v, its keys resting %v, want the list, on the session, resting", p.modal, idOf(p.highlighted()), p.keysRest())
		}
	})
}

// A screen may be left up for days, so what it says under its title has to be so still.
func TestWhyASnoozeFailedGoesOnceTheSessionRunsNoMore(t *testing.T) {
	killed := func() *Sighting { return &Sighting{Where: Killed, Session: killedAt(time.Now())} }
	asleep := func() *Sighting { return &Sighting{Where: Snoozed, Session: snoozedAt(time.Now())} }
	failed := slices.Concat(backgroundScreen[:2], []string{""}, stillRunningSays, backgroundScreen[2:])

	for name, tt := range map[string]struct {
		seen  func() *Sighting
		reads []string
	}{
		"asleep":    {asleep, snoozedScreen("just now")},
		"killed":    {killed, killedScreen("just now")},
		"ended":     {func() *Sighting { return &Sighting{Where: Ended} }, endedScreen("It has ended.")},
		"elsewhere": {func() *Sighting { return &Sighting{By: takenOverSSHAsk.By, Session: takenSessions[1]} }, takenScreen},
	} {
		runInBubble(t, name, func(t *testing.T) {
			p := fromInside(t, snoozeInside, takenSessions[1])
			p.fails()
			p.after(SignpostEvery)
			p.requireReads(failed...)
			p.reader.then(tt.seen())
			p.after(SignpostEvery)
			p.requireReads(tt.reads...)
			if p.owed() != 0 {
				t.Error("it is still to be told")
			}
		})
	}

	runInBubble(t, "but not why anything else did, nor another's snooze", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1])
		p.fails()
		p.failures.add(FailureOf(checklist, errors.New("Couldn't rename it.")))                            //nolint:staticcheck // user-facing message
		p.failures.add(FailureOf(takenSessions[0].Name, notSnoozed{errors.New("Couldn't snooze alpha.")})) //nolint:staticcheck // user-facing message
		p.reader.then(killed())
		p.after(SignpostEvery)
		if got := sortedWords(p.failures.untold); !slices.Equal(got, []string{"Couldn't rename it.", "Couldn't snooze alpha."}) {
			t.Errorf("still to be told are %q, want the other two", got)
		}
	})

	runInBubble(t, "and over the list it stays, whatever becomes of the session", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1])
		p.press(keyEsc)
		p.fails()
		p.lists(killedAt(time.Now()))
		p.send(SessionsMsg{Sessions: p.lister.sessions})
		if !p.says("Couldn't snooze release checklist") {
			t.Errorf("the list says nothing of it:\n%s", drawn(p.Model))
		}
	})
}

// The session is lost, and nothing else tells its user so.
func TestThatASnoozeLostItsSessionStaysUntilAnswered(t *testing.T) {
	runInBubble(t, "", func(t *testing.T) {
		p := fromInside(t, snoozeInside, takenSessions[1])
		lost := EndedError{errors.New("release checklist has ended, but Portal couldn't record it as asleep: disk full.")} //nolint:staticcheck // user-facing message
		p.ends(lost, Session{Name: "delta-j1k2l3"}, &Sighting{Where: Ended})
		ended := endedScreen("It has ended.")
		said := slices.Concat(ended[:4], []string{"", "⚠ release checklist has ended, but Portal couldn't", "record it as asleep: disk full."}, ended[4:])
		p.requireReads(said...)
		p.after(time.Hour)
		p.requireReads(said...)
		p.press(press('x'))
		p.requireReads(ended...)
		if p.owed() != 0 {
			t.Error("it is still to be told")
		}
	})
}

// A listing newer than the one a snooze ends with may have landed before it.
func TestTheEndOfItsSnoozeIsHeldToTheNewestListing(t *testing.T) {
	failed := slices.Concat(backgroundScreen[:2], []string{""}, stillRunningSays, backgroundScreen[2:])
	running := func() Session { return takenSessions[1] }
	for name, tt := range map[string]struct {
		err   error
		row   func() Session
		reads []string
	}{
		"worked, and killed since":         {nil, func() Session { return killedAt(time.Now()) }, killedScreen("just now")},
		"worked, and listed asleep":        {nil, func() Session { return snoozedAt(time.Now()) }, snoozedScreen("just now")},
		"worked, though listed as running": {nil, running, []string{"⏾ Snoozed", "release checklist", "⏎ open   space preview   esc picker"}},
		"failed, and killed since":         {errStillRunning, func() Session { return killedAt(time.Now()) }, killedScreen("just now")},
		"failed, and runs still":           {errStillRunning, running, failed},
	} {
		runInBubble(t, name, func(t *testing.T) {
			p := fromInside(t, snoozeInside, takenSessions[1])
			p.snoozer.over <- tt.err
			synctest.Wait() // Its own listing has been read, and is on its way.
			p.lists(tt.row())
			p.send(SessionsMsg{Sessions: p.lister.sessions, read: p.readings.begin()})
			p.after(time.Millisecond)
			p.requireReads(tt.reads...)
		})
	}

	// It is marked asleep before it is ended, so a listing from before then says only so much.
	for name, tt := range map[string]struct {
		err   error
		reads []string
	}{
		"worked": {nil, snoozedScreen("just now")},
		"failed": {errStillRunning, failed},
	} {
		runInBubble(t, name+", the listing after failing and the one before having it marked", func(t *testing.T) {
			p := fromInside(t, snoozeInside, takenSessions[1])
			p.lists(snoozedAt(time.Now()))
			p.send(SessionsMsg{Sessions: p.lister.sessions, read: p.readings.begin()})
			p.lister.err = errors.New("the sessions can't be listed")
			p.snoozer.over <- tt.err
			p.after(time.Millisecond)
			p.requireReads(tt.reads...)
		})
	}
}

// What an earlier picker asked of the session is said over the list, with nothing of this
// one's to wait for.
func TestNoScreenForOneOnItsWayAlready(t *testing.T) {
	for name, tt := range map[string]struct {
		doing, done string
		fate        fate
	}{
		"back": {"waking", "woken", wakes},
		"out":  {"killing", "killed", dies},
	} {
		runInBubble(t, name, func(t *testing.T) {
			over := make(chan struct{})
			t.Cleanup(func() { close(over) })
			asleep := snoozedAt(time.Now())
			under := actOf(asleep, tt.doing, tt.done, tt.fate, nil)
			under.begin(nil, func() error { <-over; return nil })

			p := fromInside(t, snoozeInside, asleep, func(d *Deps, _ *insidePicker) { d.Unfinished = Unfinished{acts: []*sessionAct{under}} })

			if p.modal != modalNone || !p.says("release checklist is being "+tt.done+".") {
				t.Errorf("modal %v, the screen\n%s\nwant the list, saying what is under way", p.modal, drawn(p.Model))
			}
		})
	}
}
