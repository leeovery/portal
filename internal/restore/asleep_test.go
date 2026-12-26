package restore_test

import (
	"errors"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/sessionindex"
)

// entries is the world's index as it stands.
func (w *world) entries(t *testing.T) []sessionindex.Entry {
	t.Helper()
	idx, err := sessionindex.Read(w.dir)
	if err != nil {
		t.Fatalf("read the index: %v", err)
	}
	return idx.Entries()
}

func (w *world) entryNamed(t *testing.T, name string) sessionindex.Entry {
	t.Helper()
	entries := w.entries(t)
	i := slices.IndexFunc(entries, func(e sessionindex.Entry) bool { return e.Name == name })
	if i < 0 {
		t.Fatalf("sessions.json holds no entry %q", name)
	}
	return entries[i]
}

func TestRestore_MakesOnlyEagerSessions(t *testing.T) {
	t.Run("the others stay asleep, their entries and transcripts untouched, and the pass has nothing left", func(t *testing.T) {
		w := newWorld(t)
		before, beforeFile := w.saveTranscript(t, entry(t, "before"))
		owed, owedFile := w.saveTranscript(t, owing(thisBoot(t, "owed")))
		w.save(t, before, entry(t, "agent"), owed)
		w.eagerAlone("agent")

		res := w.r.Restore(t.Context())

		if !slices.Equal(w.witness.asked, []string{"agent"}) {
			t.Errorf("Create asked for %v, want agent alone", w.witness.asked)
		}
		if res.Restored != 1 || res.Failed != 0 || res.IndexErr != nil || res.ListErr != nil {
			t.Errorf("Restore = %+v, want one restored and nothing left to do", res)
		}
		if got := w.keptNames(t); !slices.Equal(got, []string{"before", "owed"}) {
			t.Errorf("asleep = %v, want before and owed", got)
		}
		for _, was := range []sessionindex.Entry{before, owed} {
			if got := w.entryNamed(t, was.Name); !got.CreatedAt.Equal(was.CreatedAt) || got.PID != was.PID || got.Owed != was.Owed ||
				got.Label != was.Label || got.Dir != was.Dir || got.ScrollbackFile != was.ScrollbackFile {
				t.Errorf("%s = %+v, want %+v untouched", was.Name, got, was)
			}
			if w.hydrating(t, was.Name) {
				t.Errorf("%s's hydrating flag is raised, want only a session being made flagged", was.Name)
			}
		}
		for _, file := range []string{beforeFile, owedFile} {
			if _, err := os.Stat(file); err != nil {
				t.Errorf("a transcript is gone: %v", err)
			}
		}
	})

	t.Run("they are asleep still after another boot, and after a bootstrap that found no saver", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "before"), thisBoot(t, "today"))
		w.eagerAlone()

		w.r.Restore(t.Context())
		if got := w.keptNames(t); !slices.Equal(got, []string{"before"}) {
			t.Fatalf("asleep = %v, want before alone, today's session having ended under a saver", got)
		}
		if err := w.r.MarkOwed(t.Context()); err != nil {
			t.Fatalf("MarkOwed: %v", err)
		}
		w.r.Restore(t.Context())
		if got := w.keptNames(t); !slices.Equal(got, []string{"before", "today"}) {
			t.Fatalf("asleep = %v, want both once no saver saw them end", got)
		}

		restore.JudgeByBoot(w.r.Restorer, booted.Add(30*24*time.Hour))
		w.r.Restore(t.Context())
		if got := w.keptNames(t); !slices.Equal(got, []string{"before", "today"}) || len(w.witness.asked) != 0 {
			t.Errorf("asleep = %v, made %v; want both asleep still, none made", got, w.witness.asked)
		}
	})

	t.Run("resume commands that can't be read leave every session asleep, warned of once", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "agent"), entry(t, "work"))
		w.eager = func() (func(string) bool, error) { return nil, errors.New("hooks.json is locked") }

		res := w.r.Restore(t.Context())

		if len(w.witness.asked) != 0 || res.Failed != 0 {
			t.Errorf("made %v, %+v; want none made and none failed", w.witness.asked, res)
		}
		w.sink.Records().WithMessage("resume commands unreadable").AtExactLevel(slog.LevelWarn).Only(t, "the unread commands")
	})

	t.Run("a restorer given no reader leaves every session asleep", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "work"))
		r, err := restore.New(restore.Config{Backend: w.witness, StateDir: w.dir, Exe: exe})
		if err != nil {
			t.Fatal(err)
		}

		if res := r.Restore(t.Context()); res.Restored != 0 || len(w.witness.asked) != 0 {
			t.Errorf("Restore = %+v making %v, want none made", res, w.witness.asked)
		}
	})

	t.Run("the commands are read once, and not at all with nothing to restore", func(t *testing.T) {
		w := newWorld(t)
		reads := 0
		w.eager = func() (func(string) bool, error) { reads++; return everyOne, nil }

		w.save(t)
		w.r.Restore(t.Context())
		if reads != 0 {
			t.Errorf("read %d times with nothing saved, want none", reads)
		}
		w.save(t, entry(t, "agent"), entry(t, "work"))
		w.r.LookAhead(t.Context())
		reads = 0
		w.r.Restorer.Restore(t.Context())
		if reads != 1 {
			t.Errorf("read %d times, want once for the pass", reads)
		}
	})

	t.Run("the progress counts the eager ones alone", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "a"), entry(t, "agent"), entry(t, "b"), entry(t, "watch"))
		w.eagerAlone("agent", "watch")
		var seen [][2]int
		w.r.SetProgress(func(n, m int) { seen = append(seen, [2]int{n, m}) })

		w.r.Restore(t.Context())

		if want := [][2]int{{1, 2}, {2, 2}}; !slices.Equal(seen, want) {
			t.Errorf("progress = %v, want %v", seen, want)
		}
	})

	t.Run("nobody opening the sessions is said in each helper's argv, beside the rest", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "agent"))
		r, err := restore.New(restore.Config{Backend: w.witness, StateDir: w.dir, Exe: exe, Unopened: true})
		if err != nil {
			t.Fatal(err)
		}
		restore.JudgeByBoot(r, booted)

		if _, err := (looking{r}).BringBack(t.Context(), "agent"); err != nil {
			t.Fatal(err)
		}

		if got, want := w.onlyCreate(t).Command, []string{exe, "state", "hydrate", "--session", "agent", "--await-terminal", "--unopened"}; !slices.Equal(got, want) {
			t.Errorf("helper = %q, want %q", got, want)
		}
	})

	t.Run("an eager session's command waits for no terminal", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "agent"))

		w.r.Restore(t.Context())

		if got, want := w.onlyCreate(t).Command, []string{exe, "state", "hydrate", "--session", "agent"}; !slices.Equal(got, want) {
			t.Errorf("helper = %q, want %q", got, want)
		}
	})
}

// snooze ends the live session name as a snooze does: marked, then ended.
func (w *world) snooze(t *testing.T, name string) {
	t.Helper()
	live, held := w.fake.Held(name)
	if !held {
		t.Fatalf("no session %s to snooze", name)
	}
	if _, err := sessionindex.Update(w.dir, "tui", func(idx *sessionindex.Index) error {
		if !idx.Sleep(name, live.Created, live.PID, sessionindex.Asleep{At: w.clock, By: sessionindex.AsleepBySnooze}) {
			t.Errorf("no entry of %s to snooze", name)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	w.fake.Remove(name)
}

// An upgrade, or a saver that died, owes a bootstrap with no restart, so one
// comes at any time.
func TestRestore_NothingButAnOpenUndoesASnooze(t *testing.T) {
	assertAsleep := func(t *testing.T, w *world) {
		t.Helper()
		if got := w.keptNames(t); !slices.Equal(got, []string{"agent"}) || !w.entryNamed(t, "agent").Snoozed() {
			t.Errorf("asleep = %v, entry = %+v; want agent, snoozed still", got, w.entryNamed(t, "agent"))
		}
		if warnings := w.warnings(); len(warnings) > 0 {
			t.Errorf("logged %v, want no warning", warnings)
		}
	}

	t.Run("one whose resume command is eager stays asleep, beside one a stop ended, which comes back", func(t *testing.T) {
		w := newWorld(t)
		snoozed, stopped := owing(thisBoot(t, "agent")), owing(thisBoot(t, "watch"))
		snoozed.Asleep = sessionindex.Asleep{At: booted, By: sessionindex.AsleepBySnooze}
		stopped.Asleep = sessionindex.Asleep{At: booted, By: sessionindex.AsleepByStop}
		w.save(t, snoozed, stopped)
		var seen [][2]int
		w.r.SetProgress(func(n, m int) { seen = append(seen, [2]int{n, m}) })

		if res, want := w.r.Restore(t.Context()), (restore.Result{Restored: 1}); res != want {
			t.Errorf("Restore = %+v, want %+v", res, want)
		}
		if want := [][2]int{{1, 1}}; !slices.Equal(seen, want) {
			t.Errorf("progress = %v, want %v: the snoozed one is none it makes", seen, want)
		}
		if got := w.created(); !slices.Equal(got, []string{"watch"}) {
			t.Errorf("created %q, want watch alone", got)
		}
		assertAsleep(t, w)

		if brought, err := w.r.BringBack(t.Context(), "agent"); brought != restore.BroughtBack || err != nil {
			t.Errorf("BringBack = %v, %v; want an open to bring it back", brought, err)
		}
		if e := w.entryNamed(t, "agent"); e.Asleep != (sessionindex.Asleep{}) {
			t.Errorf("entry = %+v, want it asleep no more", e)
		}
	})

	t.Run("one snoozed as the bootstrap lists the sessions stays asleep", func(t *testing.T) {
		// Owed while it runs, as one whose restore never finished is.
		e := owing(thisBoot(t, "agent"))
		w := newWorld(t, backend.Session{Name: e.Name, Answered: true, Created: e.CreatedAt, PID: e.PID})
		w.save(t, e)
		w.witness.listing = func(n int) {
			if n == 1 {
				w.snooze(t, "agent")
			}
		}

		if res := w.r.Restore(t.Context()); res != (restore.Result{}) || len(w.created()) != 0 {
			t.Errorf("Restore = %+v, created %q; want nothing made", res, w.created())
		}
		assertAsleep(t, w)
	})

	t.Run("one the bootstrap made, snoozed before it is done, is not made again", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "agent"))
		w.witness.listing = func(n int) {
			if n == 2 { // the listing after the first pass
				w.snooze(t, "agent")
			}
		}

		if res, want := w.r.Restore(t.Context()), (restore.Result{Restored: 1}); res != want {
			t.Errorf("Restore = %+v, want %+v", res, want)
		}
		if got := w.created(); !slices.Equal(got, []string{"agent"}) {
			t.Errorf("created %q, want agent made once", got)
		}
		assertAsleep(t, w)
	})
}

// repaid is e, of this boot, as an older build's saver leaves the entry of a
// session put to sleep since it listed it: asleep, and owed nothing.
func repaid(e sessionindex.Entry, by sessionindex.AsleepBy) sessionindex.Entry {
	e.Owed, e.Asleep = false, sessionindex.Asleep{At: booted.Add(2 * time.Hour), By: by}
	return e
}

func TestAnEntryLeftAsleepThatIsOwedNothingComesBack(t *testing.T) {
	t.Run("it is kept, and an open brings it back", func(t *testing.T) {
		for _, by := range []sessionindex.AsleepBy{sessionindex.AsleepByStop, sessionindex.AsleepBySnooze} {
			w := newWorld(t)
			e, _ := w.saveTranscript(t, repaid(thisBoot(t, "work"), by))
			w.save(t, e)

			if got := w.keptNames(t); !slices.Equal(got, []string{"work"}) {
				t.Errorf("asleep by a %s, kept = %q, want work", by, got)
			}
			if brought, err := w.r.BringBack(t.Context(), "work"); brought != restore.BroughtBack || err != nil {
				t.Errorf("asleep by a %s, BringBack = %v, %v; want it brought back", by, brought, err)
			}
		}
	})

	t.Run("a bootstrap brings back one a stop ended, its command eager", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, repaid(thisBoot(t, "agent"), sessionindex.AsleepByStop))

		if res := w.r.Restore(t.Context()); res.Restored != 1 {
			t.Errorf("Restore = %+v, want agent made again", res)
		}
	})
}
