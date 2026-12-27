package cmd

import (
	"context"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/runnertoken"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/tui"
)

func TestSignpostReader(t *testing.T) {
	created := time.Now().Add(-time.Hour).Truncate(time.Second).UTC()
	snoozedAt := created.Add(time.Minute)
	live := backend.Session{Name: takenSession, Dir: "/work/api", Created: created, PID: 4242, Answered: true}
	saved := sessionindex.Entry{Name: takenSession, Label: "api work", CreatedAt: created, PID: 4242}
	asleep := func(by sessionindex.AsleepBy) sessionindex.Entry {
		e := saved
		e.Owed, e.Asleep = true, sessionindex.Asleep{At: snoozedAt, By: by, CreatedAt: created, PID: 4242}
		return e
	}
	running := tui.Session{Name: takenSession, Label: "api work", Cwd: "/work/api", Created: created, PID: 4242, Doing: agents.Doing{Mark: agents.Shell, Since: created}}
	throughPortal := backend.ClientEnv{{Name: runnertoken.Var, Value: runnerToken}}
	shown := time.Now().Add(-time.Minute)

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
		{"running with no terminal on it", saved, func(f *backendtest.Fake, _ *runnersFake) { f.Add(live) },
			tui.Sighting{Where: tui.InBackground, Session: running}},
		{"snoozed", asleep(sessionindex.AsleepBySnooze), func(*backendtest.Fake, *runnersFake) {}, tui.Sighting{
			Where: tui.Snoozed,
			Session: tui.Session{
				Name: takenSession, Label: "api work", Asleep: true, Snoozed: true,
				Doing: agents.Doing{Mark: agents.Shell, Since: snoozedAt},
			},
		}},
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
			got.Session.Slept = 0
			got.Session.Doing.Since = got.Session.Doing.Since.UTC()
			if err != nil || got != tc.want {
				t.Errorf("Sight = %+v, %v\nwant %+v", got, err, tc.want)
			}
			if tc.want.By != "" && (len(runners.takenSince) != 1 || !runners.takenSince[0].Equal(shown)) {
				t.Errorf("read the record since %v, want since it left that terminal, %v", runners.takenSince, shown)
			}
		})
	}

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
