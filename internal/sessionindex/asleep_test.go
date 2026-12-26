package sessionindex_test

import (
	"cmp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
)

var (
	stoppedAt = thisBoot.Add(3 * time.Hour)
	snoozedAt = thisBoot.Add(4 * time.Hour)
)

// asleepBy is e owed a restore, its session left asleep at at by by.
func asleepBy(e sessionindex.Entry, by sessionindex.AsleepBy, at time.Time) sessionindex.Entry {
	e = owed(e)
	e.Asleep = sessionindex.Asleep{At: at, By: by, CreatedAt: e.CreatedAt, PID: e.PID}
	return e
}

func snoozed(e sessionindex.Entry) sessionindex.Entry {
	return asleepBy(e, sessionindex.AsleepBySnooze, snoozedAt)
}

func stopped(e sessionindex.Entry) sessionindex.Entry {
	return asleepBy(e, sessionindex.AsleepByStop, stoppedAt)
}

func TestOwe(t *testing.T) {
	later := stoppedAt.Add(time.Hour)
	for _, tc := range []struct {
		name       string
		held, want sessionindex.Entry
		changed    bool
	}{
		{name: "it records a stop, at the time given", held: sessionindex.Entry{Name: "a"}, want: asleepBy(sessionindex.Entry{Name: "a"}, sessionindex.AsleepByStop, later), changed: true},
		{name: "an entry owed with no record of when it stopped gets one", held: owed(sessionindex.Entry{Name: "a"}), want: asleepBy(sessionindex.Entry{Name: "a"}, sessionindex.AsleepByStop, later), changed: true},
		{name: "one stopped already keeps the stop it was left by", held: stopped(sessionindex.Entry{Name: "a"}), want: stopped(sessionindex.Entry{Name: "a"})},
		{name: "one snoozed already stays snoozed, since when it was", held: snoozed(sessionindex.Entry{Name: "a"}), want: snoozed(sessionindex.Entry{Name: "a"})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			neighbour := sessionindex.Entry{Name: "b"}
			idx := sessionindex.IndexOf([]sessionindex.Entry{tc.held, neighbour})

			if got := idx.Owe("a", later); got != tc.changed {
				t.Errorf("Owe = %v, want %v: it reports whether it changed the entry", got, tc.changed)
			}
			if !sameEntries(idx.Entries(), []sessionindex.Entry{tc.want, neighbour}) {
				t.Errorf("sessions = %+v, want a as %+v beside b untouched", idx.Entries(), tc.want)
			}
		})
	}

	t.Run("a session with no entry gets none", func(t *testing.T) {
		idx := sessionindex.IndexOf(nil)
		if idx.Owe("a", later) || idx.Len() != 0 {
			t.Errorf("Owe made %+v, want nothing", idx.Entries())
		}
	})
}

func TestSleep(t *testing.T) {
	for _, tc := range []struct {
		name       string
		held, want sessionindex.Entry
		by         sessionindex.AsleepBy
		marked     bool
	}{
		{name: "it marks the session's entry owed, and by what it was left asleep", held: keeping(liveCreation, 4242), by: sessionindex.AsleepByStop, want: asleepBy(keeping(liveCreation, 4242), sessionindex.AsleepByStop, snoozedAt), marked: true},
		{name: "a session restore has yet to finish with is marked too", held: owed(keeping(liveCreation, 4242)), want: snoozed(keeping(liveCreation, 4242)), marked: true},
		{name: "another creation's entry stays as it is", held: keeping(earlierThisBoot, 1717), want: keeping(earlierThisBoot, 1717)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := sessionindex.IndexOf([]sessionindex.Entry{tc.held})

			if got := idx.Sleep("a", liveCreation, 4242, sessionindex.Asleep{At: snoozedAt, By: cmp.Or(tc.by, sessionindex.AsleepBySnooze)}); got != tc.marked {
				t.Errorf("Sleep = %v, want %v", got, tc.marked)
			}
			if got, _ := idx.Lookup("a"); !sameEntry(got, tc.want) {
				t.Errorf("entry = %+v, want %+v", got, tc.want)
			}
		})
	}

	t.Run("a session with no entry gets none", func(t *testing.T) {
		idx := sessionindex.IndexOf(nil)
		if idx.Sleep("a", liveCreation, 4242, sessionindex.Asleep{At: snoozedAt, By: sessionindex.AsleepBySnooze}) || idx.Len() != 0 {
			t.Errorf("Sleep made %+v, want nothing: the entry may have gone to a kill", idx.Entries())
		}
	})
}

func TestWake(t *testing.T) {
	judged := ruleRestoring()
	for _, tc := range []struct {
		name       string
		held, want sessionindex.Entry
		rule       sessionindex.Rule
		woken      bool
	}{
		{name: "it takes back the mark and the restore owed with it", held: snoozed(keeping(liveCreation, 4242)), rule: judged, want: keeping(liveCreation, 4242), woken: true},
		{name: "a restore its helper hasn't finished stays owed", held: snoozed(keeping(liveCreation, 4242)), rule: judged.ReadingHydrating(hydrating("a")), want: owed(keeping(liveCreation, 4242)), woken: true},
		{name: "a snooze still under way stands", held: snoozed(keeping(liveCreation, 4242)), rule: judged.ReadingSnoozing(hydrating("a")), want: snoozed(keeping(liveCreation, 4242))},
		{name: "another session's snooze under way holds nothing", held: snoozed(keeping(liveCreation, 4242)), rule: judged.ReadingSnoozing(hydrating("b")), want: keeping(liveCreation, 4242), woken: true},
		{name: "one recorded as stopped is taken back too", held: stopped(keeping(liveCreation, 4242)), rule: judged, want: keeping(liveCreation, 4242), woken: true},
		{name: "one not left asleep stays owed its restore", held: owed(keeping(liveCreation, 4242)), rule: judged, want: owed(keeping(liveCreation, 4242))},
		{name: "another creation's snooze stands", held: snoozed(keeping(earlierThisBoot, 1717)), rule: judged, want: snoozed(keeping(earlierThisBoot, 1717))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := sessionindex.IndexOf([]sessionindex.Entry{tc.held})

			if got := idx.Wake("a", liveCreation, 4242, tc.rule); got != tc.woken {
				t.Errorf("Wake = %v, want %v", got, tc.woken)
			}
			if got, _ := idx.Lookup("a"); !sameEntry(got, tc.want) {
				t.Errorf("entry = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// Whatever claims a session as it was before it ended, a hook set, a rename or
// its own helper, leaves the entry to come back from.
func TestAnEntryLeftAsleepOutlastsAClaimOfTheSessionThatEnded(t *testing.T) {
	for _, asleep := range []sessionindex.Entry{snoozed(keeping(liveCreation, 4242)), stopped(keeping(liveCreation, 4242))} {
		t.Run(string(asleep.Asleep.By), func(t *testing.T) {
			idx := sessionindex.IndexOf([]sessionindex.Entry{asleep})

			if changed, err := idx.Claim("a", "/a", liveCreation, 4242, ruleRestoring()); changed || err != nil {
				t.Errorf("Claim = %v, %v; want nothing changed", changed, err)
			}
			if idx.Hydrated("a", liveCreation, 4242) {
				t.Error("Hydrated = true, want nothing changed: the session is ending")
			}
			if got, _ := idx.Lookup("a"); !sameEntry(got, asleep) {
				t.Errorf("entry = %+v, want it asleep still", got)
			}
		})
	}
}

func TestComingBackClearsWhenItWasLeftAsleep(t *testing.T) {
	remade := liveCreation.Add(time.Hour)
	for _, held := range []sessionindex.Entry{snoozed(keeping(liveCreation, 4242)), stopped(keeping(liveCreation, 4242))} {
		for name, back := range map[string]struct {
			do   func(t *testing.T, idx *sessionindex.Index)
			want sessionindex.Entry
		}{
			"made again by restore, it is owed until its helper finishes": {
				do:   func(_ *testing.T, idx *sessionindex.Index) { idx.Restored(held, remade, 5151) },
				want: owed(keeping(remade, 5151)),
			},
			"made again and finished by its helper": {
				do: func(t *testing.T, idx *sessionindex.Index) {
					idx.Restored(held, remade, 5151)
					if !idx.Hydrated("a", remade, 5151) {
						t.Error("Hydrated = false, want the restore finished")
					}
				},
				want: keeping(remade, 5151),
			},
			"made again by someone else, and claimed": {
				do:   func(t *testing.T, idx *sessionindex.Index) { claimFor(t, idx, "a", "/a", remade, 5151) },
				want: keeping(remade, 5151),
			},
		} {
			t.Run(string(held.Asleep.By)+", "+name, func(t *testing.T) {
				idx := sessionindex.IndexOf([]sessionindex.Entry{held})
				back.do(t, &idx)
				if got, _ := idx.Lookup("a"); !sameEntry(got, back.want) {
					t.Errorf("entry = %+v, want %+v", got, back.want)
				}
			})
		}
	}
}

func TestAsleepIsStoredWithTheEntry(t *testing.T) {
	entries := []sessionindex.Entry{snoozed(sessionindex.Entry{Name: "a", CreatedAt: liveCreation, PID: 4242}), stopped(sessionindex.Entry{Name: "b"}), {Name: "c"}}
	data, err := sessionindex.Encode(sessionindex.IndexOf(entries))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`{"at":"2026-11-04T12:00:00Z","by":"snooze","created_at":"2026-11-04T10:00:00Z","pid":4242}`, `{"at":"2026-11-04T11:00:00Z","by":"stop"}`} {
		if !strings.Contains(strings.Join(strings.Fields(string(data)), ""), want) {
			t.Errorf("sessions.json = %s, want it to hold %s", data, want)
		}
	}
	idx, err := sessionindex.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := idx.Entries(); !slices.Equal(got, entries) {
		t.Errorf("read back %+v, want %+v", got, entries)
	}
}

// repaidByAnotherBuild is e as a saver that knows nothing of sleep leaves it:
// owed no more, and recorded as left asleep still.
func repaidByAnotherBuild(e sessionindex.Entry) sessionindex.Entry {
	e.Owed = false
	return e
}

// 1.1.5's saver polls on until an upgrade replaces it, and repays the entry of a
// session it listed before the session was put to sleep.
func TestAnEntryLeftAsleepIsOwed(t *testing.T) {
	for _, asleep := range []sessionindex.Entry{stopped(keeping(liveCreation, 4242)), snoozed(keeping(liveCreation, 4242))} {
		t.Run("a "+string(asleep.Asleep.By)+"'s reads as owed, whatever its owed member says", func(t *testing.T) {
			dir := t.TempDir()
			seedIndex(t, dir, repaidByAnotherBuild(asleep), sessionindex.Entry{Name: "b"})

			idx, err := sessionindex.Read(dir)
			if err != nil {
				t.Fatal(err)
			}
			if want := []sessionindex.Entry{asleep, {Name: "b"}}; !sameEntries(idx.Entries(), want) {
				t.Errorf("read %+v, want %+v", idx.Entries(), want)
			}
		})

		t.Run("a "+string(asleep.Asleep.By)+"'s is put right by the next update, whatever that changes", func(t *testing.T) {
			dir := t.TempDir()
			seedIndex(t, dir, repaidByAnotherBuild(asleep))

			if _, err := sessionindex.Update(dir, "cli", func(*sessionindex.Index) error { return nil }); err != nil {
				t.Fatal(err)
			}

			if saved := string(readFile(t, dir)); !strings.Contains(strings.Join(strings.Fields(saved), ""), `"owed":true`) {
				t.Errorf("sessions.json = %s, want its entry owed there too, for a saver that reads nothing else", saved)
			}
		})
	}

	t.Run("its session made again by someone else keeps what it was saved with", func(t *testing.T) {
		dir, remade := t.TempDir(), liveCreation.Add(time.Hour)
		seedIndex(t, dir, repaidByAnotherBuild(stopped(keeping(liveCreation, 4242))))

		outcome, err := sessionindex.Update(dir, "cli", func(idx *sessionindex.Index) error {
			claimFor(t, idx, "a", "/a", remade, 5151)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		idx, err := sessionindex.Read(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := idx.Lookup("a"); !sameEntry(got, keeping(remade, 5151)) || len(outcome.Dropped()) != 0 {
			t.Errorf("entry = %+v, dropped %+v; want its label and scrollback kept, and nothing dropped", got, outcome.Dropped())
		}
	})
}

// madeAgainByAnotherBuild is a's entry as a build that knows nothing of sleep
// leaves it, having made its session again: the new creation's, and with it
// still the record of the one left asleep before, its flag a snooze's.
func madeAgainByAnotherBuild(created time.Time, pid int) sessionindex.Entry {
	e := owed(keeping(created, pid))
	e.Asleep = stopped(keeping(liveCreation, 4242)).Asleep
	e.Asleep.Flagged = true
	return e
}

// A terminal still running 1.1.5 after an upgrade opens a sleeping session, or
// its saver adopts one, and carries the record along as a member it doesn't
// know.
func TestARecordOfAnotherCreationSaysNothing(t *testing.T) {
	remade := liveCreation.Add(time.Hour)
	for name, made := range map[string]struct {
		created time.Time
		pid     int
	}{
		"made since":                      {remade, 5151},
		"made in the second it was ended": {liveCreation, 5151},
	} {
		t.Run("its session, "+name+", is asleep no more, and owed what its restore owes it", func(t *testing.T) {
			dir := t.TempDir()
			held := madeAgainByAnotherBuild(made.created, made.pid)
			finished := repaidByAnotherBuild(held)
			finished.Name = "b"
			seedIndex(t, dir, held, finished)

			idx, err := sessionindex.Read(dir)
			if err != nil {
				t.Fatal(err)
			}

			want := []sessionindex.Entry{owed(keeping(made.created, made.pid)), keeping(made.created, made.pid)}
			want[1].Name = "b"
			if !sameEntries(idx.Entries(), want) {
				t.Errorf("read %+v, want %+v", idx.Entries(), want)
			}
			if !idx.Hydrated("a", made.created, made.pid) {
				t.Error("Hydrated = false, want its helper to finish its restore")
			}
		})
	}

	t.Run("the next update forgets it, whatever that changes", func(t *testing.T) {
		dir := t.TempDir()
		seedIndex(t, dir, madeAgainByAnotherBuild(remade, 5151))

		if _, err := sessionindex.Update(dir, "cli", func(*sessionindex.Index) error { return nil }); err != nil {
			t.Fatal(err)
		}

		if saved := string(readFile(t, dir)); strings.Contains(saved, `"asleep"`) || !strings.Contains(saved, `"owed"`) {
			t.Errorf("sessions.json = %s, want the record gone, and the restore owed still", saved)
		}
	})

	t.Run("one of an entry whose creation was never recorded is its own", func(t *testing.T) {
		dir := t.TempDir()
		held := stopped(sessionindex.Entry{Name: "a"})
		seedIndex(t, dir, held)

		idx, err := sessionindex.Read(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := idx.Lookup("a"); !sameEntry(got, held) {
			t.Errorf("entry = %+v, want it asleep still, %+v", got, held)
		}
	})
}
