package cmd

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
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
	dir  string
	api  backend.Session
	// asks is how long api's program takes to be told that it is heard, and stood when an
	// unseen terminal stood in for a user's there, and until when.
	asks         time.Duration
	stood, until time.Time
}

func newWakeWorld(t *testing.T, asks time.Duration) *wakeWorld {
	t.Helper()
	w := &wakeWorld{asks: asks}
	w.fake, w.dir, w.rec = stageSnoozable(t)
	api, _ := w.fake.Held("api-x7Kd9a")
	w.api = api
	w.fake.Remove(api.Name)
	saveIndex(t, w.dir, sessionindex.Entry{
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

// open is openWith, api woken first.
func (w *wakeWorld) open(t *testing.T, keys ...pickerStep) (said string, took time.Duration) {
	t.Helper()
	return w.openWith(t, thenKeys([]pickerStep{typed('z')}, keys)...)
}

// openWith runs portal open over keys, api the first of its list and coming back by them,
// and is what it said, and how long it took.
func (w *wakeWorld) openWith(t *testing.T, keys ...pickerStep) (said string, took time.Duration) {
	t.Helper()
	stageRealPickers(t, w.fake, keys)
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
	// What takes Portal's place is zmx itself, with nothing of Portal's to answer an agent.
	runInBubble(t, "an exec that opens the session woken waits for it too", func(t *testing.T) {
		w := newWakeWorld(t, 750*time.Millisecond)
		w.fake.SetCurrent("blog-c3d4") // So the terminal is switched, by an exec that takes nothing first.
		w.rec.onExec = func() {
			if w.until.Sub(w.stood) != w.asks {
				t.Errorf("the exec came with the terminal there for %v, want %v", w.until.Sub(w.stood), w.asks)
			}
		}
		if said, _ := w.open(t, rested, opensLanded); len(w.rec.execs) != 1 || said != "" {
			t.Errorf("%d execs, saying %q; want one, and nothing said", len(w.rec.execs), said)
		}
	})
}

// opensLanded is Enter, and the open it asks for done.
var opensLanded = pickerStep{key: tea.KeyPressMsg{Code: tea.KeyEnter}, lands: true}

// Two woken, one opened by an exec: neither is cut short for the other.
func TestOpen_AnExecWaitsForEverySessionWoken(t *testing.T) {
	runInBubble(t, "both there until each is heard", func(t *testing.T) {
		w := newWakeWorld(t, 0)
		blog, _ := w.fake.Held("blog-c3d4")
		w.fake.Remove(blog.Name)
		saveIndex(t, w.dir,
			sessionindex.Entry{Name: w.api.Name, Label: "api work", CreatedAt: w.api.Created, PID: w.api.PID, Owed: true},
			sessionindex.Entry{Name: blog.Name, CreatedAt: joinCreated, PID: 4343, Owed: true})
		seedHooksFile(t, `{"api-x7Kd9a":{"on-resume":"agent --resume 41"},"blog-c3d4":{"on-resume":"agent --resume 42"}}`)
		withFuncSeam(t, &bringBackWokenFunc, func(_ context.Context, name string) (restore.Brought, error) {
			w.fake.Add(map[string]backend.Session{w.api.Name: w.api, blog.Name: blog}[name])
			return restore.BroughtBack, nil
		})
		asks := map[string]time.Duration{w.api.Name: 500 * time.Millisecond, blog.Name: 900 * time.Millisecond}
		var mu sync.Mutex
		heard := map[string]bool{}
		withFuncSeam(t, &attachUnseenFunc, func(ctx context.Context, u runner.Unseen) (bool, error) {
			select {
			case <-time.After(asks[u.Session]):
				mu.Lock()
				defer mu.Unlock()
				heard[u.Session] = true
				return true, nil
			case <-ctx.Done():
				return false, ctx.Err()
			}
		})
		w.fake.Add(backend.Session{Name: "home-e5f6", Dir: "/work", Created: joinCreated})
		w.fake.SetCurrent("home-e5f6") // As above.
		w.rec.onExec = func() {
			mu.Lock()
			defer mu.Unlock()
			if !heard[w.api.Name] || !heard[blog.Name] {
				t.Errorf("the exec came with %v heard, want both", heard)
			}
		}

		w.openWith(t, typed('z'), typedCode(tea.KeyDown), typed('z'), rested, opensLanded)

		if len(w.rec.execs) != 1 {
			t.Errorf("%d execs, want one", len(w.rec.execs))
		}
	})
}

// A session an open made waits for its user's terminal, so one the user is not opening
// after all has the unseen one, whatever else was asked of it.
func TestOpen_ASessionItsOpenMadeIsHeardThoughNobodyOpensIt(t *testing.T) {
	enter, quit := typedCode(tea.KeyEnter), typed('q')
	for name, tt := range map[string]struct {
		keys    []pickerStep
		brought restore.Brought
		stands  bool
		closed  bool
	}{
		"woken before the open lands":   {[]pickerStep{enter, typed('z'), quit}, restore.BroughtBack, true, false},
		"dropped as the user moves on":  {[]pickerStep{enter, typedCode(tea.KeyDown), quit}, restore.BroughtBack, true, false},
		"the picker quit on it":         {[]pickerStep{enter, quit}, restore.BroughtBack, true, false},
		"found running by the open":     {[]pickerStep{enter, typedCode(tea.KeyDown), quit}, restore.AlreadyLive, false, false},
		"opened":                        {[]pickerStep{opensLanded}, restore.BroughtBack, false, false},
		"its window closed":             {[]pickerStep{enter}, restore.BroughtBack, true, true},
		"its window closed as it lands": {[]pickerStep{opensLanded}, restore.BroughtBack, true, true},
	} {
		runInBubble(t, name, func(t *testing.T) {
			w := newWakeWorld(t, 750*time.Millisecond)
			made := make(chan struct{})
			withFuncSeam(t, &bringBackFunc, func(context.Context, string) (restore.Brought, error) {
				defer close(made)
				w.fake.Add(w.api)
				return tt.brought, nil
			})
			withFuncSeam(t, &bringBackWokenFunc, func(context.Context, string) (restore.Brought, error) {
				<-made
				return restore.AlreadyLive, nil
			})

			window := stageSignalledWindow(t)
			stageRealPickers(t, w.fake, tt.keys)
			run := runProgramFunc
			withFuncSeam(t, &runProgramFunc, func(m tui.Model, closed <-chan struct{}) (tea.Model, error) {
				defer func() {
					if tt.closed {
						window.hangUp()
						synctest.Wait()
					}
				}()
				return run(m, closed)
			})
			_, stderr, err := runRootCmd(t, "open")
			said := stderr.String()
			if err != nil || tt.closed && len(w.rec.runs) != 0 {
				t.Errorf("open = %v, after %d attaches", err, len(w.rec.runs))
			}
			time.Sleep(time.Minute) // Portal ends by its window within that.

			if said != "" || w.stood.IsZero() == tt.stands || w.until.Sub(w.stood) != w.asks && tt.stands {
				t.Errorf("saying %q, an unseen terminal was there for %v; want one there %v, for the %v", said, w.until.Sub(w.stood), tt.stands, w.asks)
			}
		})
	}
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
