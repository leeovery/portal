package saver_test

import (
	"fmt"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/hookstest"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// stageGone seeds an index of two live sessions and gone, whose session of
// this boot has ended, with the flag, scrollback and screen Portal keeps beside it.
func stageGone(w *world) sessionindex.Entry {
	w.t.Helper()
	gone := backend.Session{Name: "gone", Created: w.thisBoot(0), PID: 4000}
	entry := entryOf(gone)
	entry.Label, entry.ScrollbackFile, entry.ScreenFile = "Gone", scrollbackFile(w.t, gone), screenFile(w.t, gone)
	w.seed(entryOf(w.live("api", 1)), entryOf(w.live("web", 2)), entry)
	w.write(entry.ScrollbackFile, "gone's transcript")
	w.write(entry.ScreenFile, "gone's screen")
	w.raise(state.Hydrating, "gone")
	return entry
}

func TestPoll_DropsAnEntryMissingFromTwoPollsTwoMinutesApart(t *testing.T) {
	t.Run("missing a second short of 2 minutes it is kept, missing 2 minutes it is dropped, logged, and what it kept forgotten", func(t *testing.T) {
		w := newWorld(t)
		gone := stageGone(w)
		w.poll()
		w.after(dropWait - time.Second)
		if _, ok := w.entry("gone"); !ok {
			t.Fatal("gone was dropped missing 1m59s, want it kept")
		}
		sink := logtest.Install(t)

		w.after(time.Second)

		if got := w.names(); !slices.Equal(got, []string{"api", "web"}) {
			t.Errorf("entries = %v, want gone dropped", got)
		}
		rec := sink.Records().Matching("sessions", "session dropped").Only(t, "gone's drop")
		if rec.Level != slog.LevelInfo || rec.AttrString(t, "session") != "gone" || rec.AttrString(t, "via") != "internal" {
			t.Errorf("drop record = %+v, want INFO naming gone, via internal", rec)
		}
		if _, ok := w.read(gone.ScrollbackFile); ok {
			t.Error("gone's scrollback is kept, want it forgotten")
		}
		if _, ok := w.read(gone.ScreenFile); ok {
			t.Error("gone's screen is kept, want it forgotten")
		}
		if up, _ := state.Hydrating.Exists(w.dir, "gone"); up {
			t.Error("gone's hydrating flag is raised still, want it forgotten")
		}
	})

	t.Run("a listing that shows it again starts its wait over", func(t *testing.T) {
		w := newWorld(t)
		stageGone(w)
		w.poll()

		w.fake.Add(backend.Session{Name: "gone", Created: w.thisBoot(0), PID: 4000})
		w.after(time.Minute)
		w.fake.Remove("gone")
		w.after(time.Minute)
		w.after(time.Minute)
		if _, ok := w.entry("gone"); !ok {
			t.Fatal("gone was dropped 3 minutes after it first went missing, a minute after it went again, want it kept")
		}

		w.after(time.Minute)

		if _, ok := w.entry("gone"); ok {
			t.Error("gone is kept missing 2 minutes since it went again, want it dropped")
		}
	})

	t.Run("a listing that shows it again starts its wait over though the poll's commit fails", func(t *testing.T) {
		w := newWorld(t)
		stageGone(w)
		w.poll()
		index, err := os.ReadFile(sessionindex.Path(w.dir))
		if err != nil {
			t.Fatal(err)
		}

		w.fake.Add(backend.Session{Name: "gone", Created: w.thisBoot(0), PID: 4000})
		w.write("sessions.json", "not an index")
		w.clock.at = w.clock.at.Add(time.Minute)
		if _, err := w.saver.Poll(t.Context()); err == nil {
			t.Fatal("Poll = nil, want the unreadable index's failure")
		}
		w.write("sessions.json", string(index))
		w.fake.Remove("gone")
		w.after(time.Minute)

		if _, ok := w.entry("gone"); !ok {
			t.Error("gone was dropped a minute after a listing showed it, want its wait started over")
		}
	})

	t.Run("a creation made again under its name, gone before a listing showed it, starts its wait over", func(t *testing.T) {
		w := newWorld(t)
		stageGone(w)
		w.poll()
		w.after(time.Minute)

		w.lower(state.Hydrating, "gone")
		w.mint("gone")
		w.fake.Remove("gone")
		w.after(5 * time.Second)
		w.after(time.Minute)
		if _, ok := w.entry("gone"); !ok {
			t.Fatal("gone was dropped a minute after its later creation was first missing, want it kept")
		}

		w.after(time.Minute)

		if _, ok := w.entry("gone"); ok {
			t.Error("gone is kept 2 minutes after its later creation was first missing, want it dropped")
		}
	})

	t.Run("a failed listing between neither starts its wait over nor counts", func(t *testing.T) {
		w := newWorld(t)
		stageGone(w)
		w.poll()

		w.fake.Fail(backendtest.OpList, fmt.Errorf("zmx dir unreadable"))
		w.clock.at = w.clock.at.Add(time.Minute)
		if _, err := w.saver.Poll(t.Context()); err == nil {
			t.Fatal("Poll = nil, want the listing's failure")
		}
		w.fake.Fail(backendtest.OpList, nil)
		w.after(time.Minute)

		if _, ok := w.entry("gone"); ok {
			t.Error("gone is kept missing from listings 2 minutes apart, want it dropped")
		}
	})
}

func TestPoll_NeverDrops(t *testing.T) {
	for _, tc := range []struct {
		name string
		kept func(w *world) sessionindex.Entry
	}{
		{"an entry created before this boot, for the next bootstrap to restore", func(w *world) sessionindex.Entry {
			return sessionindex.Entry{Name: "kept", Label: "Kept", CreatedAt: w.beforeBoot()}
		}},
		{"an entry recording no creation", func(*world) sessionindex.Entry {
			return sessionindex.Entry{Name: "kept", Label: "Kept"}
		}},
		{"an entry of this boot owed a restore, its session ended with no saver to see it", func(w *world) sessionindex.Entry {
			return sessionindex.Entry{Name: "kept", Label: "Kept", CreatedAt: w.thisBoot(0), PID: 4000, Owed: true}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			kept := tc.kept(w)
			w.seed(entryOf(w.live("api", 1)), kept)

			w.poll()
			for range 3 {
				w.after(dropWait)
			}

			if got, ok := w.entry("kept"); !ok || !sameEntry(got, kept) {
				t.Errorf("kept = %+v, %v; want %+v untouched", got, ok, kept)
			}
		})
	}
}

// An asleep session is one no saver drops, however long it sleeps, nor takes a
// file or a hook of: only a kill does.
func TestPoll_KeepsAnAsleepSessionWhole(t *testing.T) {
	for _, tc := range []struct {
		name  string
		saved func(w *world) sessionindex.Entry
	}{
		{"owed a restore, as a bootstrap that found no saver leaves it", func(w *world) sessionindex.Entry {
			e := labelled(w.thisBoot(0), 1717)
			e.Owed = true
			return e
		}},
		{"saved before this boot", func(w *world) sessionindex.Entry { return labelled(w.beforeBoot(), 1717) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, _ := hookstest.StageStore(t, hookstest.Staging{Entries: map[string]string{"api": "claude --resume"}})
			w := newWorld(t).withHooks(store)
			asleep := tc.saved(w)
			w.seed(entryOf(w.live("web", 2)), asleep)
			w.write(asleep.ScrollbackFile, "its transcript")
			w.write(asleep.ScreenFile, "its screen")

			w.poll()
			for range 4 {
				w.after(dropWait)
				w.after(100 * 24 * time.Hour)
			}

			if got, ok := w.entry("api"); !ok || !sameEntry(got, asleep) {
				t.Errorf("api = %+v, %v; want %+v untouched", got, ok, asleep)
			}
			for _, file := range []string{asleep.ScrollbackFile, asleep.ScreenFile} {
				if _, ok := w.read(file); !ok {
					t.Errorf("%s is gone, want it kept with its entry", file)
				}
			}
			if hook, err := store.LookupOnResume("api", hooks.ViaInternal); err != nil || hook.Command != "claude --resume" {
				t.Errorf("api's hook = %+v, %v; want it kept", hook, err)
			}
		})
	}
}

// A session put to sleep as a poll works from a listing that showed it live is
// owed its restore still, or the next polls would drop it.
func TestPoll_NeverRepaysASessionEndedSinceItsListing(t *testing.T) {
	w := newWorld(t)
	w.seed(entryOf(w.live("api", 1)), entryOf(w.live("web", 2)))
	w.poll()
	w.race.afterList = func() {
		w.update(func(idx *sessionindex.Index) { idx.Owe("api", w.clock.now()) })
		w.fake.Remove("api")
	}

	w.after(5 * time.Second)

	if got := w.owed(); !slices.Equal(got, []string{"api"}) {
		t.Fatalf("owed = %v, want api, which ended before the poll could confirm it", got)
	}
	w.after(5 * time.Second)
	w.after(dropWait)
	if _, ok := w.entry("api"); !ok {
		t.Error("api was dropped, want it asleep")
	}
}

func TestPoll_RepaysAnOwedEntryItFindsLive(t *testing.T) {
	w := newWorld(t)
	live := w.live("api", 1)
	owed := entryOf(live)
	owed.Owed = true
	w.seed(owed, entryOf(w.live("web", 2)))

	w.poll()

	if got, ok := w.entry("api"); !ok || got.Owed {
		t.Fatalf("api = %+v, %v; want it owed no more once its session is found live", got, ok)
	}
	w.fake.Remove("api")
	w.after(5 * time.Second)
	w.after(dropWait)
	if _, ok := w.entry("api"); ok {
		t.Error("api is kept, want it dropped as any session of this boot that ends under a saver")
	}
}

func TestPoll_HoldsAMassVanish(t *testing.T) {
	for _, tc := range []struct {
		name          string
		vanish, total int
		held          bool
	}{
		{"exactly three, half of those it may drop, are held", 3, 6, true},
		{"exactly half of those it may drop, more than three, are held", 4, 8, true},
		{"three, under half of those it may drop, are dropped", 3, 7, false},
		{"two, half of those it may drop, are dropped", 2, 4, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			names := stageLive(w, tc.total)
			w.poll()
			sink := logtest.Install(t)

			for _, name := range names[:tc.vanish] {
				w.fake.Remove(name)
			}
			w.after(5 * time.Second)
			w.after(dropWait)
			w.after(time.Minute)

			want := names
			if !tc.held {
				want = names[tc.vanish:]
			}
			if got := w.names(); !slices.Equal(got, want) {
				t.Errorf("entries = %v, want %v", got, want)
			}
			var owed []string
			if tc.held {
				owed = names[:tc.vanish]
			}
			if got := w.owed(); !slices.Equal(got, owed) {
				t.Errorf("owed a restore = %v, want %v", got, owed)
			}
			warned := sink.Records().Matching("sessions", "drops-held")
			if !tc.held {
				if len(warned) != 0 {
					t.Errorf("logged %d holds, want none", len(warned))
				}
				return
			}
			rec := warned.AtExactLevel(slog.LevelWarn).Only(t, "the one hold")
			if got := rec.IntAttr(t, "sessions"); got != int64(tc.vanish) {
				t.Errorf("the hold counts %d sessions, want %d", got, tc.vanish)
			}
		})
	}

	t.Run("those held are owed a restore from the poll that finds them gone", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 6)
		w.poll()
		for _, name := range names[:3] {
			w.fake.Remove(name)
		}

		w.after(5 * time.Second)

		if got := w.owed(); !slices.Equal(got, names[:3]) {
			t.Errorf("owed a restore = %v, want %v", got, names[:3])
		}
	})

	t.Run("a saver started since drops none of those held, though they are under half by then", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 10)
		w.poll()
		for _, name := range names[:6] {
			w.fake.Remove(name)
		}
		w.after(5 * time.Second)
		for i := range 5 {
			w.live(fmt.Sprintf("t%d", i), 20+i)
		}
		w.after(5 * time.Second)

		w.restart()
		w.poll()
		w.after(dropWait)
		w.after(time.Minute)

		if got := w.names(); len(got) != 15 {
			t.Errorf("entries = %v, want all 15 kept, the six held among them", got)
		}
	})

	t.Run("a held entry listed again goes back to being dropped when it goes", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 6)
		w.poll()
		for _, name := range names[:3] {
			w.fake.Remove(name)
		}
		w.after(5 * time.Second)

		w.live(names[0], 0)
		w.pollFor(time.Minute)
		w.fake.Remove(names[0])
		w.after(5 * time.Second)
		w.after(dropWait)

		if got, want := w.names(), names[1:]; !slices.Equal(got, want) {
			t.Errorf("entries = %v, want %v: %s dropped, the others still held", got, want, names[0])
		}
	})

	t.Run("a vanish split across polls 10 s apart is held whole", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 10)
		w.poll()
		sink := logtest.Install(t)

		for _, name := range names[:2] {
			w.fake.Remove(name)
		}
		w.after(5 * time.Second)
		for _, name := range names[2:6] {
			w.fake.Remove(name)
		}
		w.after(10 * time.Second)
		w.after(dropWait)
		w.after(time.Minute)

		if got := w.names(); !slices.Equal(got, names) {
			t.Errorf("entries = %v, want every one held", got)
		}
		rec := sink.Records().Matching("sessions", "drops-held").Only(t, "the one hold")
		if got := rec.IntAttr(t, "sessions"); got != 6 {
			t.Errorf("the hold counts %d sessions, want all 6 missing", got)
		}
	})

	t.Run("three of six going within 10 s of each other are held", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 6)
		w.poll()

		for _, name := range names[:3] {
			w.fake.Remove(name)
			w.after(5 * time.Second)
		}
		w.after(dropWait)
		w.after(dropWait)

		if got := w.names(); !slices.Equal(got, names) {
			t.Errorf("entries = %v, want every one held", got)
		}
	})

	// A user closing one session after another, as at the end of a day.
	t.Run("three of six going one at a time, 20 s apart, are each dropped at their 2 minutes", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 6)
		w.poll()
		sink := logtest.Install(t)

		const apart = 20 * time.Second
		for _, name := range names[:3] {
			w.fake.Remove(name)
			w.pollFor(apart)
		}
		// Each was found missing by the first poll of its span.
		w.pollFor(dropWait - 3*apart)
		for i := range 3 {
			if got, want := w.names(), names[i:]; !slices.Equal(got, want) {
				t.Fatalf("entries = %v a poll short of %s's 2 minutes, want %v", got, names[i], want)
			}
			w.after(5 * time.Second)
			if got, want := w.names(), names[i+1:]; !slices.Equal(got, want) {
				t.Fatalf("entries = %v at %s's 2 minutes, want %v", got, names[i], want)
			}
			w.pollFor(apart - 5*time.Second)
		}
		if held := sink.Records().Matching("sessions", "drops-held"); len(held) != 0 {
			t.Errorf("logged %d holds, want none", len(held))
		}
	})

	// The one that went earlier counts neither among the missing nor among
	// those that could have gone with them: three of the six left are half.
	t.Run("three going together a minute after another are held, and the other dropped", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 7)
		w.poll()
		w.fake.Remove(names[0])
		w.pollFor(time.Minute)
		sink := logtest.Install(t)

		for _, name := range names[1:4] {
			w.fake.Remove(name)
		}
		w.pollFor(dropWait)
		w.after(dropWait)

		if got, want := w.names(), names[1:]; !slices.Equal(got, want) {
			t.Errorf("entries = %v, want %v: %s dropped, the three held", got, want, names[0])
		}
		rec := sink.Records().Matching("sessions", "drops-held").Only(t, "the one hold")
		if got := rec.IntAttr(t, "sessions"); got != 3 {
			t.Errorf("the hold counts %d sessions, want the 3 that went together", got)
		}
	})

	t.Run("a session ending on its own after a held vanish is dropped, those held not counted", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 6)
		w.poll()
		for _, name := range names[:3] {
			w.fake.Remove(name)
		}
		w.pollFor(time.Minute)

		w.fake.Remove(names[3])
		w.after(5 * time.Second)
		w.after(dropWait)

		if got, want := w.names(), slices.Concat(names[:3], names[4:]); !slices.Equal(got, want) {
			t.Errorf("entries = %v, want %v: %s dropped, the three held kept", got, want, names[3])
		}
	})

	t.Run("a vanish among the entries not held is held, those held not counted among those it may drop", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 8)
		w.poll()
		for _, name := range names[:4] {
			w.fake.Remove(name)
		}
		w.pollFor(time.Minute)
		sink := logtest.Install(t)

		for _, name := range names[4:7] {
			w.fake.Remove(name)
		}
		w.after(5 * time.Second)
		w.after(dropWait)
		w.after(time.Minute)

		if got := w.names(); !slices.Equal(got, names) {
			t.Errorf("entries = %v, want every one held: three of the four not held missing is a mass vanish", got)
		}
		rec := sink.Records().Matching("sessions", "drops-held").Only(t, "the second hold")
		if got := rec.IntAttr(t, "sessions"); got != 3 {
			t.Errorf("the hold counts %d sessions, want the 3 missing since", got)
		}
	})

	t.Run("a held name whose entry now records another pid, created the same second, is judged afresh", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 6)
		w.poll()
		for _, name := range names[:3] {
			w.fake.Remove(name)
		}
		w.pollFor(time.Minute)

		w.claim(backend.Session{Name: names[0], Created: w.thisBoot(0), PID: 5000}, "/proj/"+names[0])
		w.after(5 * time.Second)
		w.after(dropWait)

		if got, want := w.names(), names[1:]; !slices.Equal(got, want) {
			t.Errorf("entries = %v, want %v: %s's later creation, never listed, dropped", got, want, names[0])
		}
	})

	t.Run("a held name whose entry now records another creation is judged afresh, its wait begun anew", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 6)
		w.poll()
		w.fake.Remove(names[0])
		w.after(5 * time.Second)
		for _, name := range names[1:3] {
			w.fake.Remove(name)
		}
		w.pollFor(dropWait)

		w.claim(backend.Session{Name: names[0], Created: w.thisBoot(30), PID: 5000}, "/proj/"+names[0])
		w.after(5 * time.Second)
		if _, ok := w.entry(names[0]); !ok {
			t.Fatalf("%s's later creation was dropped on its first poll missing, want its wait begun anew", names[0])
		}
		w.after(dropWait)

		if got, want := w.names(), names[1:]; !slices.Equal(got, want) {
			t.Errorf("entries = %v, want %v: %s's later creation, never listed, dropped", got, want, names[0])
		}
	})

	t.Run("three under half of those it may drop are dropped still, once a kill leaves them half", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 7)
		w.poll()
		for _, name := range names[:3] {
			w.fake.Remove(name)
		}
		w.pollFor(time.Minute)

		w.kill(names[6])
		w.pollFor(dropWait)

		if got, want := w.names(), names[3:6]; !slices.Equal(got, want) {
			t.Errorf("entries = %v, want %v: the three dropped", got, want)
		}
	})

	t.Run("a vanish found by a poll whose commit failed is held", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 6)
		w.poll()
		index, err := os.ReadFile(sessionindex.Path(w.dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names[:3] {
			w.fake.Remove(name)
		}

		w.write("sessions.json", "not an index")
		w.clock.at = w.clock.at.Add(5 * time.Second)
		if _, err := w.saver.Poll(t.Context()); err == nil {
			t.Fatal("Poll = nil, want the unreadable index's failure")
		}
		w.write("sessions.json", string(index))
		w.pollFor(dropWait)
		w.after(time.Minute)

		if got := w.names(); !slices.Equal(got, names) {
			t.Errorf("entries = %v, want every one held", got)
		}
	})

	t.Run("a vanish whose marks couldn't be written is marked by the next poll that can, and warned of once", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 6)
		w.poll()
		for _, name := range names[:3] {
			w.fake.Remove(name)
		}
		sink := logtest.Install(t)

		w.unwritable(func() {
			for range 3 {
				w.clock.at = w.clock.at.Add(5 * time.Second)
				if _, err := w.saver.Poll(t.Context()); err == nil {
					t.Fatal("Poll = nil, want the write's failure")
				}
			}
		})
		if got := w.owed(); len(got) != 0 {
			t.Fatalf("owed a restore = %v, want none while the index can't be written", got)
		}
		w.after(5 * time.Second)

		if got := w.owed(); !slices.Equal(got, names[:3]) {
			t.Errorf("owed a restore = %v, want %v once it can", got, names[:3])
		}
		rec := sink.Records().Matching("sessions", "drops-held").Only(t, "the one hold")
		if got := rec.IntAttr(t, "sessions"); got != 3 {
			t.Errorf("the hold counts %d sessions, want 3", got)
		}
	})

	t.Run("a fresh saver counts what is missing on its first poll", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 4)
		for _, name := range names[:3] {
			w.fake.Remove(name)
		}

		w.poll()
		w.after(dropWait)
		w.after(time.Minute)

		if got := w.names(); !slices.Equal(got, names) {
			t.Errorf("entries = %v, want every one held", got)
		}
	})

	t.Run("only names not starting with _ count among those it may drop", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 6)
		var own []sessionindex.Entry
		for i, name := range []string{"_one", "_two", "_three"} {
			own = append(own, entryOf(w.live(name, 10+i)))
		}
		w.seed(append(entriesOf(w, names), own...)...)
		w.poll()

		for _, name := range names[:3] {
			w.fake.Remove(name)
		}
		w.after(5 * time.Second)
		w.after(dropWait)

		if got, want := w.names(), append([]string{"_one", "_three", "_two"}, names...); !slices.Equal(got, want) {
			t.Errorf("entries = %v, want %v: three of six missing is a mass vanish", got, want)
		}
	})

	t.Run("only names not starting with _ count missing", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 6)
		own := []sessionindex.Entry{
			{Name: "_one", CreatedAt: w.thisBoot(0), PID: 1},
			{Name: "_two", CreatedAt: w.thisBoot(0), PID: 2},
			{Name: "_three", CreatedAt: w.thisBoot(0), PID: 3},
		}
		w.seed(append(entriesOf(w, names), own...)...)
		w.poll()

		for _, name := range names[:2] {
			w.fake.Remove(name)
		}
		w.after(5 * time.Second)
		w.after(dropWait)

		if got, want := w.names(), append([]string{"_one", "_three", "_two"}, names[2:]...); !slices.Equal(got, want) {
			t.Errorf("entries = %v, want %v: two of six missing is no mass vanish", got, want)
		}
	})

	t.Run("entries that may predate this boot count in neither the missing nor those it may drop", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 4)
		var failed []sessionindex.Entry
		for i := range 6 {
			failed = append(failed, sessionindex.Entry{Name: fmt.Sprintf("restore-%d", i), CreatedAt: w.beforeBoot(), PID: 100 + i})
		}
		w.seed(append(entriesOf(w, names), failed...)...)
		w.poll()

		for _, name := range names {
			w.fake.Remove(name)
		}
		w.after(5 * time.Second)
		w.after(dropWait)
		w.after(time.Minute)

		if got := w.names(); len(got) != 10 {
			t.Errorf("entries = %v, want all ten kept: every session of this boot gone is a mass vanish beside six failed restores", got)
		}
	})

	t.Run("an entry that may predate this boot is not counted missing", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 3)
		saved := []sessionindex.Entry{
			{Name: "saved-1", CreatedAt: w.beforeBoot()},
			{Name: "saved-2", CreatedAt: w.beforeBoot()},
			{Name: "saved-3"},
		}
		w.seed(append(entriesOf(w, names), saved...)...)
		w.fake.Remove(names[0])

		w.poll()
		w.after(dropWait)

		if _, ok := w.entry(names[0]); ok {
			t.Errorf("%s is kept, want it dropped: one entry of this boot missing is no mass vanish", names[0])
		}
	})
}

// A session went at some moment between the last listing that showed it and
// the first that didn't, so listings tell only whether two could have gone
// together.
func TestPoll_HoldsSessionsThatCouldHaveGoneTogether(t *testing.T) {
	const ms = time.Millisecond
	every := func(spacing time.Duration, n int) []time.Duration {
		var polls []time.Duration
		for i := range n {
			polls = append(polls, time.Duration(i+1)*spacing)
		}
		return polls
	}
	for _, tc := range []struct {
		name  string
		total int
		ends  []time.Duration
		polls []time.Duration
		// holds is how many sessions each hold logs, in order.
		holds []int64
	}{
		{"three of six ending within 9 s, polls 5.005 s apart", 6,
			[]time.Duration{5000 * ms, 9500 * ms, 14000 * ms}, every(5005*ms, 3), []int64{3}},
		{"three of six ending within 9 s, polls 6 s apart", 6,
			[]time.Duration{5900 * ms, 11900 * ms, 14900 * ms}, every(6000*ms, 3), []int64{3}},
		{"six ending in one second, two before a poll and four after it, the next 13 s late", 6,
			[]time.Duration{4900 * ms, 4900 * ms, 5100 * ms, 5100 * ms, 5100 * ms, 5100 * ms}, []time.Duration{5000 * ms, 18000 * ms}, []int64{6}},
		{"three, then two more by the next poll", 6,
			[]time.Duration{4000 * ms, 4000 * ms, 4000 * ms, 6000 * ms, 6000 * ms}, every(5000*ms, 2), []int64{3, 2}},
		{"two, then three more by the next poll", 6,
			[]time.Duration{4000 * ms, 4000 * ms, 6000 * ms, 6000 * ms, 6000 * ms}, every(5000*ms, 2), []int64{5}},
		{"one after another, each soon after one held", 6,
			[]time.Duration{3000 * ms, 3000 * ms, 3000 * ms, 13000 * ms, 23000 * ms}, every(4000*ms, 6), []int64{3, 1, 1}},
		{"one after another, each soon before the next, the last soon before the first of the three held", 8,
			[]time.Duration{3000 * ms, 13000 * ms, 25000 * ms, 33000 * ms, 33000 * ms}, every(4000*ms, 9), []int64{5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			names := stageLive(w, tc.total)
			w.poll()
			sink := logtest.Install(t)

			w.play(names, tc.ends, tc.polls)
			w.after(dropWait)
			w.after(time.Minute)

			if got := w.names(); !slices.Equal(got, names) {
				t.Errorf("entries = %v, want every one held", got)
			}
			if got, want := w.owed(), names[:len(tc.ends)]; !slices.Equal(got, want) {
				t.Errorf("owed a restore = %v, want %v", got, want)
			}
			var holds []int64
			for _, rec := range sink.Records().Matching("sessions", "drops-held") {
				holds = append(holds, rec.IntAttr(t, "sessions"))
			}
			if !slices.Equal(holds, tc.holds) {
				t.Errorf("holds logged = %v, want %v", holds, tc.holds)
			}
		})
	}

	t.Run("one a slow listing showed may have gone as soon as it began", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 6)
		w.poll()

		w.fake.Remove(names[0])
		w.after(5 * time.Second)
		w.race.afterList = func() {
			for _, name := range names[1:3] {
				w.fake.Remove(name)
			}
			w.clock.at = w.clock.at.Add(12 * time.Second)
		}
		w.after(5 * time.Second)
		w.after(3 * time.Second)
		w.after(dropWait)
		w.after(time.Minute)

		if got := w.names(); !slices.Equal(got, names) {
			t.Errorf("entries = %v, want every one held", got)
		}
	})

	t.Run("one a slow listing missed may have gone as late as it ended", func(t *testing.T) {
		w := newWorld(t)
		names := stageLive(w, 6)
		w.poll()

		w.fake.Remove(names[0])
		w.race.afterList = func() { w.clock.at = w.clock.at.Add(12 * time.Second) }
		w.after(5 * time.Second)
		w.after(3 * time.Second)
		for _, name := range names[1:3] {
			w.fake.Remove(name)
		}
		w.after(5 * time.Second)
		w.after(dropWait)
		w.after(time.Minute)

		if got := w.names(); !slices.Equal(got, names) {
			t.Errorf("entries = %v, want every one held", got)
		}
	})
}

func TestPoll_ReplaceIsNoDrop(t *testing.T) {
	w := newWorld(t)
	w.live("api", 1)
	w.seed(labelled(w.thisBoot(0), 1717))
	sink := logtest.Install(t)

	w.poll()

	if dropped := sink.Records().Matching("sessions", "session dropped"); len(dropped) != 0 {
		t.Errorf("a replace logged %d drops, want none", len(dropped))
	}
	sink.Records().Matching("sessions", "replace").Only(t, "the replace")
}

// stageLive holds n live sessions of this boot, each with its entry, and
// returns their names in order.
func stageLive(w *world, n int) []string {
	w.t.Helper()
	var names []string
	for i := range n {
		names = append(names, fmt.Sprintf("s%d", i))
		w.live(names[i], i)
	}
	w.seed(entriesOf(w, names)...)
	return names
}

// entriesOf is the entry of each held session named.
func entriesOf(w *world, names []string) []sessionindex.Entry {
	var entries []sessionindex.Entry
	for i, name := range names {
		entries = append(entries, sessionindex.Entry{Name: name, CreatedAt: w.thisBoot(i), PID: 4000 + i})
	}
	return entries
}
