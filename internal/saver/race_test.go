package saver_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/commitlock"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// kill kills the session as `portal kill` does: the session first, then its
// entry, forgetting what went with it under the same lock.
func (w *world) kill(name string) {
	w.t.Helper()
	if err := w.fake.Kill(w.t.Context(), name); err != nil {
		w.t.Fatalf("Kill(%s): %v", name, err)
	}
	if _, err := sessionindex.UpdateThen(w.dir, "cli", func(idx *sessionindex.Index) error {
		idx.Remove(name)
		return nil
	}, func(outcome sessionindex.Outcome) error {
		state.Forget(w.dir, nil, "cli", outcome.Removed...)
		return nil
	}); err != nil {
		w.t.Fatalf("remove %s's entry: %v", name, err)
	}
}

// mint creates a session and claims its entry as `portal open` does,
// returning the session.
func (w *world) mint(name string) backend.Session {
	w.t.Helper()
	s, err := w.fake.Create(w.t.Context(), name, "/proj/"+name, nil)
	if err != nil {
		w.t.Fatalf("Create(%s): %v", name, err)
	}
	w.claim(s, "/proj/"+name)
	return s
}

func TestPoll_KillRaces(t *testing.T) {
	t.Run("a kill between the listing and the commit doesn't bring the session back", func(t *testing.T) {
		w := newWorld(t)
		stageCaptured(w, "the screen")
		w.race.afterList = func() { w.kill("api") }

		w.after(time.Minute)

		if got := w.names(); len(got) != 0 {
			t.Errorf("entries = %v, want api's kill to stand", got)
		}
	})

	t.Run("a kill during the capture doesn't bring the session back, nor keep what was captured", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "the screen")
		w.fake.SetHistory("api", []byte("the last screen"))
		w.race.afterHistory = func(string) { w.kill("api") }

		w.after(time.Minute)

		if got := w.names(); len(got) != 0 {
			t.Errorf("entries = %v, want api's kill to stand", got)
		}
		if got, ok := w.read(scrollbackFile(t, api)); ok {
			t.Errorf("api's scrollback = %q, want what the capture wrote removed", got)
		}
	})
}

// A kill removes only what the entry names as it lands, and a file with no
// entry left for its session waits 30 days: so nothing a session saved may be
// left unnamed for a kill to miss.
func TestPoll_AKillLeavesNothingSaved(t *testing.T) {
	saved := func(w *world) []string {
		w.t.Helper()
		files, err := os.ReadDir(state.ScrollbackDir(w.dir))
		if err != nil {
			w.t.Fatal(err)
		}
		var names []string
		for _, f := range files {
			names = append(names, f.Name())
		}
		return names
	}

	// The polls run 5 s apart from an empty first one, so a session captured
	// each minute is captured between two looks through the scrollback
	// directory, a minute apart too.
	t.Run("a session killed soon after its own transcript took the place of the one it was restored with", func(t *testing.T) {
		w := newWorld(t)
		restored := labelled(w.beforeBoot(), 1717)
		w.seed(restored)
		w.write(restored.ScrollbackFile, "the transcript restore replayed")
		w.poll()
		api := w.live("api", 1)
		w.fake.SetHistory("api", []byte("the screen since"))
		w.after(5 * time.Second)
		if e, _ := w.entry("api"); e.ScrollbackFile != scrollbackFile(t, api) {
			t.Fatalf("api = %+v, want its own transcript named", e)
		}

		w.kill("api")

		if got := saved(w); len(got) != 0 {
			t.Errorf("scrollback holds %v, want nothing of a session killed", got)
		}
	})

	t.Run("a session killed soon after its program closed", func(t *testing.T) {
		w := newWorld(t)
		w.poll()
		api := w.live("api", 1)
		for _, screen := range []string{"the main screen", inVim} {
			w.fake.SetHistory("api", []byte(screen))
			w.pollFor(time.Minute)
		}
		w.fake.SetHistory("api", []byte("the main screen"))
		w.after(5 * time.Second)
		assertSaved(w, api, "the main screen", "")

		w.kill("api")

		if got := saved(w); len(got) != 0 {
			t.Errorf("scrollback holds %v, want nothing of a session killed", got)
		}
	})

	t.Run("a session killed as a poll the shutdown cuts short captures it", func(t *testing.T) {
		w := newWorld(t)
		stageCaptured(w, "the screen")
		w.fake.SetHistory("api", []byte("the last screen"))
		ctx, cancel := context.WithCancel(t.Context())
		w.race.afterHistory = func(string) { w.kill("api"); cancel() }
		w.clock.at = w.clock.at.Add(time.Minute)

		if _, err := w.saver.Poll(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("Poll = %v, want its context's end", err)
		}

		if got := saved(w); len(got) != 0 {
			t.Errorf("scrollback holds %v, want nothing of a session killed", got)
		}
	})

	t.Run("a session killed as a flush captures it", func(t *testing.T) {
		w := newWorld(t)
		stageCaptured(w, "the screen")
		w.fake.SetHistory("api", []byte("the last screen"))
		w.race.afterHistory = func(string) { w.kill("api") }

		if got := w.flush(t.Context()); !got.Quiet() {
			t.Errorf("Flush = %+v, want nothing named", got)
		}

		if got := saved(w); len(got) != 0 {
			t.Errorf("scrollback holds %v, want nothing of a session killed", got)
		}
	})
}

func TestPoll_RenameDuringCaptureKeepsItsLabel(t *testing.T) {
	w := newWorld(t)
	api := stageCaptured(w, "first")
	w.fake.SetHistory("api", []byte("second"))
	w.race.afterHistory = func(string) {
		w.update(func(idx *sessionindex.Index) {
			if _, err := idx.Claim(api.Name, "", api.Created, api.PID, state.ClaimRule(w.dir, w.fake.ValidateName)); err != nil {
				w.t.Fatalf("Claim: %v", err)
			}
			if err := idx.SetLabel("api", "Renamed"); err != nil {
				t.Fatal(err)
			}
		})
	}

	w.after(time.Minute)

	got, _ := w.entry("api")
	if got.Label != "Renamed" || got.ScrollbackFile != scrollbackFile(t, api) {
		t.Errorf("api = %+v, want the label set during the capture beside the scrollback it named", got)
	}
	if screen, _ := w.read(got.ScrollbackFile); screen != "second" {
		t.Errorf("scrollback = %q, want the second history", screen)
	}
}

func TestPoll_MintRaces(t *testing.T) {
	t.Run("a session minted between the listing and the commit is kept as minted, never dropped", func(t *testing.T) {
		w := newWorld(t)
		w.live("api", 1)
		w.poll()
		sink := logtest.Install(t)
		var minted []backend.Session
		w.race.afterList = func() {
			for _, name := range []string{"one", "two", "three"} {
				minted = append(minted, w.mint(name))
			}
		}

		w.after(5 * time.Second)
		for range 3 {
			w.after(dropWait)
		}

		for _, s := range minted {
			want := entryOf(s)
			want.Dir, want.Cwd = "/proj/"+s.Name, s.Dir
			if got, ok := w.entry(s.Name); !ok || !sameEntry(got, want) {
				t.Errorf("%s = %+v, %v; want %+v", s.Name, got, ok, want)
			}
		}
		if held := sink.Records().Matching("sessions", "drops-held"); len(held) != 0 {
			t.Errorf("logged %d holds, want none: a listing older than a session can't show it missing", len(held))
		}
	})

	t.Run("a session made again within the second between the listing and the commit is claimed from the next listing", func(t *testing.T) {
		w := newWorld(t)
		listed := w.live("api", 1)
		again := listed
		again.PID = 4999
		w.race.afterList = func() {
			w.fake.Remove("api")
			w.fake.Add(again)
		}

		w.poll()
		if got := w.names(); len(got) != 0 {
			t.Fatalf("entries = %v, want no claim of the creation the listing showed", got)
		}

		w.after(5 * time.Second)
		want := entryOf(again)
		want.Cwd = again.Dir
		if got, _ := w.entry("api"); !sameEntry(got, want) {
			t.Errorf("api = %+v, want the creation made again %+v", got, want)
		}
	})

	t.Run("a mint replacing a session the listing showed is never replaced by that listing", func(t *testing.T) {
		w := newWorld(t)
		w.live("api", 1)
		w.poll()
		var minted backend.Session
		w.race.afterList = func() {
			w.fake.Remove("api")
			minted = w.mint("api")
		}

		w.after(5 * time.Second)

		want := entryOf(minted)
		want.Dir = "/proj/api"
		if got, _ := w.entry("api"); !sameEntry(got, want) {
			t.Errorf("api = %+v, want the minted creation's entry %+v", got, want)
		}
	})
}

func TestPoll_RestoreRaces(t *testing.T) {
	saved := func(w *world) sessionindex.Entry {
		e := labelled(w.beforeBoot(), 1717)
		w.seed(e)
		w.write(e.ScrollbackFile, "the saved transcript")
		return e
	}
	restore := func(w *world) backend.Session {
		w.raise(state.Hydrating, "api")
		s, err := w.fake.Create(w.t.Context(), "api", "/minted", nil)
		if err != nil {
			w.t.Fatalf("Create: %v", err)
		}
		return s
	}
	restored := func(w *world, read sessionindex.Entry, s backend.Session) {
		w.update(func(idx *sessionindex.Index) { idx.Restored(read, s.Created, s.PID) })
	}

	t.Run("a restore landing between the listing and the commit is honoured", func(t *testing.T) {
		w := newWorld(t)
		e := saved(w)
		var made backend.Session
		w.race.afterList = func() {
			made = restore(w)
			restored(w, e, made)
		}

		w.poll()
		for range 3 {
			w.after(dropWait)
		}

		want := e
		want.CreatedAt, want.PID, want.Cwd = made.Created, made.PID, made.Dir
		want.Owed = true
		if got, ok := w.entry("api"); !ok || !sameEntry(got, want) {
			t.Errorf("api = %+v, %v; want the restored creation %+v, owed until its helper claims it, keeping all it was saved with", got, ok, want)
		}
		if _, ok := w.read(e.ScrollbackFile); !ok {
			t.Error("the saved transcript went while the session hydrates")
		}
	})

	t.Run("a restore recorded between the listing and the commit, of a session the listing showed, is honoured", func(t *testing.T) {
		w := newWorld(t)
		e := saved(w)
		made := restore(w)
		w.race.afterList = func() { restored(w, e, made) }

		w.poll()

		want := e
		want.CreatedAt, want.PID, want.Cwd = made.Created, made.PID, made.Dir
		want.Owed = true
		if got, _ := w.entry("api"); !sameEntry(got, want) {
			t.Errorf("api = %+v, want the restored creation %+v, owed until its helper claims it, keeping all it was saved with", got, want)
		}
	})
}

func TestPoll_FlagRaisedDuringTheCaptureLeavesItUnnamed(t *testing.T) {
	w := newWorld(t)
	api := w.live("api", 1)
	w.fake.SetHistory("api", []byte("the screen"))
	w.race.afterHistory = func(string) { w.raise(state.ResumePending, "api") }

	w.poll()

	if got, _ := w.entry("api"); got.ScrollbackFile != "" {
		t.Errorf("ScrollbackFile = %q, want nothing named for a session flagged since its capture", got.ScrollbackFile)
	}
	if got, ok := w.read(scrollbackFile(t, api)); ok {
		t.Errorf("the capture = %q, want it removed, no entry naming it", got)
	}

	w.lower(state.ResumePending, "api")
	w.after(time.Minute)

	if got, _ := w.read(scrollbackFile(t, api)); got != "the screen" {
		t.Errorf("the capture once the flag went = %q, want the same history written again", got)
	}
	if got, _ := w.entry("api"); got.ScrollbackFile != scrollbackFile(t, api) {
		t.Errorf("ScrollbackFile once the flag went = %q, want the capture named", got.ScrollbackFile)
	}
}

func TestPoll_CreationChangedUnderTheLockLeavesTheCaptureUnnamed(t *testing.T) {
	w := newWorld(t)
	api := stageCaptured(w, "first")
	w.fake.SetHistory("api", []byte("the old creation's last screen"))
	var minted backend.Session
	w.race.afterHistory = func(string) {
		w.fake.Remove("api")
		minted = w.mint("api")
	}

	w.after(time.Minute)

	if got, _ := w.entry("api"); !got.CreatedAt.Equal(minted.Created) || got.ScrollbackFile != "" {
		t.Errorf("api = %+v, want the minted creation's entry, naming nothing of the old", got)
	}
	if got, ok := w.read(scrollbackFile(t, api)); ok {
		t.Errorf("the old creation's capture = %q, want it removed, no entry naming it", got)
	}
	if got := w.names(); !slices.Equal(got, []string{"api"}) {
		t.Errorf("entries = %v, want api alone", got)
	}
}

// A shutdown ends a poll's context, and sessions with it: one whose scrollback
// that poll saved may be gone when the flush asks for it again.
func TestPoll_CutShortNamesWhatItSaved(t *testing.T) {
	t.Run("a poll whose context ends between two sessions' captures names the first's", func(t *testing.T) {
		w := newWorld(t)
		api := w.live("api", 1)
		w.seed(entryOf(api), entryOf(w.live("web", 2)))
		w.fake.SetHistory("api", []byte("api's work"))
		w.fake.SetHistory("web", []byte("web's work"))
		ctx, cancel := context.WithCancel(t.Context())
		w.race.onHistory = func(_ context.Context, name string) {
			if name == "web" {
				cancel()
			}
		}

		result, err := w.saver.Poll(ctx)

		if !errors.Is(err, context.Canceled) || result.Captured != 1 {
			t.Errorf("Poll = %+v, %v; want api's capture counted, and the context's end", result, err)
		}
		w.fake.Remove("api")
		w.flush(t.Context())
		assertSaved(w, api, "api's work", "")
	})

	t.Run("a poll whose context ends while it waits for commit.lock names its captures, and claims, drops and clears nothing", func(t *testing.T) {
		w := newWorld(t)
		stageGone(w)
		w.fake.SetHistory("api", []byte(inVim))
		w.poll()
		w.live("fresh", 3)
		w.fake.SetHistory("api", []byte("api's work"))
		held := commitlock.HoldForTest(t, w.dir)
		captured := make(chan struct{})
		w.race.afterHistory = func(string) { close(captured) }
		ctx, cancel := context.WithCancel(t.Context())
		w.clock.at = w.clock.at.Add(dropWait)
		polled := make(chan error, 1)
		go func() {
			_, err := w.saver.Poll(ctx)
			polled <- err
		}()

		<-captured
		// As below, the pause makes it all but certain the cancel finds the poll
		// waiting for the lock. One it finds sooner names them all the same.
		time.Sleep(50 * time.Millisecond)
		cancel()
		_ = held.Close()

		if err := <-polled; !errors.Is(err, context.Canceled) {
			t.Errorf("Poll = %v, want its context's end", err)
		}
		assertSaved(w, w.held("api"), "api's work", inVim)
		if got, want := w.names(), []string{"api", "gone", "web"}; !slices.Equal(got, want) {
			t.Errorf("entries = %v, want %v: fresh not claimed, gone not dropped", got, want)
		}
	})

	t.Run("a poll cut short that names a restored session's own transcript removes the one it was restored with", func(t *testing.T) {
		w := newWorld(t)
		saved := labelled(w.beforeBoot(), 1717)
		w.write(saved.ScrollbackFile, "the transcript restore replayed")
		api := w.live("api", 1)
		restored := entryOf(api)
		restored.ScrollbackFile = saved.ScrollbackFile
		w.seed(restored)
		w.fake.SetHistory("api", []byte("the screen since"))
		ctx, cancel := context.WithCancel(t.Context())
		w.race.afterHistory = func(string) { cancel() }

		result, err := w.saver.Poll(ctx)

		if !errors.Is(err, context.Canceled) || result.Removed != 1 {
			t.Errorf("Poll = %+v, %v; want one file removed, and the context's end", result, err)
		}
		assertSaved(w, api, "the screen since", "")
		if _, ok := w.read(saved.ScrollbackFile); ok {
			t.Error("the transcript replaced is still there, want it removed")
		}
	})

	// The entry isn't one a kill removed: there was none as the poll began.
	t.Run("a poll cut short with sessions.json moved aside keeps what it saved", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "the screen")
		index, err := os.ReadFile(sessionindex.Path(w.dir))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(sessionindex.Path(w.dir)); err != nil {
			t.Fatal(err)
		}
		w.fake.SetHistory("api", []byte("the screen since"))
		ctx, cancel := context.WithCancel(t.Context())
		w.race.afterHistory = func(string) { cancel() }
		w.clock.at = w.clock.at.Add(time.Minute)

		if _, err := w.saver.Poll(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("Poll = %v, want its context's end", err)
		}

		w.write("sessions.json", string(index))
		assertSaved(w, api, "the screen since", "")
	})

	t.Run("a poll cut short that can't name what it saved says why", func(t *testing.T) {
		w := newWorld(t)
		w.seed(entryOf(w.live("api", 1)))
		w.fake.SetHistory("api", []byte("api's work"))
		ctx, cancel := context.WithCancel(t.Context())
		w.race.afterHistory = func(string) {
			w.write("sessions.json", "not an index")
			cancel()
		}

		result, err := w.saver.Poll(ctx)

		if err == nil || errors.Is(err, context.Canceled) || result.Captured != 0 {
			t.Errorf("Poll = %+v, %v; want nothing counted, and the unreadable index's failure", result, err)
		}
	})
}

// A shutdown cancels a poll's context, and the daemon ends a bounded time
// later: a drop must never land without the forgetting that goes with it.
func TestPoll_AShutdownNeverSplitsADropFromItsForgetting(t *testing.T) {
	t.Run("a poll with nothing saved, whose context ends while it waits for commit.lock, writes nothing", func(t *testing.T) {
		w := newWorld(t)
		gone := stageGone(w)
		w.poll()
		index, err := os.ReadFile(sessionindex.Path(w.dir))
		if err != nil {
			t.Fatal(err)
		}
		held := commitlock.HoldForTest(t, w.dir)
		listed := make(chan struct{})
		w.race.afterList = func() { close(listed) }
		ctx, cancel := context.WithCancel(t.Context())
		w.clock.at = w.clock.at.Add(dropWait)
		polled := make(chan error, 1)
		go func() {
			_, err := w.saver.Poll(ctx)
			polled <- err
		}()

		<-listed
		// Listed, the poll reaches the lock in microseconds; the pause makes it
		// all but certain the cancel finds it waiting there. One the cancel
		// finds sooner stands down before the lock, writing nothing either.
		time.Sleep(50 * time.Millisecond)
		cancel()
		_ = held.Close()

		if err := <-polled; !errors.Is(err, context.Canceled) {
			t.Errorf("Poll = %v, want it standing down for its context", err)
		}
		if got, _ := os.ReadFile(sessionindex.Path(w.dir)); !bytes.Equal(got, index) {
			t.Errorf("sessions.json = %s, want it unwritten", got)
		}
		if _, ok := w.read(gone.ScrollbackFile); !ok {
			t.Error("gone's scrollback is gone, want nothing forgotten")
		}
		if up, _ := state.ResumePending.Exists(w.dir, "gone"); !up {
			t.Error("gone's resume-pending flag is lowered, want nothing forgotten")
		}
	})

	t.Run("a poll holding commit.lock when its context ends writes, and forgets what its drop kept", func(t *testing.T) {
		w := newWorld(t)
		gone := stageGone(w)
		w.poll()
		// A session to claim, whose confirmation runs under the lock.
		w.live("fresh", 3)
		ctx, cancel := context.WithCancel(t.Context())
		w.race.onSession = func(context.Context, string) { cancel() }
		w.clock.at = w.clock.at.Add(dropWait)

		if _, err := w.saver.Poll(ctx); err != nil {
			t.Fatalf("Poll = %v, want the commit it began finished", err)
		}

		if ctx.Err() == nil {
			t.Fatal("the context never ended under the lock")
		}
		if got := w.names(); slices.Contains(got, "gone") {
			t.Errorf("entries = %v, want gone dropped", got)
		}
		if _, ok := w.read(gone.ScrollbackFile); ok {
			t.Error("gone's scrollback is kept, want it forgotten with the drop")
		}
		if up, _ := state.ResumePending.Exists(w.dir, "gone"); up {
			t.Error("gone's resume-pending flag is raised still, want it forgotten with the drop")
		}
	})
}
