package saver_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// snoozing raises the session's snoozing flag, as if ago before now.
func (w *world) snoozing(name string, ago time.Duration) {
	w.t.Helper()
	if err := state.Snoozing.Set(w.dir, name); err != nil {
		w.t.Fatal(err)
	}
	path, err := state.Snoozing.Path(w.dir, name)
	if err != nil {
		w.t.Fatal(err)
	}
	at := time.Now().Add(-ago)
	if err := os.Chtimes(path, at, at); err != nil {
		w.t.Fatal(err)
	}
}

// marked is the index's entry of s, snoozed.
func (w *world) marked(s backend.Session) sessionindex.Entry {
	w.t.Helper()
	w.update(func(idx *sessionindex.Index) {
		if !idx.Sleep(s.Name, s.Created, s.PID, sessionindex.Asleep{At: w.clock.now(), By: sessionindex.AsleepBySnooze}) {
			w.t.Fatalf("no entry of %s to snooze", s.Name)
		}
	})
	e, _ := w.entry(s.Name)
	return e
}

// once is run for its first call alone, those run makes included.
func once(run func(string)) func(string) {
	ran := false
	return func(temp string) {
		if !ran {
			ran = true
			run(temp)
		}
	}
}

func TestASessionBeingSnoozedIsLeftToItsSnooze(t *testing.T) {
	for name, run := range map[string]func(w *world){
		"a poll":  func(w *world) { w.after(2 * time.Minute) },
		"a flush": func(w *world) { w.flush(t.Context()) },
	} {
		t.Run(name+" neither captures it nor touches its entry", func(t *testing.T) {
			w := newWorld(t)
			api := stageCaptured(w, "the saved screen")
			before := w.marked(api)
			w.snoozing("api", 0)
			w.fake.SetHistory("api", []byte("later"))
			api.Dir = "/elsewhere"
			w.fake.Add(api)

			mark := w.mark()
			run(w)

			if asked := historyAsked(w, mark); len(asked) != 0 {
				t.Errorf("History asked of %v, want nothing", asked)
			}
			if after, _ := w.entry("api"); after != before {
				t.Errorf("entry = %+v, want it as the snooze left it, %+v", after, before)
			}
		})
	}

	// Its snooze may be over by the time an older capture would land, its flag
	// down and its entry marked.
	snoozes := map[string]func(w *world, api backend.Session){
		"a snooze under way":     func(w *world, _ backend.Session) { w.snoozing("api", 0) },
		"a snooze come and gone": func(w *world, api backend.Session) { w.marked(api) },
		"a stop come and gone": func(w *world, _ backend.Session) {
			w.update(func(idx *sessionindex.Index) { idx.Owe("api", w.clock.now()) })
		},
	}
	for snooze, overtakes := range snoozes {
		for point, stage := range map[string]func(w *world, overtake func()){
			"as its history is read": func(w *world, overtake func()) { w.race.afterHistory = func(string) { overtake() } },
			"as its history is written": func(w *world, overtake func()) {
				fileutil.AsTempSyncsForTest(w.t, once(func(string) { overtake() }))
			},
		} {
			for name, run := range map[string]func(w *world){
				"a poll":  func(w *world) { w.after(2 * time.Minute) },
				"a flush": func(w *world) { w.flush(t.Context()) },
			} {
				t.Run(fmt.Sprintf("%s that %s overtakes %s writes nothing over the snooze's", name, snooze, point), func(t *testing.T) {
					w := newWorld(t)
					api := stageCaptured(w, "first")
					w.fake.SetHistory("api", []byte("second"))
					stage(w, func() {
						overtakes(w, api)
						w.write(scrollbackFile(t, api), "its snooze's own")
					})

					run(w)

					if got, _ := w.read(scrollbackFile(t, api)); got != "its snooze's own" {
						t.Errorf("api's scrollback = %q, want its snooze's kept", got)
					}
				})
			}
		}
	}
}

// A snooze that died, or whose kill never landed, leaves a session the saver
// saves, and the user closes, as any other.
func TestPoll_TakesBackASnoozeThatEndedNothing(t *testing.T) {
	w := newWorld(t)
	api := stageCaptured(w, "first")
	w.marked(api)
	w.snoozing("api", time.Minute)
	w.fake.SetHistory("api", []byte("second"))

	w.poll()
	if e, _ := w.entry("api"); e.Owed || e.Snoozed() {
		t.Fatalf("entry = %+v, want its mark gone with its flag's life", e)
	}
	w.after(2 * time.Minute)
	if got, _ := w.read(scrollbackFile(t, api)); got != "second" {
		t.Errorf("api's scrollback = %q, want it saved again", got)
	}

	w.fake.Remove("api")
	w.pollFor(2 * dropWait)
	if e, held := w.entry("api"); held {
		t.Errorf("entry = %+v, want it dropped: the user closed it", e)
	}
}

func TestPoll_KeepsASnoozeItCannotTellTheEndOf(t *testing.T) {
	for name, stage := range map[string]func(w *world, api backend.Session){
		"the session has ended":             func(w *world, api backend.Session) { w.fake.Remove("api") },
		"the session doesn't answer":        func(w *world, api backend.Session) { w.fake.StopAnswering("api") },
		"it ended since the poll listed it": func(w *world, api backend.Session) { w.race.afterList = func() { w.fake.Remove("api") } },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			api := stageCaptured(w, "first")
			before := w.marked(api)
			stage(w, api)

			w.pollFor(2 * dropWait)

			if after, _ := w.entry("api"); after != before {
				t.Errorf("entry = %+v, want it asleep still, %+v", after, before)
			}
		})
	}
}

// Sessions a crash ended all stopped together, and one asleep by then keeps
// when it was left.
func TestPoll_AMassVanishRecordsWhenItStopped(t *testing.T) {
	w := newWorld(t)
	names := stageLive(w, 6)
	w.poll()
	snoozed := w.marked(w.held(names[5]))
	w.fake.Remove(names[5])
	for _, name := range names[:3] {
		w.fake.Remove(name)
	}

	w.after(5 * time.Second)
	at := w.clock.now()
	w.pollFor(2 * dropWait)

	for _, name := range names[:3] {
		if e, _ := w.entry(name); !e.Asleep.At.Equal(at) || e.Asleep.By != sessionindex.AsleepByStop {
			t.Errorf("%s asleep = %+v, want stopped at %s", name, e.Asleep, at)
		}
	}
	if e, _ := w.entry(names[5]); e != snoozed {
		t.Errorf("%s = %+v, want it as its snooze left it, %+v", names[5], e, snoozed)
	}
	if got := len(w.calls(backendtest.OpKill, 0)); got != 0 {
		t.Errorf("the saver killed %d sessions", got)
	}
}

// A saver from before sessions slept repays the entry of a session put to sleep
// since it listed it, and this one takes over from it.
func TestPoll_NeverDropsAnEntryLeftAsleepThatIsOwedNothing(t *testing.T) {
	for _, by := range []sessionindex.AsleepBy{sessionindex.AsleepByStop, sessionindex.AsleepBySnooze} {
		t.Run(string(by), func(t *testing.T) {
			w := newWorld(t)
			gone := stageGone(w)
			gone.Asleep = sessionindex.Asleep{At: w.clock.now(), By: by, CreatedAt: gone.CreatedAt, PID: gone.PID}
			w.seed(entryOf(w.held("api")), entryOf(w.held("web")), gone)

			w.pollFor(5 * dropWait)
			w.restart()
			w.pollFor(5 * dropWait)

			if e, held := w.entry("gone"); !held || !e.Owed || e.Label != gone.Label {
				t.Errorf("entry = %+v (%v), want it asleep still, and owed", e, held)
			}
			if saved, _ := w.read(gone.ScrollbackFile); saved != "gone's transcript" {
				t.Errorf("its scrollback = %q, want it kept", saved)
			}
		})
	}
}

// After an upgrade a terminal still running 1.1.5 opens a sleeping session with
// no bootstrap: its restore raises the session's hydrating flag for its own, and
// keeps the snooze's record, a member it doesn't know, in an entry of the new
// creation.
func TestPoll_LeavesASessionAnotherBuildMadeAgainToItsHelper(t *testing.T) {
	stage := func(t *testing.T) (*world, sessionindex.Entry) {
		w := newWorld(t)
		s := w.live("api", 1)
		e := entryOf(s)
		e.Owed = true
		e.Asleep = sessionindex.Asleep{At: w.clock.now(), By: sessionindex.AsleepByStop, CreatedAt: s.Created.Add(-time.Hour), PID: s.PID + 1, Flagged: true}
		w.seed(e)
		w.raise(state.Hydrating, "api")
		return w, e
	}

	t.Run("its flag stays up and its restore owed while its helper is at work", func(t *testing.T) {
		w, _ := stage(t)

		w.pollFor(2 * dropWait)

		if e, _ := w.entry("api"); !e.Owed || !state.Hydrating.Raised(w.dir, "api") {
			t.Errorf("entry = %+v, its flag up = %v; want it owed, and the flag its helper's to lower", e, state.Hydrating.Raised(w.dir, "api"))
		}
		if asked := historyAsked(w, 0); len(asked) != 0 {
			t.Errorf("History asked of %v, want nothing captured over its transcript", asked)
		}
	})

	t.Run("ended with its helper at work still, it is kept", func(t *testing.T) {
		w, _ := stage(t)
		w.poll()
		w.fake.Remove("api")

		w.pollFor(2 * dropWait)

		if e, held := w.entry("api"); !held || !e.Owed {
			t.Errorf("entry = %+v (%v), want it owed a restore still", e, held)
		}
	})

	t.Run("closed once its helper has finished, before a poll has seen it, it doesn't come back", func(t *testing.T) {
		w, made := stage(t)
		w.lower(state.Hydrating, "api")
		w.update(func(idx *sessionindex.Index) { idx.Hydrated("api", made.CreatedAt, made.PID) })
		w.fake.Remove("api")

		w.pollFor(2 * dropWait)

		if e, held := w.entry("api"); held {
			t.Errorf("entry = %+v, want it dropped: the user closed it", e)
		}
	})
}
