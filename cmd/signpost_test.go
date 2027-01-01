package cmd

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/runnertoken"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

func TestSignpostReader(t *testing.T) {
	created := time.Now().Add(-time.Hour).Truncate(time.Second).UTC()
	snoozedAt := created.Add(time.Minute)
	killedAt := created.Add(2 * time.Minute)
	live := backend.Session{Name: takenSession, Dir: "/work/api", Created: created, PID: 4242, Answered: true}
	saved := sessionindex.Entry{Name: takenSession, Label: "api work", CreatedAt: created, PID: 4242}
	asleep := func(by sessionindex.AsleepBy) sessionindex.Entry {
		e := saved
		e.Owed, e.Asleep = true, sessionindex.Asleep{At: snoozedAt, By: by}
		return e
	}
	running := tui.Session{Name: takenSession, Label: "api work", Cwd: "/work/api", Created: created, PID: 4242, Doing: agents.Doing{Mark: agents.Shell, Since: created}}
	throughPortal := backend.ClientEnv{{Name: runnertoken.Var, Value: runnerToken}}
	unseen := backend.ClientEnv{{Name: runnertoken.Var, Value: runnertoken.Unseen}}
	shown := time.Now().Add(-time.Minute)
	// killed is how it shows once killed at at.
	killed := func(at time.Time) tui.Session {
		return tui.Session{Name: takenSession, Label: "api work", Killed: at.UTC()}
	}
	ending := func(t *testing.T) {
		t.Helper()
		if err := state.Snoozing.Set(os.Getenv("PORTAL_STATE_DIR"), takenSession); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name  string
		entry sessionindex.Entry
		stage func(f *backendtest.Fake, runners *runnersFake)
		want  tui.Sighting
	}{
		{"running, a terminal of Portal's on it", saved, func(f *backendtest.Fake, _ *runnersFake) {
			f.Add(live)
			f.SetLeaderEnv(takenSession, throughPortal)
		}, tui.Sighting{Where: tui.Elsewhere, By: takeAt, Session: running}},
		{"running, a raw zmx client on it, whose place no take recorded", saved, func(f *backendtest.Fake, _ *runnersFake) {
			f.Add(live)
			f.SetLeaderEnv(takenSession, aLeader)
		}, tui.Sighting{Where: tui.Elsewhere, Session: running}},
		{"running, a new session's stand-in for a terminal on it alone, which nobody sees", saved, func(f *backendtest.Fake, _ *runnersFake) {
			f.Add(live)
			f.SetLeaderEnv(takenSession, unseen)
		}, tui.Sighting{Where: tui.InBackground, Session: running}},
		{"running, a raw zmx client on it beside that stand-in", saved, func(f *backendtest.Fake, _ *runnersFake) {
			f.Add(live)
			f.SetLeaderEnv(takenSession, unseen)
			f.SetAttached(takenSession, 1)
		}, tui.Sighting{Where: tui.Elsewhere, Session: running}},
		{"running with no terminal on it", saved, func(f *backendtest.Fake, _ *runnersFake) { f.Add(live) },
			tui.Sighting{Where: tui.InBackground, Session: running}},
		{"snoozed", asleep(sessionindex.AsleepBySnooze), func(*backendtest.Fake, *runnersFake) {}, tui.Sighting{
			Where: tui.Snoozed,
			Session: tui.Session{
				Name: takenSession, Label: "api work", Asleep: true, Snoozed: true,
				Doing: agents.Doing{Mark: agents.Shell, Since: snoozedAt},
			},
		}},
		{"being snoozed, its snooze yet to settle", asleep(sessionindex.AsleepBySnooze), func(_ *backendtest.Fake, runners *runnersFake) {
			ending(t)
			runners.onLock = func(string) {}
		}, tui.Sighting{
			Where: tui.Snoozed,
			Session: tui.Session{
				Name: takenSession, Label: "api work", Asleep: true, Snoozed: true,
				Doing: agents.Doing{Mark: agents.Shell, Since: snoozedAt},
			},
		}},
		{"being killed, marked asleep until it is known to have ended", asleep(sessionindex.AsleepBySnooze), func(_ *backendtest.Fake, runners *runnersFake) {
			ending(t)
			runners.onLock = func(string) { killEntryAt(t, takenSession, killedAt) }
		}, tui.Sighting{Where: tui.Killed, Session: killed(killedAt)}},
		{"killed", saved, func(*backendtest.Fake, *runnersFake) { killEntryAt(t, takenSession, killedAt) },
			tui.Sighting{Where: tui.Killed, Session: killed(killedAt)}},
		{"killed, its time up", saved, func(*backendtest.Fake, *runnersFake) {
			killEntryAt(t, takenSession, time.Now().Add(-tui.KilledFor))
		}, tui.Sighting{Where: tui.Ended}},
		{"killed, then opened by another as it was read", saved, func(f *backendtest.Fake, _ *runnersFake) {
			killEntryAt(t, takenSession, killedAt)
			f.Add(live)
		}, tui.Sighting{Where: tui.InBackground, Session: tui.Session{
			Name: takenSession, Cwd: "/work/api", Created: created, PID: 4242, Doing: agents.Doing{Mark: agents.Shell, Since: created},
		}}},
		{"asleep since a stop", asleep(sessionindex.AsleepByStop), func(*backendtest.Fake, *runnersFake) {}, tui.Sighting{Where: tui.Ended}},
		{"gone, its entry kept for the saver to drop", saved, func(*backendtest.Fake, *runnersFake) {}, tui.Sighting{Where: tui.Ended}},
		{"gone, its entry with it", sessionindex.Entry{Name: "blog-c3d4", CreatedAt: created}, func(*backendtest.Fake, *runnersFake) {}, tui.Sighting{Where: tui.Ended}},
		{"opened as its end was read", saved, func(f *backendtest.Fake, runners *runnersFake) {
			runners.onLock = func(string) { f.Add(live) }
		}, tui.Sighting{Where: tui.InBackground, Session: running}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake, runners := backendtest.New(), &runnersFake{takenBy: takeAt}
			saveIndex(t, isolateStateDir(t), tc.entry)
			tc.stage(fake, runners)

			got, err := signpostReader{ctx: context.Background(), b: fake, runners: runners}.Sight(tui.Signpost{Session: takenSession, Since: shown})
			got.Session.Doing.Since = got.Session.Doing.Since.UTC()
			if err != nil || got != tc.want {
				t.Errorf("Sight = %+v, %v\nwant %+v", got, err, tc.want)
			}
			if tc.want.By != "" && (len(runners.takenSince) != 1 || !runners.takenSince[0].Equal(shown)) {
				t.Errorf("read the record since %v, want since it left that terminal, %v", runners.takenSince, shown)
			}
		})
	}

	// A screen can be left up for days, and every take and every snooze waits for that lock.
	for name, kill := range map[string]bool{"snoozed": false, "killed": true} {
		t.Run(name+" and settled, it is read without the session's lock", func(t *testing.T) {
			saveIndex(t, isolateStateDir(t), asleep(sessionindex.AsleepBySnooze))
			if kill {
				killEntry(t, takenSession)
			}
			runners := &runnersFake{}

			_, err := signpostReader{ctx: t.Context(), b: backendtest.New(), runners: runners}.Sight(tui.Signpost{Session: takenSession})
			if err != nil || len(runners.locked) != 0 {
				t.Errorf("Sight took %d locks, %v; want none", len(runners.locked), err)
			}
		})
	}

	t.Run("running, that stand-in giving way to a person's terminal as the two are told apart", func(t *testing.T) {
		saveIndex(t, isolateStateDir(t), saved)
		fake := backendtest.New(live)
		fake.SetLeaderEnv(takenSession, unseen)
		b := takenAsCounted{fake, func() { fake.SetLeaderEnv(takenSession, throughPortal) }}

		got, err := signpostReader{ctx: context.Background(), b: b, runners: &runnersFake{takenBy: takeAt}}.Sight(tui.Signpost{Session: takenSession})
		if err != nil || got.Where != tui.Elsewhere || got.By != takeAt {
			t.Errorf("Sight = %+v, %v; want it elsewhere, by %s", got, err, takeAt)
		}
	})

	for name, stage := range map[string]func(t *testing.T, f *backendtest.Fake, dir string){
		"that doesn't answer": func(_ *testing.T, f *backendtest.Fake, _ string) {
			f.Fail(backendtest.OpSession, backend.ErrTimeout)
		},
		"whose terminals can't be read": func(_ *testing.T, f *backendtest.Fake, _ string) {
			f.Fail(backendtest.OpAttached, backend.ErrUnreadableClient)
		},
		"whose entry can't be read": func(t *testing.T, _ *backendtest.Fake, dir string) { writeSessionsJSON(t, dir, []byte("{")) },
		"gone, whose entry can't be read": func(t *testing.T, f *backendtest.Fake, dir string) {
			f.Remove(takenSession)
			writeSessionsJSON(t, dir, []byte("{"))
		},
	} {
		t.Run("a session "+name+" is no answer", func(t *testing.T) {
			dir := isolateStateDir(t)
			saveIndex(t, dir, saved)
			fake := backendtest.New(live)
			stage(t, fake, dir)

			if got, err := (signpostReader{ctx: context.Background(), b: fake, runners: &runnersFake{}}).Sight(tui.Signpost{Session: takenSession}); err == nil {
				t.Errorf("Sight = %+v, want an error", got)
			}
		})
	}
}

// takenAsCounted has a session taken as its terminals are counted.
type takenAsCounted struct {
	*backendtest.Fake
	taken func()
}

func (b takenAsCounted) Attached() (map[string]backend.Terminals, error) {
	b.taken()
	return b.Fake.Attached()
}
