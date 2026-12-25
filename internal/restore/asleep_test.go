package restore_test

import (
	"errors"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/commitlock"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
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

		restore.JudgeByBoot(w.r, booted.Add(30*24*time.Hour))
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
		w.r.Restore(t.Context())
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

	t.Run("a hydrating flag left up on an asleep session is lowered, so it can be opened and repaid", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, owing(thisBoot(t, "work")))
		if err := state.Hydrating.Set(w.dir, "work"); err != nil {
			t.Fatal(err)
		}
		w.eagerAlone()

		w.r.Restore(t.Context())

		if w.hydrating(t, "work") {
			t.Error("work's hydrating flag is raised still, want it lowered")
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

// liveEntry is the entry of a session of this boot, held live by the world.
func (w *world) liveEntry(t *testing.T, name string) (backend.Session, sessionindex.Entry) {
	t.Helper()
	e := thisBoot(t, name)
	s := backend.Session{Name: name, Answered: true, Dir: e.Dir, PID: e.PID, Created: e.CreatedAt}
	w.fake.Add(s)
	return s, e
}

func TestSleep(t *testing.T) {
	t.Run("it ends the session and leaves it asleep, its entry and transcript kept", func(t *testing.T) {
		w := newWorld(t)
		_, live := w.liveEntry(t, "work")
		live, transcript := w.saveTranscript(t, live)
		w.save(t, live)

		if err := w.r.Sleep(t.Context(), "work"); err != nil {
			t.Fatalf("Sleep: %v", err)
		}

		if _, held := w.fake.Held("work"); held {
			t.Error("the session runs still, want it ended")
		}
		if got := w.keptNames(t); !slices.Equal(got, []string{"work"}) {
			t.Errorf("asleep = %v, want work", got)
		}
		if got := w.entryNamed(t, "work"); got.Label != live.Label || got.Dir != live.Dir || got.ScrollbackFile != live.ScrollbackFile {
			t.Errorf("work = %+v, want what %+v recorded", got, live)
		}
		if _, err := os.Stat(transcript); err != nil {
			t.Errorf("its transcript: %v", err)
		}
		if !w.hydrating(t, "work") {
			t.Error("its hydrating flag is down, want it up until restore lowers it, or a poll listing it live would repay its mark")
		}
	})

	t.Run("it is owed its restore, and flagged, before it ends", func(t *testing.T) {
		w := newWorld(t)
		_, live := w.liveEntry(t, "work")
		w.save(t, live)
		w.witness.killing = func(name string) {
			if !w.entryNamed(t, name).Owed || !w.hydrating(t, name) {
				t.Errorf("ended while owed = %v, flagged = %v; want both first", w.entryNamed(t, name).Owed, w.hydrating(t, name))
			}
		}

		if err := w.r.Sleep(t.Context(), "work"); err != nil {
			t.Fatalf("Sleep: %v", err)
		}
		if len(w.fake.CallsTo(backendtest.OpKill)) != 1 {
			t.Fatal("the session was never ended")
		}
	})

	t.Run("one gone already is asleep", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, thisBoot(t, "work"))

		if err := w.r.Sleep(t.Context(), "work"); err != nil {
			t.Errorf("Sleep = %v, want a session gone by then no failure", err)
		}
		if got := w.keptNames(t); !slices.Equal(got, []string{"work"}) {
			t.Errorf("asleep = %v, want work", got)
		}
	})

	t.Run("one with no entry is left running, its flag down", func(t *testing.T) {
		w := newWorld(t)
		w.liveEntry(t, "work")
		w.save(t)

		if err := w.r.Sleep(t.Context(), "work"); err == nil {
			t.Error("Sleep = nil, want a refusal: nothing would bring it back")
		}
		if _, held := w.fake.Held("work"); !held || w.hydrating(t, "work") {
			t.Errorf("running = %v, flagged = %v; want it left as it was", held, w.hydrating(t, "work"))
		}
	})

	// A kill nobody answered in time may still land, whatever the session does
	// meanwhile.
	t.Run("one whose kill failed stays owed and flagged, so one that lands late still leaves it asleep", func(t *testing.T) {
		w := newWorld(t)
		listed, live := w.liveEntry(t, "work")
		w.save(t, live)
		w.fake.Fail(backendtest.OpKill, backend.ErrTimeout)

		if err := w.r.Sleep(t.Context(), "work"); !errors.Is(err, backend.ErrTimeout) {
			t.Errorf("Sleep = %v, want the kill's failure", err)
		}

		if !w.hydrating(t, "work") {
			t.Error("its hydrating flag is down, want it left up for a bootstrap's sweep to judge")
		}
		// An older saver claims what it listed asking the session nothing.
		if _, err := sessionindex.Update(w.dir, "internal", func(idx *sessionindex.Index) error {
			_, err := idx.Claim("work", "", listed.Created, listed.PID, state.ClaimRule(w.dir, w.fake.ValidateName))
			return err
		}); err != nil {
			t.Fatalf("Claim: %v", err)
		}
		w.fake.Remove("work")
		if got := w.keptNames(t); !slices.Equal(got, []string{"work"}) {
			t.Errorf("asleep once the kill landed = %v, want work: a poll's claim before it repaid the mark", got)
		}
	})

	t.Run("one that can't be marked keeps a flag up already, left by a kill that may still land", func(t *testing.T) {
		w := newWorld(t)
		_, live := w.liveEntry(t, "work")
		w.save(t, live)
		w.fake.Fail(backendtest.OpKill, backend.ErrTimeout)
		if err := w.r.Sleep(t.Context(), "work"); !errors.Is(err, backend.ErrTimeout) {
			t.Fatalf("Sleep = %v, want the kill's failure", err)
		}
		commitlock.HoldForTest(t, w.dir)
		commitlock.SetTimeoutForTest(t, 20*time.Millisecond)

		if err := w.r.Sleep(t.Context(), "work"); !errors.Is(err, commitlock.ErrHeld) {
			t.Fatalf("Sleep = %v, want the mark's failure", err)
		}

		if !w.hydrating(t, "work") {
			t.Error("its hydrating flag is down, want it left as it was found, or a poll would repay the first mark")
		}
	})
}
