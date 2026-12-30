package restore_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// left is e as a snooze, a kill not yet done or a stop leaves it.
func left(e sessionindex.Entry, by sessionindex.AsleepBy) sessionindex.Entry {
	e.Owed, e.Asleep = true, sessionindex.Asleep{At: killedAt, By: by}
	return e
}

func (w *world) flagEnding(t *testing.T, name string) {
	t.Helper()
	if err := state.Snoozing.Set(w.dir, name); err != nil {
		t.Fatal(err)
	}
}

func (w *world) flaggedEnding(name string) bool { return state.Snoozing.Raised(w.dir, name) }

// holdTake holds the lock whoever is ending the session holds throughout.
func (w *world) holdTake(t *testing.T, name string) (release func()) {
	t.Helper()
	release, err := runnerreg.New(w.dir).LockTake(t.Context(), name, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return release
}

// helperFinishes is the end of the hydrate helper of the session made: its claim, then
// its flag lowered.
func (w *world) helperFinishes(t *testing.T, made backend.Session) {
	t.Helper()
	w.update(t, func(idx *sessionindex.Index) {
		if _, err := idx.Claim(made.Name, "", made.Created, made.PID, state.ClaimRule(w.dir, w.fake.ValidateName)); err != nil {
			t.Errorf("the helper's claim: %v", err)
		}
		idx.Hydrated(made.Name, made.Created, made.PID)
	})
	if _, err := state.Hydrating.Clear(w.dir, made.Name); err != nil {
		t.Fatal(err)
	}
}

// assertClosedByExit has the user exit the session name, and holds the saver to taking it
// for a close.
func (w *world) assertClosedByExit(t *testing.T, name string) {
	t.Helper()
	clock := time.Now()
	s := saver.New(saver.Config{Backend: w.fake, StateDir: w.dir, Now: func() time.Time { return clock }})
	pollFor := func(d time.Duration) {
		for range d / (5 * time.Second) {
			clock = clock.Add(5 * time.Second)
			if _, err := s.Poll(t.Context()); err != nil {
				t.Fatalf("Poll: %v", err)
			}
		}
	}
	pollFor(10 * time.Second)
	w.fake.Remove(name)
	pollFor(5 * time.Minute)
	if e, held := w.lookup(t, name); held {
		t.Errorf("entry = %+v once its user exited it, want none: it isn't asleep, it was closed", e)
	}
}

// A snooze or a kill that died, or whose kill nothing confirmed, leaves its flag up for
// the rest of a minute. Its session made again in that minute is any other session.
func TestASessionMadeAgainIsNoLongerBeingEnded(t *testing.T) {
	ways := map[string]func(t *testing.T, w *world){
		"one snoozed, as it is opened": func(t *testing.T, w *world) {
			w.save(t, left(entry(t, "work"), sessionindex.AsleepBySnooze))
			if brought, err := w.r.BringBack(t.Context(), "work"); brought != restore.BroughtBack || err != nil {
				t.Fatalf("BringBack = %v, %v; want it brought back", brought, err)
			}
		},
		"one killed, as it is opened": func(t *testing.T, w *world) {
			w.saveKilled(t, entry(t, "work"))
			if brought, err := w.r.BringBackKilled(t.Context(), "work"); brought != restore.BroughtBack || err != nil {
				t.Fatalf("BringBackKilled = %v, %v; want it brought back", brought, err)
			}
		},
		"one a stop ended, its command eager": func(t *testing.T, w *world) {
			w.save(t, left(entry(t, "work"), sessionindex.AsleepByStop))
			if res := w.r.Restore(t.Context()); res != (restore.Result{Restored: 1}) {
				t.Fatalf("Restore = %+v, want it restored", res)
			}
		},
	}
	for way, makeAgain := range ways {
		for order, helperFirst := range map[string]bool{"before": true, "after": false} {
			t.Run(way+", its helper done "+order+" the session is recorded", func(t *testing.T) {
				w := newWorldJudgingByState(t)
				w.fake.Now = time.Now
				w.flagEnding(t, "work")
				var made backend.Session
				w.createWith(func(ctx context.Context, name, dir string, command []string) (backend.Session, error) {
					var err error
					made, err = w.fake.Create(ctx, name, dir, command)
					if helperFirst {
						w.helperFinishes(t, made)
					}
					return made, err
				})

				makeAgain(t, w)
				if !helperFirst {
					w.helperFinishes(t, made)
				}

				if e, held := w.lookup(t, "work"); !held || e.Owed || e.LeftAsleep() || e.Label != "work label" || !e.SameCreation(made.Created, made.PID) {
					t.Errorf("entry = %+v (%v), want the running session's, neither owed nor asleep", e, held)
				}
				if w.flaggedEnding("work") {
					t.Error("the flag of what ended it is up over the session made since")
				}
				w.assertClosedByExit(t, "work")
			})
		}
	}
}

func TestBringBack_OfASessionBeingEnded(t *testing.T) {
	snoozed := func(t *testing.T) (*world, sessionindex.Entry) {
		w := newWorld(t)
		e := left(entry(t, "work"), sessionindex.AsleepBySnooze)
		w.save(t, e)
		w.flagEnding(t, "work")
		return w, e
	}

	t.Run("makes nothing while it is, and leaves its flag up", func(t *testing.T) {
		w, e := snoozed(t)
		release := w.holdTake(t, "work")

		if _, err := w.r.BringBack(t.Context(), "work"); !errors.Is(err, restore.ErrBeingEnded) {
			t.Errorf("BringBack = %v, want ErrBeingEnded", err)
		}
		if got, _ := w.lookup(t, "work"); !sameEntry(got, e) || len(w.created()) != 0 || !w.flaggedEnding("work") || w.hydrating(t, "work") {
			t.Errorf("entry = %+v, made %v, flagged %v; want all as it was", got, w.created(), w.flaggedEnding("work"))
		}

		release()
		if brought, err := w.r.BringBack(t.Context(), "work"); brought != restore.BroughtBack || err != nil {
			t.Errorf("BringBack once it has settled = %v, %v; want it brought back", brought, err)
		}
	})

	t.Run("goes ahead of one that couldn't be waited out, whose flag is its own to lower", func(t *testing.T) {
		w, _ := snoozed(t)
		w.holdTake(t, "work")
		w.r.AwaitEnding(t.Context(), "work", 20*time.Millisecond)

		if brought, err := w.r.BringBack(t.Context(), "work"); brought != restore.BroughtBack || err != nil {
			t.Errorf("BringBack = %v, %v; want it brought back", brought, err)
		}
		if !w.flaggedEnding("work") {
			t.Error("its flag was lowered under it")
		}
	})

	t.Run("finds it running, where its kill may land yet, and leaves its flag up", func(t *testing.T) {
		w, e := snoozed(t)
		w.fake.Add(backend.Session{Name: "work", Created: e.CreatedAt, PID: e.PID})

		if brought, err := w.r.BringBack(t.Context(), "work"); brought != restore.AlreadyLive || err != nil {
			t.Errorf("BringBack = %v, %v; want it live already", brought, err)
		}
		if !w.flaggedEnding("work") {
			t.Error("its flag was lowered, with nothing then to say its end is no close")
		}
	})

	t.Run("finds it killed where the kill is done as the sessions are listed", func(t *testing.T) {
		w, _ := snoozed(t)
		w.witness.listing = func(int) {
			w.update(t, func(idx *sessionindex.Index) {
				e, _ := idx.Lookup("work")
				idx.Kill(e, killedAt)
			})
			if _, err := state.Snoozing.Clear(w.dir, "work"); err != nil {
				t.Fatal(err)
			}
		}

		if brought, err := w.r.BringBack(t.Context(), "work"); brought != restore.NoLongerKept || err != nil {
			t.Errorf("BringBack = %v, %v; want it kept no longer", brought, err)
		}
		if _, killed := w.lookupKilled(t, "work"); !killed || len(w.created()) != 0 {
			t.Errorf("killed = %v, made %v; want it killed still", killed, w.created())
		}
	})

	t.Run("goes ahead with a flag that can't be lowered, saying so", func(t *testing.T) {
		w, _ := snoozed(t)
		path, err := state.Snoozing.Path(w.dir, "work")
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(path)
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

		if brought, err := w.r.BringBack(t.Context(), "work"); brought != restore.BroughtBack || err != nil {
			t.Errorf("BringBack = %v, %v; want it brought back", brought, err)
		}
		w.sink.Records().WithMessage("clear snoozing flag failed").AtExactLevel(slog.LevelWarn).Only(t, "the flag left up")
	})
}

// A session that ended by itself as a snooze of it began: the snooze is yet to find so.
func TestRestore_OfASessionBeingEnded(t *testing.T) {
	stage := func(t *testing.T) (w *world, release func()) {
		w = newWorld(t)
		w.save(t, left(entry(t, "work"), sessionindex.AsleepByStop))
		w.flagEnding(t, "work")
		return w, w.holdTake(t, "work")
	}

	t.Run("makes it once that has settled", func(t *testing.T) {
		w, release := stage(t)
		w.asleep = func() {
			if len(w.created()) != 0 {
				t.Errorf("made %v while it was being ended", w.created())
			}
			release()
		}

		if res := w.r.Restore(t.Context()); res != (restore.Result{Restored: 1}) {
			t.Errorf("Restore = %+v, want it restored", res)
		}
		if w.flaggedEnding("work") {
			t.Error("the flag of what ended it is up over the session made since")
		}
	})

	for when, finishAt := range map[string]func(w *world, finish func()){
		"as it waits to try again": func(w *world, finish func()) { w.asleep = finish },
		"as it judges the entry it has read": func(w *world, finish func()) {
			w.asleep = finish
			judged := 0
			restore.OnJudging(w.r.Restorer, func() {
				if judged++; judged == 2 {
					finish()
				}
			})
		},
	} {
		t.Run("leaves it asleep where a snooze has settled that "+when, func(t *testing.T) {
			w, release := stage(t)
			finishAt(w, sync.OnceFunc(func() {
				w.update(t, func(idx *sessionindex.Index) {
					e, _ := idx.Lookup("work")
					idx.Sleep("work", e.CreatedAt, e.PID, killedAt)
				})
				if _, err := state.Snoozing.Clear(w.dir, "work"); err != nil {
					t.Fatal(err)
				}
				release()
			}))

			if res := w.r.Restore(t.Context()); res != (restore.Result{}) || len(w.created()) != 0 {
				t.Errorf("Restore = %+v, made %v; want it left asleep", res, w.created())
			}
		})
	}
}
