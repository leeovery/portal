package restore_test

import (
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

func (w *world) markOwed(t *testing.T) {
	t.Helper()
	if err := w.r.MarkOwed(t.Context()); err != nil {
		t.Fatalf("MarkOwed: %v", err)
	}
}

func (w *world) savedIndex(t *testing.T) *sessionindex.Index {
	t.Helper()
	idx, err := sessionindex.Read(w.dir)
	if err != nil {
		t.Fatalf("read the index: %v", err)
	}
	return &idx
}

func (w *world) update(t *testing.T, fn func(*sessionindex.Index)) {
	t.Helper()
	if _, err := sessionindex.Update(w.dir, "internal", func(idx *sessionindex.Index) error { fn(idx); return nil }); err != nil {
		t.Fatalf("Update: %v", err)
	}
}

// run has a session named name running in idx, made this boot, as opening or
// making one does.
func run(t *testing.T, idx *sessionindex.Index, name string) {
	t.Helper()
	if _, err := idx.Claim(name, "", booted.Add(time.Hour), 77, sessionindex.NewRule(booted, nil)); err != nil {
		t.Fatalf("claim %s: %v", name, err)
	}
}

// saverSaw has a saver last see the sessions at at.
func (w *world) saverSaw(t *testing.T, at time.Time) {
	t.Helper()
	if err := state.SaverSaw(w.dir, at); err != nil {
		t.Fatal(err)
	}
}

// assertStop checks when the last stop was and whether the machine restarted,
// and that it took just the sessions named.
func (w *world) assertStop(t *testing.T, at time.Time, restarted bool, took ...string) {
	t.Helper()
	idx := w.savedIndex(t)
	stop := idx.Stop()
	if !stop.At.Equal(at) || stop.Restarted != restarted || stop.To.IsZero() {
		t.Errorf("the last stop is %+v, want it at %v, a restart %v", stop, at, restarted)
	}
	var got []string
	for _, e := range idx.Entries() {
		if stop.Took(e) {
			got = append(got, e.Name)
		}
	}
	if !slices.Equal(got, took) {
		t.Errorf("it took %q, want %q", got, took)
	}
}

func snoozedAt(e sessionindex.Entry, at time.Time) sessionindex.Entry {
	e.Owed, e.Asleep = true, sessionindex.Asleep{At: at, By: sessionindex.AsleepBySnooze}
	return e
}

func stoppedAt(e sessionindex.Entry, at time.Time) sessionindex.Entry {
	e.Owed, e.Asleep = true, sessionindex.Asleep{At: at, By: sessionindex.AsleepByStop}
	return e
}

func TestMarkOwed_RecordsHowTheSessionsStopped(t *testing.T) {
	t.Run("a restart, at the time the machine started", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "work"), snoozedAt(entry(t, "nap"), saved.Add(time.Hour)))
		w.saverSaw(t, booted.Add(-time.Minute))
		w.markOwed(t)
		w.assertStop(t, booted, true, "work")
	})

	t.Run("a restart, by the sessions made before it, with no saver's word", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "work"))
		w.markOwed(t)
		w.assertStop(t, booted, true, "work")
	})

	t.Run("a logout or a crash, when a saver last saw them", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, thisBoot(t, "work"))
		seen := booted.Add(30 * time.Minute)
		w.saverSaw(t, seen)
		w.markOwed(t)
		w.assertStop(t, seen, false, "work")
	})

	t.Run("one nothing tells the time of", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, thisBoot(t, "work"))
		w.markOwed(t)
		w.assertStop(t, time.Time{}, false, "work")
	})

	t.Run("a machine that says nothing of when it started", func(t *testing.T) {
		w := newWorld(t)
		restore.JudgeByBoot(w.r, time.Time{})
		w.save(t, entry(t, "work"))
		w.saverSaw(t, booted)
		w.markOwed(t)
		w.assertStop(t, booted, false, "work")
	})

	t.Run("a restart that stopped none, all being asleep", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, snoozedAt(entry(t, "nap"), saved.Add(time.Hour)))
		w.saverSaw(t, booted.Add(-time.Minute))
		w.markOwed(t)
		w.assertStop(t, booted, true)
	})

	t.Run("nothing on a first run, with nothing saved", func(t *testing.T) {
		w := newWorld(t)
		w.markOwed(t)
		if stop := w.savedIndex(t).Stop(); stop != (sessionindex.Stop{}) {
			t.Errorf("recorded %+v, want no stop", stop)
		}
	})

	t.Run("nothing where only the saver ended", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, snoozedAt(thisBoot(t, "nap"), booted.Add(time.Minute)))
		w.saverSaw(t, booted.Add(30*time.Minute))
		w.markOwed(t)
		if stop := w.savedIndex(t).Stop(); stop != (sessionindex.Stop{}) {
			t.Errorf("recorded %+v, want no stop: no session ended", stop)
		}
	})
}

// A bootstrap cut short leaves no saver for the next, which finishes the same
// stop with whatever has ended meanwhile.
func TestMarkOwed_FinishesAStopABootstrapWasCutShortOver(t *testing.T) {
	w := newWorld(t)
	w.save(t, entry(t, "work"))
	w.markOwed(t)

	w.update(t, func(idx *sessionindex.Index) { run(t, idx, "agent") })
	w.clock = w.clock.Add(time.Minute)
	w.markOwed(t)

	w.assertStop(t, booted, true, "work", "agent")
}

func TestMarkOwed_AfterAnotherStop(t *testing.T) {
	nextBoot := booted.Add(24 * time.Hour)
	restart := func(w *world) {
		restore.JudgeByBoot(w.r, nextBoot)
		w.clock = nextBoot.Add(time.Hour)
	}

	t.Run("a restart takes those opened since the last, and tells of itself", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "left"), entry(t, "opened"))
		w.markOwed(t)
		w.update(t, func(idx *sessionindex.Index) {
			idx.TellStop()
			run(t, idx, "opened")
		})
		w.saverSaw(t, nextBoot.Add(-time.Minute))
		restart(w)
		w.markOwed(t)
		w.assertStop(t, nextBoot, true, "opened")
		if w.savedIndex(t).Stop().Told {
			t.Error("the restart is told of already, want it told of afresh")
		}
	})

	t.Run("a restart before any was opened leaves none it stopped", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "work"))
		w.markOwed(t)
		w.saverSaw(t, booted.Add(2*time.Hour))
		restart(w)
		w.markOwed(t)
		w.assertStop(t, nextBoot, true)
	})

	t.Run("a crash in the same boot is one of its own", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "left"), entry(t, "opened"))
		w.markOwed(t)
		w.update(t, func(idx *sessionindex.Index) { run(t, idx, "opened") })
		seen := w.clock.Add(time.Hour)
		w.saverSaw(t, seen)
		w.clock = seen.Add(time.Minute)
		w.markOwed(t)
		w.assertStop(t, seen, false, "opened")
	})
}

// A shutdown that stalls part way has the saver, still running, take the
// sessions gone for a crash and mark them stopped before it ends itself. They
// went with the rest.
func TestMarkOwed_TakesInWhatTheSaverMarkedAsTheMachineWentDown(t *testing.T) {
	w := newWorld(t)
	seen := booted.Add(-time.Minute)
	w.save(t, stoppedAt(entry(t, "early"), seen.Add(-90*time.Second)), entry(t, "last"), stoppedAt(entry(t, "long-ago"), seen.Add(-time.Hour)))
	w.saverSaw(t, seen)
	w.markOwed(t)
	w.assertStop(t, booted, true, "early", "last")
}

// A session an older build's panel held records the moment Portal ended it,
// not the restart that stopped its work, and still ran until that restart.
func TestLeftOnPanel(t *testing.T) {
	t.Run("those ended one by one ran until this boot's restart, told of already", func(t *testing.T) {
		booted := state.BootTime()
		if booted.IsZero() {
			t.Skip("this machine says nothing of when it started")
		}
		one, two := time.Now().Add(-time.Minute), time.Now()
		w := newWorld(t)
		w.save(t, stoppedAt(entry(t, "one"), one), stoppedAt(entry(t, "two"), two), snoozedAt(entry(t, "nap"), booted.Add(-time.Hour)))
		for _, at := range []time.Time{one, two} {
			w.update(t, func(idx *sessionindex.Index) { restore.LeftOnPanel(idx, at) })
		}

		idx := w.savedIndex(t)
		stop := idx.Stop()
		if !stop.At.Equal(booted) || !stop.Restarted || !stop.Told {
			t.Errorf("the last stop is %+v, want this boot's restart, told of", stop)
		}
		for _, e := range idx.Entries() {
			if want := e.Name != "nap"; stop.Took(e) != want {
				t.Errorf("it took %s = %v, want %v", e.Name, !want, want)
			}
		}
	})

	t.Run("they join the stop already recorded this boot, untold as it was", func(t *testing.T) {
		now := time.Now()
		was := sessionindex.Stop{At: now.Add(-time.Hour).UTC().Round(0), After: now.Add(-2 * time.Hour).UTC().Round(0), To: now.Add(-time.Second).UTC().Round(0)}
		if was.To.Before(state.BootTime()) {
			t.Skip("the machine started a moment ago")
		}
		w := newWorld(t)
		w.save(t, stoppedAt(entry(t, "work"), now))
		w.update(t, func(idx *sessionindex.Index) {
			idx.RecordStop(was)
			restore.LeftOnPanel(idx, now)
		})

		was.To = now.UTC().Round(0)
		if got := w.savedIndex(t).Stop(); got != was {
			t.Errorf("the last stop is %+v, want %+v", got, was)
		}
	})
}
