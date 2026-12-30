package saver_test

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/hookstest"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

const (
	week = 7 * 24 * time.Hour
	look = time.Hour
)

// killedWorld is a world of api, killed now with a transcript and a resume
// command, beside web, which runs.
func killedWorld(t *testing.T) (w *world, file string) {
	t.Helper()
	store, _ := hookstest.StageStore(t, hookstest.Staging{Entries: map[string]string{"api": "agent --resume 41", "web": "vim"}})
	w = newWorld(t).withHooks(store)
	api := w.live("api", 0)
	w.live("web", 1)
	w.fake.SetHistory("api", []byte("$ make\r\n"))
	w.poll()
	e, _ := w.entry("api")
	if e.ScrollbackFile == "" {
		t.Fatal("api has no transcript to keep")
	}
	w.killed(api)
	w.fake.Remove("api")
	return w, e.ScrollbackFile
}

func (w *world) killedNames() []string {
	w.t.Helper()
	idx, err := sessionindex.Read(w.dir)
	if err != nil {
		w.t.Fatal(err)
	}
	var names []string
	for _, k := range idx.Killed() {
		names = append(names, k.Entry.Name)
	}
	return names
}

// lookFor has the saver look for killed sessions past their time every hour for
// d, and returns how many it deleted.
func (w *world) lookFor(d time.Duration) (deleted int) {
	w.t.Helper()
	for range d / look {
		w.clock.at = w.clock.at.Add(look)
		n, err := w.saver.DeletePast()
		if err != nil {
			w.t.Fatalf("DeletePast: %v", err)
		}
		deleted += n
	}
	return deleted
}

// assertAPIKept holds api killed and kept, with what it goes back to.
func assertAPIKept(t *testing.T, w *world, file string) {
	t.Helper()
	if got := w.killedNames(); !slices.Equal(got, []string{"api"}) {
		t.Errorf("killed = %v, want api", got)
	}
	if _, ok := w.read(file); !ok {
		t.Error("its transcript is gone")
	}
	if got := hookKeys(t, w.hooks); !slices.Equal(got, []string{"api", "web"}) {
		t.Errorf("sessions with a resume command = %v, want api's kept", got)
	}
}

func TestDeletePast(t *testing.T) {
	t.Run("a killed session goes with all it owned, at the second look to find its week up", func(t *testing.T) {
		w, file := killedWorld(t)
		if err := state.Hydrating.Set(w.dir, "api"); err != nil {
			t.Fatal(err)
		}

		if n := w.lookFor(week); n != 0 {
			t.Fatalf("deleted %d by the look that first finds its week up, want none yet", n)
		}
		assertAPIKept(t, w, file)

		if n := w.lookFor(look); n != 1 {
			t.Errorf("deleted %d at the look after, want 1", n)
		}
		if got := w.killedNames(); len(got) != 0 {
			t.Errorf("killed = %v, want none", got)
		}
		if _, ok := w.read(file); ok || state.Hydrating.Raised(w.dir, "api") {
			t.Error("its transcript or its flag is left")
		}
		if got := hookKeys(t, w.hooks); !slices.Equal(got, []string{"web"}) {
			t.Errorf("sessions with a resume command = %v, want web's alone", got)
		}
		if got := w.names(); !slices.Equal(got, []string{"web"}) {
			t.Errorf("entries = %v, want web left", got)
		}
	})

	t.Run("a clock set forward a year, and put right by the next look, deletes nothing", func(t *testing.T) {
		w, file := killedWorld(t)
		w.lookFor(3 * look)
		w.clock.at = w.clock.at.Add(365 * 24 * time.Hour)
		n := w.lookFor(look)
		w.clock.at = w.clock.at.Add(-365 * 24 * time.Hour)
		if n += w.lookFor(24 * look); n != 0 {
			t.Errorf("deleted %d, want none", n)
		}
		assertAPIKept(t, w, file)
	})

	t.Run("a clock set back keeps it for longer, never for less", func(t *testing.T) {
		w, file := killedWorld(t)
		w.clock.at = w.clock.at.Add(-30 * 24 * time.Hour)
		if n := w.lookFor(2 * week); n != 0 {
			t.Errorf("deleted %d, want none", n)
		}
		assertAPIKept(t, w, file)
	})

	t.Run("one opened and killed again since the first look has its own week", func(t *testing.T) {
		w, file := killedWorld(t)
		w.lookFor(week)
		w.update(func(idx *sessionindex.Index) {
			k, _ := idx.LookupKilled("api")
			idx.Reopen(k)
			idx.Kill(k.Entry, w.clock.now())
		})
		if n := w.lookFor(week - look); n != 0 {
			t.Errorf("deleted %d, want none", n)
		}
		assertAPIKept(t, w, file)
	})

	t.Run("one opened as the look that would delete it begins is left", func(t *testing.T) {
		w, file := killedWorld(t)
		w.lookFor(week)
		w.update(func(idx *sessionindex.Index) {
			k, _ := idx.LookupKilled("api")
			idx.Reopen(k)
		})
		if n := w.lookFor(2 * look); n != 0 {
			t.Errorf("deleted %d, want none", n)
		}
		if _, ok := w.read(file); !ok || !slices.Equal(hookKeys(t, w.hooks), []string{"api", "web"}) {
			t.Error("what it goes back to is gone")
		}
	})

	t.Run("an index that can't be read deletes nothing, and says so", func(t *testing.T) {
		w, _ := killedWorld(t)
		if err := os.WriteFile(sessionindex.Path(w.dir), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		if n, err := w.saver.DeletePast(); err == nil || n != 0 {
			t.Errorf("DeletePast = %d, %v; want its error", n, err)
		}
	})

	t.Run("one it can't delete yet goes at the look after", func(t *testing.T) {
		w, _ := killedWorld(t)
		w.lookFor(week)
		w.clock.at = w.clock.at.Add(look)
		w.unwritable(func() {
			if n, err := w.saver.DeletePast(); err == nil || n != 0 {
				t.Errorf("DeletePast = %d, %v; want its error", n, err)
			}
		})
		if n := w.lookFor(look); n != 1 {
			t.Errorf("deleted %d, want it at last", n)
		}
	})
}

// No entry names its files, and nothing lists it, for as long as it is kept.
func TestPoll_KeepsWhatAKilledSessionOwns(t *testing.T) {
	w, file := killedWorld(t)
	w.age(file, 90*24*time.Hour)
	w.poll()
	for range 60 {
		w.after(24 * time.Hour)
	}
	assertAPIKept(t, w, file)
}

// A listing taken before the kill, answered by a daemon that has yet to go, is all a
// poll needs to make an entry of a session that has none.
func TestPoll_NeverMakesAKilledSessionAnEntryAgain(t *testing.T) {
	w, file := killedWorld(t)
	w.fake.Add(backend.Session{Name: "api", Answered: true, Dir: "/srv/api", PID: 4000, Created: w.thisBoot(0)})
	w.fake.SetHistory("api", []byte("later\r\n"))

	w.pollFor(time.Minute)

	if got := w.names(); !slices.Equal(got, []string{"web"}) {
		t.Errorf("entries = %v, want no claim of the killed session", got)
	}
	assertAPIKept(t, w, file)
	if vt, _ := w.read(file); vt != "$ make\r\n" {
		t.Errorf("transcript = %q, want the one it was killed with", vt)
	}

	w.fake.Add(backend.Session{Name: "api", Answered: true, Dir: "/srv/api", PID: 9000, Created: w.thisBoot(30)})
	w.poll()

	if e, ok := w.entry("api"); !ok || e.PID != 9000 || len(w.killedNames()) != 0 {
		t.Errorf("entry = %+v (%v), killed %v; want a new session of the name its own, and the killed one gone", e, ok, w.killedNames())
	}
	if _, ok := w.read(file); ok {
		t.Error("the transcript of the one killed is left")
	}
	if held, _ := w.hooks.Load(hooks.ViaInternal); held["api"] != nil {
		t.Errorf("the new session has the resume command %+v, want none of the other's", held["api"])
	}
}

// Kills end any number of sessions within a moment, and a user's own close beside
// them is no crash.
func TestPoll_ACloseBesideKillsIsDroppedAsAny(t *testing.T) {
	w := newWorld(t)
	names := stageLive(w, 5)
	w.seed(entriesOf(w, names)...)
	w.poll()
	for _, name := range names[:3] {
		w.killed(w.held(name))
		w.fake.Remove(name)
	}
	w.fake.Remove(names[3])

	w.after(5 * time.Second)
	w.after(dropWait)

	if got := w.names(); !slices.Equal(got, names[4:]) {
		t.Errorf("entries = %v, want %v: %s closed, three killed", got, names[4:], names[3])
	}
	if got := w.killedNames(); !slices.Equal(got, names[:3]) {
		t.Errorf("killed = %v, want %v", got, names[:3])
	}
}
