package saver_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

func TestFlush(t *testing.T) {
	t.Run("it writes and names the sessions whose history changed since the poll that saved it, and only those", func(t *testing.T) {
		w := newWorld(t)
		api, web := w.live("api", 1), w.live("web", 2)
		w.fake.SetHistory("api", []byte("api's first screen"))
		w.fake.SetHistory("web", []byte("web's screen"))
		w.poll()
		webInfo, err := os.Stat(w.path(scrollbackFile(t, web)))
		if err != nil {
			t.Fatal(err)
		}
		w.fake.SetHistory("api", []byte("api's last screen"))

		mark := w.mark()
		got := w.flush(t.Context())

		if got != (saver.Result{Captured: 1}) {
			t.Errorf("Flush = %+v, want api alone captured", got)
		}
		if asked := slices.Sorted(slices.Values(historyAsked(w, mark))); !slices.Equal(asked, []string{"api", "web"}) {
			t.Errorf("History asked %v, want every session asked the instant after the poll, a minute's spacing or not", asked)
		}
		if content, _ := w.read(scrollbackFile(t, api)); content != "api's last screen" {
			t.Errorf("api's scrollback = %q, want its last screen", content)
		}
		if e, _ := w.entry("api"); e.ScrollbackFile != scrollbackFile(t, api) {
			t.Errorf("api's ScrollbackFile = %q, want its capture named", e.ScrollbackFile)
		}
		if info, err := os.Stat(w.path(scrollbackFile(t, web))); err != nil || !info.ModTime().Equal(webInfo.ModTime()) {
			t.Errorf("web's scrollback was written again (%v), want an unchanged history left as it was", err)
		}
	})

	t.Run("it saves the screen of a session gone full-screen, its transcript untouched", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "the main screen")
		w.fake.SetHistory("api", []byte(inVim))

		if got := w.flush(t.Context()); got != (saver.Result{Captured: 1}) {
			t.Errorf("Flush = %+v, want the screen captured", got)
		}

		assertSaved(w, api, "the main screen", inVim)
	})

	t.Run("it saves a changed screen", func(t *testing.T) {
		w := newWorld(t)
		api := stageInVim(w)
		w.fake.SetHistory("api", []byte(inVim+"later"))

		w.flush(t.Context())

		assertSaved(w, api, "the main screen", inVim+"later")
	})

	// A shutdown SIGTERMs the program too, which may leave the alternate
	// screen before the flush looks.
	t.Run("it leaves the screen named for a session it finds back on its main screen", func(t *testing.T) {
		w := newWorld(t)
		api := stageInVim(w)

		w.fake.SetHistory("api", []byte("the main screen"))
		if got := w.flush(t.Context()); !got.Quiet() {
			t.Errorf("Flush = %+v, want nothing done for a transcript unchanged", got)
		}
		assertSaved(w, api, "the main screen", inVim)

		w.fake.SetHistory("api", []byte("its last words"))
		w.flush(t.Context())
		assertSaved(w, api, "its last words", inVim)
	})

	t.Run("it claims, drops and removes nothing", func(t *testing.T) {
		w := newWorld(t)
		stray := stageWork(w)
		index, err := os.ReadFile(sessionindex.Path(w.dir))
		if err != nil {
			t.Fatal(err)
		}

		mark := w.mark()
		got := w.flush(t.Context())

		if got != (saver.Result{Captured: 1}) {
			t.Errorf("Flush = %+v, want kept's changed history alone captured", got)
		}
		if after, _ := os.ReadFile(sessionindex.Path(w.dir)); !bytes.Equal(after, index) {
			t.Errorf("sessions.json became %s, want gone kept, newcomer unclaimed and kept's file named as it was", after)
		}
		if asked := historyAsked(w, mark); !slices.Equal(asked, []string{"kept"}) {
			t.Errorf("History asked %v, want kept alone, newcomer having no entry to name its file in", asked)
		}
		if _, ok := w.read(stray); !ok {
			t.Error("the file no entry names was removed")
		}
		if content, _ := w.read(scrollbackFile(t, w.held("kept"))); content != "second screen" {
			t.Errorf("kept's scrollback = %q, want its second screen", content)
		}
	})

	t.Run("it skips a session Portal is restoring", func(t *testing.T) {
		for _, flag := range []state.SessionFlag{state.Hydrating, state.ResumePending} {
			t.Run(string(flag), func(t *testing.T) {
				w := newWorld(t)
				api := stageCaptured(w, "the saved screen")
				w.fake.SetHistory("api", []byte("the panel"))
				w.raise(flag, "api")

				mark := w.mark()
				got := w.flush(t.Context())

				if asked := historyAsked(w, mark); len(asked) != 0 || !got.Quiet() {
					t.Errorf("Flush = %+v asking %v, want nothing asked of a flagged session", got, asked)
				}
				if content, _ := w.read(scrollbackFile(t, api)); content != "the saved screen" {
					t.Errorf("api's scrollback = %q, want the saved screen kept", content)
				}
			})
		}
	})

	t.Run("it skips a session the last poll found flagged, whose panel may still be on the screen", func(t *testing.T) {
		w := newWorld(t)
		api := w.live("api", 1)
		w.fake.SetHistory("api", []byte(panel))
		w.raise(state.ResumePending, "api")
		w.poll()
		w.lower(state.ResumePending, "api")

		mark := w.mark()
		got := w.flush(t.Context())

		if asked := historyAsked(w, mark); len(asked) != 0 || !got.Quiet() {
			t.Errorf("Flush = %+v asking %v, want nothing asked", got, asked)
		}
		assertSaved(w, api, "", "")
	})

	t.Run("it names nothing for a session flagged since its capture, so the next writes the same history again", func(t *testing.T) {
		w := newWorld(t)
		stageCaptured(w, "first")
		w.fake.SetHistory("api", []byte("second"))
		w.race.afterHistory = func(string) { w.raise(state.ResumePending, "api") }

		if got := w.flush(t.Context()); !got.Quiet() {
			t.Errorf("Flush = %+v, want nothing named for a session flagged since its capture", got)
		}

		w.lower(state.ResumePending, "api")
		if got := w.flush(t.Context()); got != (saver.Result{Captured: 1}) {
			t.Errorf("Flush once the flag went = %+v, want the history never named written and named", got)
		}
	})

	t.Run("it names nothing for a creation the index no longer records", func(t *testing.T) {
		w := newWorld(t)
		stageCaptured(w, "first")
		w.fake.SetHistory("api", []byte("the old creation's last screen"))
		var minted backend.Session
		w.race.afterHistory = func(string) {
			w.fake.Remove("api")
			minted = w.mint("api")
		}

		if got := w.flush(t.Context()); !got.Quiet() {
			t.Errorf("Flush = %+v, want nothing named", got)
		}
		if e, _ := w.entry("api"); !e.CreatedAt.Equal(minted.Created) || e.ScrollbackFile != "" {
			t.Errorf("api = %+v, want the minted creation's entry, naming nothing of the old", e)
		}
	})

	t.Run("a capture its write to the index didn't name is on disk all the same, and written again by the next", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "first")
		index, err := os.ReadFile(sessionindex.Path(w.dir))
		if err != nil {
			t.Fatal(err)
		}
		w.fake.SetHistory("api", []byte("second"))
		w.race.afterHistory = func(string) { w.write("sessions.json", "not an index") }

		if got, err := w.saver.Flush(t.Context()); err == nil || !got.Quiet() {
			t.Fatalf("Flush = %+v, %v, want the unreadable index's failure, reporting nothing named", got, err)
		}
		w.write("sessions.json", string(index))
		assertSaved(w, api, "second", "")

		if got := w.flush(t.Context()); got != (saver.Result{Captured: 1}) {
			t.Errorf("Flush = %+v, want the same history written and named again", got)
		}
	})

	t.Run("it saves every session, more than it asks at once, however long their histories take on the saver's clock", func(t *testing.T) {
		w := newWorld(t)
		names := stageScreens(w, 3*saver.FlushAsks)
		var ticking sync.Mutex
		w.race.onHistory = func(context.Context, string) {
			ticking.Lock()
			defer ticking.Unlock()
			w.clock.at = w.clock.at.Add(2 * time.Second)
		}

		got := w.flush(t.Context())

		if got != (saver.Result{Captured: len(names)}) {
			t.Errorf("Flush = %+v, want all %d saved, past a poll's 3 s budget", got, len(names))
		}
	})

	// A shutdown's kill comes about half a second on, wherever the flush has
	// reached.
	for _, tc := range []struct {
		name  string
		wedge func(w *world, hang func(ctx context.Context, name string))
	}{
		{name: "which creation it is", wedge: func(w *world, hang func(context.Context, string)) { w.race.onSession = hang }},
		{name: "for its history", wedge: func(w *world, hang func(context.Context, string)) { w.race.onHistory = hang }},
	} {
		t.Run("a session that doesn't answer when asked "+tc.name+" holds up none of the rest, each saved and named meanwhile", func(t *testing.T) {
			w := newWorld(t)
			names := stageScreens(w, 2*saver.FlushAsks)
			wedged, rest := names[0], names[1:]
			tc.wedge(w, func(ctx context.Context, name string) {
				if name == wedged {
					<-ctx.Done()
				}
			})

			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				flushed := startFlush(w, ctx)

				synctest.Wait()

				if len(flushed) != 0 {
					t.Fatal("the flush ended without waiting for the session that doesn't answer")
				}
				for _, name := range rest {
					assertSaved(w, w.held(name), name+"'s screen", "")
				}
				cancel()
				if got := <-flushed; got != (flushOutcome{result: saver.Result{Captured: len(rest)}}) {
					t.Errorf("Flush = %+v, want the %d that answered captured", got, len(rest))
				}
			})
		})
	}

	t.Run("it asks no more once its context ends", func(t *testing.T) {
		w := newWorld(t)
		stageScreens(w, 2*saver.FlushAsks)
		w.race.onHistory = func(ctx context.Context, _ string) { <-ctx.Done() }

		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			mark := w.mark()
			flushed := startFlush(w, ctx)

			synctest.Wait()
			cancel()

			if got := <-flushed; got != (flushOutcome{}) {
				t.Errorf("Flush = %+v, want nothing from histories the context cut", got)
			}
			if asked := historyAsked(w, mark); len(asked) != saver.FlushAsks {
				t.Errorf("History asked %v, want the %d under way as the context ended alone", asked, saver.FlushAsks)
			}
		})
	})

	t.Run("it saves nothing of a session made again since its entry was recorded", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "first")
		w.fake.Remove("api")
		w.live("api", 2)
		w.fake.SetHistory("api", []byte("the later creation's screen"))

		if got := w.flush(t.Context()); !got.Quiet() {
			t.Errorf("Flush = %+v, want nothing saved", got)
		}
		assertSaved(w, api, "first", "")
	})

	t.Run("it does nothing while the restoring flag is raised", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "first")
		w.fake.SetHistory("api", []byte("second"))
		if err := state.Restoring.Set(w.dir); err != nil {
			t.Fatal(err)
		}

		mark := w.mark()
		got, err := w.saver.Flush(t.Context())

		if !errors.Is(err, saver.ErrRestoring) || !got.Quiet() {
			t.Errorf("Flush = %+v, %v, want it to stand down", got, err)
		}
		if calls := w.fake.Calls()[mark:]; len(calls) != 0 {
			t.Errorf("the flush asked the backend %+v, want nothing", calls)
		}
		if content, _ := w.read(scrollbackFile(t, api)); content != "first" {
			t.Errorf("api's scrollback = %q, want the first screen kept", content)
		}
	})
}

// stageScreens holds n live sessions of this boot, each with its entry and
// showing a screen the saver has never saved, and returns their names in order.
func stageScreens(w *world, n int) []string {
	w.t.Helper()
	names := stageLive(w, n)
	for _, name := range names {
		w.fake.SetHistory(name, []byte(name+"'s screen"))
	}
	return names
}

type flushOutcome struct {
	result saver.Result
	err    error
}

// startFlush runs a flush in the background, giving what it did as it ends.
func startFlush(w *world, ctx context.Context) <-chan flushOutcome {
	flushed := make(chan flushOutcome, 1)
	go func() {
		result, err := w.saver.Flush(ctx)
		flushed <- flushOutcome{result, err}
	}()
	return flushed
}
