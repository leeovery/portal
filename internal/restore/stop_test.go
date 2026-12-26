package restore_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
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

// saverSaw has a saver last see the sessions at at, in the boot of id boot.
func (w *world) saverSaw(t *testing.T, boot string, at time.Time) {
	t.Helper()
	if err := state.SaverSaw(w.dir, state.Sighting{At: at, Boot: boot}); err != nil {
		t.Fatal(err)
	}
}

// assertNoStop checks that no stop is recorded.
func (w *world) assertNoStop(t *testing.T) {
	t.Helper()
	if stop := w.savedIndex(t).Stop(); !stop.None() {
		t.Errorf("recorded %+v, want no stop", stop)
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

// asleepBy is e owed a restore, its session left asleep at at by by.
func asleepBy(e sessionindex.Entry, by sessionindex.AsleepBy, at time.Time) sessionindex.Entry {
	e.Owed, e.Asleep = true, sessionindex.Asleep{At: at, By: by, CreatedAt: e.CreatedAt, PID: e.PID}
	return e
}

func snoozedAt(e sessionindex.Entry, at time.Time) sessionindex.Entry {
	return asleepBy(e, sessionindex.AsleepBySnooze, at)
}

func stoppedAt(e sessionindex.Entry, at time.Time) sessionindex.Entry {
	return asleepBy(e, sessionindex.AsleepByStop, at)
}

func TestMarkOwed_RecordsHowTheSessionsStopped(t *testing.T) {
	t.Run("a restart, at the time the machine started", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "work"), snoozedAt(entry(t, "nap"), saved.Add(time.Hour)))
		w.saverSaw(t, bootBefore, booted.Add(-time.Minute))
		w.markOwed(t)
		w.assertStop(t, booted, true, "work")
	})

	t.Run("a restart, the clock set back meanwhile", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "work"))
		w.saverSaw(t, bootBefore, w.clock.Add(time.Hour))
		w.markOwed(t)
		w.assertStop(t, booted, true, "work")
	})

	t.Run("a logout or a crash, when a saver last saw them", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, thisBoot(t, "work"))
		seen := booted.Add(30 * time.Minute)
		w.saverSaw(t, bootID, seen)
		w.markOwed(t)
		w.assertStop(t, seen, false, "work")
	})

	t.Run("a logout, the clock set forward since", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, thisBoot(t, "work"))
		seen := booted.Add(30 * time.Minute)
		w.saverSaw(t, bootID, seen)
		restore.JudgeByBoot(w.r.Restorer, booted.Add(24*time.Hour))
		w.clock = w.clock.Add(24 * time.Hour)
		w.markOwed(t)
		w.assertStop(t, seen, false, "work")
	})

	t.Run("a logout, the clock set back since", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, thisBoot(t, "work"))
		w.saverSaw(t, bootID, w.clock.Add(time.Hour))
		w.markOwed(t)
		w.assertStop(t, w.clock, false, "work")
	})

	t.Run("one nothing tells the time of", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "work"))
		w.markOwed(t)
		w.assertStop(t, time.Time{}, false, "work")
	})

	t.Run("a machine that says nothing of when it started", func(t *testing.T) {
		w := newWorld(t)
		restore.JudgeByBoot(w.r.Restorer, time.Time{})
		w.save(t, entry(t, "work"))
		w.saverSaw(t, bootBefore, booted)
		w.markOwed(t)
		w.assertStop(t, time.Time{}, true, "work")
	})

	t.Run("a machine that doesn't tell its boots apart", func(t *testing.T) {
		w := newWorld(t)
		restore.InBoot(w.r.Restorer, "")
		w.save(t, entry(t, "work"))
		w.saverSaw(t, bootBefore, booted)
		w.markOwed(t)
		w.assertStop(t, booted, false, "work")
	})

	t.Run("one the saver marked every session gone in, before it went", func(t *testing.T) {
		w := newWorld(t)
		seen := booted.Add(30 * time.Minute)
		w.save(t, stoppedAt(thisBoot(t, "work"), seen.Add(-time.Minute)))
		w.saverSaw(t, bootID, seen)
		w.markOwed(t)
		w.assertStop(t, seen, false, "work")
	})
}

func TestMarkOwed_RecordsNoStopWhereNothingStopped(t *testing.T) {
	t.Run("a first run, with nothing saved", func(t *testing.T) {
		w := newWorld(t)
		w.markOwed(t)
		w.assertNoStop(t)
	})

	t.Run("a restart, all asleep already", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, snoozedAt(entry(t, "nap"), saved.Add(time.Hour)))
		w.saverSaw(t, bootBefore, booted.Add(-time.Minute))
		w.markOwed(t)
		w.assertNoStop(t)
	})

	t.Run("the saver gone, all asleep already", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, snoozedAt(thisBoot(t, "nap"), booted.Add(time.Minute)))
		w.saverSaw(t, bootID, booted.Add(30*time.Minute))
		w.markOwed(t)
		w.assertNoStop(t)
	})
}

// With a session running still, the saver ended alone: one that went while none
// watched is asleep, and that is all.
func TestMarkOwed_RecordsNoStopWithASessionRunning(t *testing.T) {
	w := newWorld(t, backend.Session{Name: "work"}, backend.Session{Name: "_portal-saver"})
	w.save(t, thisBoot(t, "work"), thisBoot(t, "closed"))
	w.saverSaw(t, bootID, booted.Add(30*time.Minute))
	w.markOwed(t)
	w.assertNoStop(t)
	idx := w.savedIndex(t)
	if e, _ := idx.Lookup("closed"); !e.Owed || !e.LeftAsleep() {
		t.Errorf("the one that went is %+v, want it asleep and owed", e)
	}
	if e, _ := idx.Lookup("work"); e.Owed || e.LeftAsleep() {
		t.Errorf("the one running is %+v, want it left alone", e)
	}

	alone := newWorld(t, backend.Session{Name: "_portal-saver"})
	alone.save(t, thisBoot(t, "closed"))
	alone.markOwed(t)
	alone.assertStop(t, time.Time{}, false, "closed")
}

// A bootstrap cut short leaves no saver for the next, which finishes the same
// stop with whatever has ended meanwhile.
func TestMarkOwed_FinishesAStopABootstrapWasCutShortOver(t *testing.T) {
	w := newWorld(t)
	w.save(t, entry(t, "work"))
	w.saverSaw(t, bootBefore, booted.Add(-time.Minute))
	w.markOwed(t)

	w.update(t, func(idx *sessionindex.Index) { run(t, idx, "agent") })
	w.clock = w.clock.Add(time.Minute)
	w.markOwed(t)

	w.assertStop(t, booted, true, "work", "agent")
}

func TestMarkOwed_AfterAnotherStop(t *testing.T) {
	nextBoot := booted.Add(24 * time.Hour)
	restart := func(w *world) {
		restore.JudgeByBoot(w.r.Restorer, nextBoot)
		restore.InBoot(w.r.Restorer, "the next boot")
		w.clock = nextBoot.Add(time.Hour)
	}
	// restarted is a world whose bootstrap recorded a restart, which stopped
	// each session named.
	restarted := func(t *testing.T, names ...string) *world {
		t.Helper()
		w := newWorld(t)
		var entries []sessionindex.Entry
		for _, name := range names {
			entries = append(entries, entry(t, name))
		}
		w.save(t, entries...)
		w.saverSaw(t, bootBefore, booted.Add(-time.Minute))
		w.markOwed(t)
		return w
	}

	t.Run("a restart takes those opened since the last, and tells of itself", func(t *testing.T) {
		w := restarted(t, "left", "opened")
		w.update(t, func(idx *sessionindex.Index) {
			idx.TellStop()
			run(t, idx, "opened")
		})
		w.saverSaw(t, bootID, nextBoot.Add(-time.Minute))
		restart(w)
		w.markOwed(t)
		w.assertStop(t, nextBoot, true, "opened")
		if w.savedIndex(t).Stop().Told {
			t.Error("the restart is told of already, want it told of afresh")
		}
	})

	t.Run("a restart is one by the last stop's boot, no saver having run since", func(t *testing.T) {
		w := restarted(t, "work")
		w.update(t, func(idx *sessionindex.Index) { run(t, idx, "work") })
		if err := os.Remove(filepath.Join(w.dir, "saver-seen")); err != nil {
			t.Fatal(err)
		}
		restart(w)
		w.markOwed(t)
		w.assertStop(t, nextBoot, true, "work")
	})

	for _, told := range []bool{false, true} {
		t.Run(fmt.Sprintf("a restart before any was opened leaves the last as it was, told %v", told), func(t *testing.T) {
			w := restarted(t, "work")
			if told {
				w.update(t, func(idx *sessionindex.Index) { idx.TellStop() })
			}
			was := w.savedIndex(t).Stop()
			w.saverSaw(t, bootID, booted.Add(2*time.Hour))
			restart(w)
			w.markOwed(t)
			w.assertStop(t, booted, true, "work")
			if got := w.savedIndex(t).Stop(); got != was {
				t.Errorf("the last stop is %+v, want %+v as it stood", got, was)
			}
		})
	}

	t.Run("a crash in the same boot is one of its own", func(t *testing.T) {
		w := restarted(t, "left", "opened")
		w.update(t, func(idx *sessionindex.Index) { run(t, idx, "opened") })
		seen := w.clock.Add(time.Hour)
		w.saverSaw(t, bootID, seen)
		w.clock = seen.Add(time.Minute)
		w.markOwed(t)
		w.assertStop(t, seen, false, "opened")
	})

	t.Run("so is one with the clock set back between them", func(t *testing.T) {
		w := restarted(t, "left", "opened")
		w.update(t, func(idx *sessionindex.Index) { run(t, idx, "opened") })
		seen := w.clock.Add(-30 * time.Minute)
		w.saverSaw(t, bootID, seen)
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
	w.saverSaw(t, bootBefore, seen)
	w.markOwed(t)
	w.assertStop(t, booted, true, "early", "last")
}

// A time can read and not be written back, its zone taking it out of the years a
// record can hold. A bootstrap that failed over one would leave no saver.
func TestMarkOwed_GoesOnPastATimeThatCannotBeWritten(t *testing.T) {
	const good = `"2026-11-04T08:10:00Z"`
	stop := func(at, after, to string) string {
		return `"stop":{"at":` + at + `,"boot":"` + bootID + `","after":` + after + `,"to":` + to + `},`
	}
	for _, bad := range []string{`"0000-01-01T00:00:00+01:00"`, `"9999-12-31T23:59:59-01:00"`} {
		for member, tt := range map[string]struct{ stop, asleep string }{
			"a stop's at":        {stop(bad, good, good), ""},
			"a stop's after":     {stop(good, bad, good), ""},
			"a stop's to":        {stop(good, good, bad), ""},
			"an asleep record's": {"", `,"owed":true,"asleep":{"at":` + bad + `,"by":"stop"}`},
		} {
			t.Run(member+" of "+bad, func(t *testing.T) {
				w := newWorld(t)
				index := `{"version":2,` + tt.stop + `"sessions":[{"name":"work","created_at":` + good + `,"pid":42` + tt.asleep + `}]}`
				if err := os.WriteFile(sessionindex.Path(w.dir), []byte(index), 0o600); err != nil {
					t.Fatal(err)
				}
				w.markOwed(t)
				w.assertStop(t, time.Time{}, false, "work")
				w.update(t, func(idx *sessionindex.Index) { run(t, idx, "work") })
				w.clock = w.clock.Add(time.Minute)
				w.markOwed(t)
				w.assertStop(t, time.Time{}, false, "work")
			})
		}
	}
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
		was := sessionindex.Stop{Boot: state.BootID(), At: now.Add(-time.Hour).UTC().Round(0), After: now.Add(-2 * time.Hour).UTC().Round(0), To: now.Add(-time.Second).UTC().Round(0)}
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

	t.Run("one recorded in an earlier boot is another, whatever the clock said", func(t *testing.T) {
		if state.BootID() == "" {
			t.Skip("this machine doesn't tell its boots apart")
		}
		now := time.Now()
		w := newWorld(t)
		w.save(t, stoppedAt(entry(t, "work"), now))
		w.update(t, func(idx *sessionindex.Index) {
			idx.RecordStop(sessionindex.Stop{Boot: bootBefore, At: now.Add(-time.Hour), To: now.Add(time.Hour)})
			restore.LeftOnPanel(idx, now)
		})
		if got := w.savedIndex(t).Stop(); got.Boot != state.BootID() || !got.Restarted || !got.Told {
			t.Errorf("the last stop is %+v, want this boot's restart, told of", got)
		}
	})
}
