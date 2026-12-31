package cmd

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/runnertoken"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/tui"
)

// wakeWorld is a picker's sessions as z wakes one: blog runs, and api sleeps, with a
// resume command to start.
type wakeWorld struct {
	fake *backendtest.Fake
	rec  *attachRecorder
	// asks is how long api's program takes to be told that it is heard, and stood when an
	// unseen terminal stood in for a user's there, and until when.
	asks         time.Duration
	stood, until time.Time
}

func newWakeWorld(t *testing.T, asks time.Duration) *wakeWorld {
	t.Helper()
	w := &wakeWorld{asks: asks}
	var dir string
	w.fake, dir, w.rec = stageSnoozable(t)
	api, _ := w.fake.Held("api-x7Kd9a")
	w.fake.Remove(api.Name)
	saveIndex(t, dir, sessionindex.Entry{
		Name: api.Name, Label: "api work", CreatedAt: api.Created, PID: api.PID,
		Owed: true, Asleep: sessionindex.Asleep{At: api.Created, By: sessionindex.AsleepBySnooze},
	})
	withFuncSeam(t, &bringBackWokenFunc, func(context.Context, string) (restore.Brought, error) {
		w.fake.Add(api)
		return restore.BroughtBack, nil
	})
	withFuncSeam(t, &bringBackFunc, func(context.Context, string) (restore.Brought, error) { return restore.AlreadyLive, nil })
	withFuncSeam(t, &attachUnseenFunc, func(ctx context.Context, u runner.Unseen) (bool, error) {
		if u.Session != api.Name || !w.stood.IsZero() {
			t.Errorf("an unseen terminal on %s, want one on api alone", u.Session)
		}
		w.stood = time.Now()
		defer func() { w.until = time.Now() }()
		select {
		case <-time.After(w.asks):
			return true, nil
		case <-ctx.Done():
			return false, ctx.Err()
		}
	})
	return w
}

// open runs portal open, waking api, the first of its list, and then over keys, and is what it said, and how long it took.
func (w *wakeWorld) open(t *testing.T, keys ...pickerStep) (said string, took time.Duration) {
	t.Helper()
	stageRealPickers(t, w.fake, thenKeys([]pickerStep{typed('z')}, keys))
	began := time.Now()
	_, stderr, err := runRootCmd(t, "open")
	took = time.Since(began)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, live := w.fake.Held("api-x7Kd9a"); !live {
		t.Fatal("api wasn't woken")
	}
	return stderr.String(), took
}

// An agent asks once, as it starts, whether it is heard, so what answers it outlives the
// picker it was woken in.
func TestOpen_AWokenSessionsAgentIsHeardWhateverThePickerDoes(t *testing.T) {
	quit := typed('q')
	runInBubble(t, "the picker quit at once, Portal goes as soon as it is", func(t *testing.T) {
		w := newWakeWorld(t, 750*time.Millisecond)
		if said, took := w.open(t, quit); said != "" || took != w.asks || w.until.Sub(w.stood) != w.asks {
			t.Errorf("open took %v, saying %q, the terminal there for %v; want it there for the %v, and nothing said", took, said, w.until.Sub(w.stood), w.asks)
		}
	})
	runInBubble(t, "one that takes a while is named", func(t *testing.T) {
		w := newWakeWorld(t, 3*time.Second)
		if said, took := w.open(t, quit); said != "Waiting for api work to start up…\n" || took != w.asks {
			t.Errorf("open took %v, saying %q", took, said)
		}
	})
	runInBubble(t, "one that asks nothing is waited for as long as anything is, and no longer", func(t *testing.T) {
		w := newWakeWorld(t, terminalWait)
		if said, took := w.open(t, quit); said != "Waiting for api work to start up…\n" || took != 6*time.Second {
			t.Errorf("open took %v, saying %q; want 6s", took, said)
		}
		time.Sleep(terminalWait)
	})

	toBlog := []pickerStep{typedCode(tea.KeyDown), typedCode(tea.KeyEnter)}
	runInBubble(t, "another session attached, it goes on beside", func(t *testing.T) {
		w := newWakeWorld(t, 3*time.Second)
		began, attached := time.Now(), time.Duration(-1)
		ends := outcome(attachkeys.DetachToShell)
		ends.ended = func() { attached = time.Since(began); time.Sleep(2500 * time.Millisecond) }
		w.rec.answer(ends)
		if said, took := w.open(t, toBlog...); w.rec.onlyRun(t).Session != "blog-c3d4" || attached != 0 || said != "" || took != w.asks {
			t.Errorf("attached %q after %v, saying %q, gone after %v; want blog at once, and gone once api's agent is heard", ranSessions(w.rec), attached, said, took)
		}
	})
	runInBubble(t, "an exec that takes Portal's place waits for it", func(t *testing.T) {
		w := newWakeWorld(t, 750*time.Millisecond)
		w.rec.answer(runResult{err: runner.ErrNoTerminal})
		w.rec.onExec = func() {
			if w.until.IsZero() {
				t.Error("the exec cut it short")
			}
		}
		if w.open(t, toBlog...); len(w.rec.execs) != 1 {
			t.Errorf("%d execs, want one", len(w.rec.execs))
		}
	})
	runInBubble(t, "an exec that opens the session woken doesn't, as its user's terminal is there instead", func(t *testing.T) {
		w := newWakeWorld(t, 5*time.Second)
		w.rec.answer(runResult{err: runner.ErrNoTerminal})
		enter := typedCode(tea.KeyEnter)
		enter.lands = true
		if said, took := w.open(t, rested, enter); len(w.rec.execs) != 1 || said != "" || took != pickerRest {
			t.Errorf("%d execs after %v, saying %q; want one at once", len(w.rec.execs), took, said)
		}
	})
}

func TestPickerRestorer_Wake(t *testing.T) {
	const command = `{"figures":{"on-resume":"agent --resume 41"}}`
	for name, tt := range map[string]struct {
		hooks   string
		brought restore.Brought
		cause   error
		stands  bool
		says    string
	}{
		"one with a resume command has its program heard": {command, restore.BroughtBack, nil, true, ""},
		"one with none has nothing to hear":               {`{}`, restore.BroughtBack, nil, false, ""},
		"one found running is left as it is":              {command, restore.AlreadyLive, nil, false, ""},
		"one gone is told of":                             {command, restore.NoLongerKept, nil, false, "No session found: Quarterly figures"},
		"one that can't be brought back is told of":       {command, 0, errors.New("refused"), false, "Couldn't bring back Quarterly figures: refused. It's still asleep."},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fake, _ := stageAttach(t, "figures")
				seedHooksFile(t, tt.hooks)
				withFuncSeam(t, &bringBackWokenFunc, func(context.Context, string) (restore.Brought, error) { return tt.brought, tt.cause })
				var stood []string
				withFuncSeam(t, &attachUnseenFunc, func(_ context.Context, u runner.Unseen) (bool, error) {
					stood = append(stood, u.Session)
					return true, nil
				})
				unseen := newUnseenTerminals(fake)

				err := pickerRestorer{ctx: t.Context(), unseen: unseen}.Wake(tui.Session{Name: "figures", Label: "Quarterly figures", Asleep: true})
				unseen.wait()

				said := ""
				if err != nil {
					said = err.Error()
				}
				if said != tt.says || slices.Equal(stood, []string{"figures"}) != tt.stands || len(stood) > 1 {
					t.Errorf("Wake = %q, standing in on %q; want %q, and one there %v", said, stood, tt.says, tt.stands)
				}
			})
		})
	}
}

// The unseen terminal keeps a woken session's agent company, and nobody is there.
func TestAnUnseenTerminalShowsNobodyOnItsSession(t *testing.T) {
	fake, _ := stageAttach(t, "api")
	isolateStateDir(t)
	fake.SetLeaderEnv("api", backend.ClientEnv{{Name: runnertoken.Var, Value: runnertoken.Unseen}})

	if held, err := backend.Held(t.Context(), fake, "api"); err != nil || !held {
		t.Errorf("Held = %v, %v; want it held, which its command waits for", held, err)
	}
	terminals := &terminalWatch{b: fake}
	rows, err := pickerLister{ctx: t.Context(), b: fake, terminals: terminals}.ListSessions()
	if err != nil || len(rows) != 1 || rows[0].Attached {
		t.Errorf("the picker lists %+v, %v; want api with no terminal on it", rows, err)
	}
	if out := runList(t, "--long"); !strings.Contains(out, "detached") {
		t.Errorf("portal list --long = %q, want api detached", out)
	}
	if seen := newPickerWatcher(t.TempDir(), terminals).Doing(rows); seen[0].Attached {
		t.Error("the open list came to show a terminal on it")
	}
}
