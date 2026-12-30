package restore_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/commitlock"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

var killedAt = booted.Add(-time.Hour)

func (r looking) BringBackKilled(ctx context.Context, name string) (restore.Brought, error) {
	r.LookFor(context.WithoutCancel(ctx), name)
	return r.Restorer.BringBackKilled(ctx, name)
}

// saveKilled writes a sessions.json with entries saved, and e killed at killedAt.
func (w *world) saveKilled(t *testing.T, e sessionindex.Entry, entries ...sessionindex.Entry) {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"version": sessionindex.SchemaVersion, "sessions": entries,
		"killed": []sessionindex.Killed{{At: killedAt, Entry: e}},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.writeIndex(t, string(data))
}

func (w *world) lookupKilled(t *testing.T, name string) (sessionindex.Killed, bool) {
	t.Helper()
	idx, err := sessionindex.Read(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	return idx.LookupKilled(name)
}

// assertStillKilled holds the session killed as it was, and nothing made of it.
func (w *world) assertStillKilled(t *testing.T, want sessionindex.Entry) {
	t.Helper()
	if k, ok := w.lookupKilled(t, want.Name); !ok || !sameEntry(k.Entry, want) || !k.At.Equal(killedAt) {
		t.Errorf("killed = %+v (%v), want %+v untouched", k, ok, want)
	}
	if e, held := w.lookup(t, want.Name); held || slices.Contains(w.created(), want.Name) {
		t.Errorf("entry = %+v (%v), sessions made %v; want none of a killed session", e, held, w.created())
	}
}

func TestBringBackKilled(t *testing.T) {
	t.Run("it makes the session again as any asleep one, which its helper has yet to finish", func(t *testing.T) {
		w := newWorld(t)
		killed, transcript := w.saveTranscript(t, entry(t, "work"))
		w.saveKilled(t, killed)
		w.fake.Now = func() time.Time { return booted.Add(time.Minute) }

		brought, err := w.r.BringBackKilled(t.Context(), "work")

		if err != nil || brought != restore.BroughtBack {
			t.Fatalf("BringBackKilled = %v, %v; want it brought back", brought, err)
		}
		made := w.onlyCreate(t)
		if made.Name != "work" || made.Dir != killed.Dir || !slices.Contains(made.Command, transcript) || !w.witness.raised["work"] {
			t.Errorf("made %+v, want work in %s replaying %s, its flag up", made, killed.Dir, transcript)
		}
		if _, still := w.lookupKilled(t, "work"); still {
			t.Error("it is killed still, and runs")
		}
		e, ok := w.lookup(t, "work")
		if !ok || !e.Owed || e.LeftAsleep() || e.Label != killed.Label || e.ScrollbackFile != killed.ScrollbackFile || !e.CreatedAt.Equal(booted.Add(time.Minute)) {
			t.Errorf("entry = %+v, want the creation made, with all it was killed with, owed until its helper's claim", e)
		}
	})

	t.Run("one with nowhere to start yet stays killed", func(t *testing.T) {
		for name, unmade := range map[string]func(*world, string) (restore.Brought, error){
			"its disk away": func(w *world, name string) (restore.Brought, error) {
				return w.r.BringBackKilled(context.Background(), name)
			},
			"its folder never looked at": func(w *world, name string) (restore.Brought, error) {
				return w.r.Restorer.BringBackKilled(context.Background(), name)
			},
		} {
			t.Run(name, func(t *testing.T) {
				w := newWorld(t)
				killed := in(entry(t, "work"), onAwayDisk)
				w.saveKilled(t, killed)
				if _, err := unmade(w, "work"); err == nil {
					t.Error("BringBackKilled = nil, want why")
				}
				w.assertStillKilled(t, killed)
			})
		}
	})

	t.Run("one that can't be moved back stays killed, and nothing is made of it", func(t *testing.T) {
		w := newWorld(t)
		killed := entry(t, "work")
		w.saveKilled(t, killed)
		commitlock.SetTimeoutForTest(t, 20*time.Millisecond)
		commitlock.HoldForTest(t, w.dir)
		if _, err := w.r.BringBackKilled(t.Context(), "work"); !errors.Is(err, commitlock.ErrHeld) {
			t.Errorf("BringBackKilled = %v, want ErrHeld", err)
		}
		w.assertStillKilled(t, killed)
	})

	t.Run("one that can't be made is asleep, for its user alone to open again", func(t *testing.T) {
		w := newWorld(t)
		w.saveKilled(t, entry(t, "work"))
		w.fake.Fail(backendtest.OpCreate, errRefused)

		if _, err := w.r.BringBackKilled(t.Context(), "work"); !errors.Is(err, errRefused) {
			t.Errorf("BringBackKilled = %v, want the refusal", err)
		}

		e, ok := w.lookup(t, "work")
		if !ok || !e.Snoozed() || !e.Owed || !e.Asleep.At.Equal(killedAt) {
			t.Errorf("entry = %+v (%v), want it asleep since it was killed", e, ok)
		}
		if _, still := w.lookupKilled(t, "work"); still {
			t.Error("it is killed as well as asleep")
		}
		w.fake.Fail(backendtest.OpCreate, nil)
		if res := w.r.Restore(t.Context()); res.Restored != 0 {
			t.Errorf("a bootstrap restored %d, want none: only an open brings it back", res.Restored)
		}
		if brought, err := w.r.BringBack(t.Context(), "work"); brought != restore.BroughtBack || err != nil {
			t.Errorf("BringBack = %v, %v; want the next open to", brought, err)
		}
	})

	t.Run("one opened already is", func(t *testing.T) {
		for name, tc := range map[string]struct {
			live []backend.Session
			want restore.Brought
		}{
			"running":           {live: []backend.Session{{Name: "work", PID: 7, Created: booted.Add(time.Minute)}}, want: restore.AlreadyLive},
			"asleep once again": {want: restore.BroughtBack},
		} {
			t.Run(name, func(t *testing.T) {
				w := newWorld(t, tc.live...)
				w.save(t, entry(t, "work"))
				if brought, err := w.r.BringBackKilled(t.Context(), "work"); brought != tc.want || err != nil {
					t.Errorf("BringBackKilled = %v, %v; want %v", brought, err, tc.want)
				}
			})
		}
	})

	t.Run("one deleted meanwhile is kept no longer", func(t *testing.T) {
		w := newWorld(t)
		w.saveKilled(t, entry(t, "work"))
		w.witness.listing = func(int) {
			if _, err := sessionindex.Update(w.dir, "tui", func(idx *sessionindex.Index) error { idx.DeleteKilled("work", killedAt); return nil }); err != nil {
				t.Fatal(err)
			}
		}
		if brought, err := w.r.BringBackKilled(t.Context(), "work"); brought != restore.NoLongerKept || err != nil || len(w.created()) != 0 {
			t.Errorf("BringBackKilled = %v, %v, making %v; want it kept no longer", brought, err, w.created())
		}
	})
}

// Every other way here is one the machine, or a command, takes.
func TestNothingButItsUserBringsAKilledSessionBack(t *testing.T) {
	everyWay := map[string]func(t *testing.T, w *world){
		"an open by its name": func(t *testing.T, w *world) {
			if brought, err := w.r.BringBack(t.Context(), "work"); brought != restore.NoLongerKept || err != nil {
				t.Errorf("BringBack = %v, %v; want no session of the name", brought, err)
			}
		},
		"a bootstrap that finds no saver, its command eager": func(t *testing.T, w *world) {
			if err := w.r.MarkOwed(t.Context()); err != nil {
				t.Fatal(err)
			}
			w.r.Restore(t.Context())
		},
		"a bootstrap over a running saver, its command eager": func(t *testing.T, w *world) {
			w.r.Restore(t.Context())
		},
	}
	for name, way := range everyWay {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			killed, _ := w.saveTranscript(t, entry(t, "work"))
			w.saveKilled(t, killed, entry(t, "other"))

			way(t, w)

			w.assertStillKilled(t, killed)
			if state.Hydrating.Raised(w.dir, "work") {
				t.Error("its hydrating flag is up")
			}
		})
	}

	t.Run("nor is it asleep, to be listed or found", func(t *testing.T) {
		w := newWorld(t)
		w.saveKilled(t, entry(t, "work"), entry(t, "other"))
		idx, err := sessionindex.Read(w.dir)
		if err != nil {
			t.Fatal(err)
		}
		kept := restore.Kept(t.Context(), idx.Entries(), nil, restore.Keeping{Rule: state.ClaimRule(w.dir, w.fake.ValidateName), Names: w.fake})
		if len(kept) != 1 || kept[0].Name != "other" {
			t.Errorf("asleep = %+v, want other alone", kept)
		}
	})

	t.Run("nor does a stop count it among those it ended", func(t *testing.T) {
		w := newWorld(t)
		w.saveKilled(t, entry(t, "work"))
		if err := w.r.MarkOwed(t.Context()); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(w.indexFile(t), `"stop"`) {
			t.Errorf("sessions.json is %s, want no stop: nothing ran", w.indexFile(t))
		}
	})
}
