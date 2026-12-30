package cmd

import (
	"context"
	"errors"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/runnertoken"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/spawntest"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

// slowBackend is the Fake, taking a while over what a kill, a snooze or a rename
// asks of it first.
type slowBackend struct {
	endingBy
	takes time.Duration
}

func (b slowBackend) Kill(ctx context.Context, name string) error {
	time.Sleep(b.takes)
	return b.Fake.Kill(ctx, name)
}

func (b slowBackend) Exists(ctx context.Context, name string) (bool, error) {
	time.Sleep(b.takes)
	return b.Fake.Exists(ctx, name)
}

func stageSlow(t *testing.T, fake *backendtest.Fake, takes time.Duration) {
	t.Helper()
	withBackendDeps(t, BackendDeps{Backend: slowBackend{endingBy{Fake: fake}, takes}})
}

// What is asked of api, which the pickers open on.
var (
	killKeys   = []pickerStep{typed('k')}
	renameKeys = []pickerStep{typed('r'), typed('!'), typedCode(tea.KeyEnter)}
	snoozeKeys = []pickerStep{typed('z')}
)

func thenKeys(first, then []pickerStep) []pickerStep {
	return append(append([]pickerStep{}, first...), then...)
}

// assertKilled holds api ended, with no entry of it.
func assertKilled(t *testing.T, fake *backendtest.Fake, dir string) {
	t.Helper()
	if _, running := fake.Held("api-x7Kd9a"); running {
		t.Error("the session runs still, want it killed")
	}
	assertIndexLacks(t, dir, "api-x7Kd9a")
}

func assertRenamed(t *testing.T, _ *backendtest.Fake, dir string) {
	t.Helper()
	idx, err := sessionindex.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if e, _ := idx.Lookup("api-x7Kd9a"); e.Label != "api work!" {
		t.Errorf("its label is %q, want the one typed", e.Label)
	}
}

// doneToSessions is each thing a picker does to a session, how it is told of, what is said
// of one no picker was up to tell of, and the keys that then open blog, the only other.
var doneToSessions = map[string]struct {
	keys []pickerStep
	done string
	told string
	is   func(t *testing.T, fake *backendtest.Fake, dir string)
	open []pickerStep
}{
	"a kill":   {killKeys, "killed", "Killed api work. It's under Killed for a week.\n", assertKilled, []pickerStep{typedCode(tea.KeyEnter)}},
	"a rename": {renameKeys, "renamed", "", assertRenamed, []pickerStep{typedCode(tea.KeyDown), typedCode(tea.KeyEnter)}},
	"a snooze": {snoozeKeys, "snoozed", "", assertSnoozed, []pickerStep{typedCode(tea.KeyEnter)}},
}

func TestOpen_SeesWhatItDoesToASessionThroughAsItsPickerIsQuit(t *testing.T) {
	quit := func(t *testing.T, keys []pickerStep, takes time.Duration) (fake *backendtest.Fake, dir, said string, took time.Duration) {
		t.Helper()
		fake, dir, _ = stageSnoozable(t)
		stageRealPickers(t, fake, thenKeys(keys, []pickerStep{typed('q')}))
		stageSlow(t, fake, takes)
		began := time.Now()
		_, stderr, err := runRootCmd(t, "open")
		took = time.Since(began)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		// What is still under way ends before the bubble does.
		time.Sleep(time.Minute)
		return fake, dir, stderr.String(), took
	}
	for name, tt := range doneToSessions {
		t.Run(name+", saying nothing of the wait for one that takes a moment", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fake, dir, said, _ := quit(t, tt.keys, 100*time.Millisecond)
				if tt.is(t, fake, dir); said != tt.told {
					t.Errorf("stderr = %q, want %q", said, tt.told)
				}
			})
		})
		t.Run(name+", naming one that takes a while, the screen showing nothing meanwhile", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fake, dir, said, _ := quit(t, tt.keys, 4*time.Second)
				tt.is(t, fake, dir)
				if want := "Waiting for api work to be " + tt.done + "…\n" + tt.told; said != want {
					t.Errorf("stderr = %q, want %q", said, want)
				}
			})
		})
		t.Run(name+", for 6s and no longer", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, _, said, took := quit(t, tt.keys, 20*time.Second)
				want := "Waiting for api work to be " + tt.done + "…\n" +
					"Portal stopped waiting for api work to be " + tt.done + ", and doesn't know whether it was.\n"
				if said != want || took != 6*time.Second {
					t.Errorf("after %v stderr = %q, want after 6s %q", took, said, want)
				}
			})
		})
	}
}

func TestOpen_WaitsForAllItsPickerLeft6sInAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake, _, _ := stageSnoozable(t)
		stageRealPickers(t, fake, thenKeys(killKeys, append(renameKeys, typed('q'))))
		stageSlow(t, fake, 20*time.Second)

		began := time.Now()
		_, stderr, err := runRootCmd(t, "open")
		took := time.Since(began)
		time.Sleep(time.Minute)

		if said := stderr.String(); err != nil || took != 6*time.Second || !strings.Contains(said, "api work to be killed, and") || !strings.Contains(said, "blog-c3d4 to be renamed, and") {
			t.Errorf("open = %v after %v, saying %q; want both given up on after 6s", err, took, said)
		}
	})
}

// Attaching a session itself, Portal lives on, and what it is doing to another with
// it.
func TestOpen_WhatItDoesToASessionGoesOnBesideAnAttach(t *testing.T) {
	const takes, attached = 3 * time.Second, 2500 * time.Millisecond
	type attach struct {
		rec     *attachRecorder
		pickers *realPickers
		fake    *backendtest.Fake
		dir     string
		began   time.Duration
	}
	stage := func(t *testing.T, keys []pickerStep, ends runResult) *attach {
		t.Helper()
		a := &attach{}
		a.fake, a.dir, a.rec = stageSnoozable(t)
		a.pickers = stageRealPickers(t, a.fake, keys, []pickerStep{typedCode(tea.KeyDown), typed('q')})
		stageSlow(t, a.fake, takes)
		start := time.Now()
		ends.ended = func() {
			a.began = time.Since(start)
			time.Sleep(attached)
		}
		a.rec.answer(ends)
		return a
	}
	open := func(t *testing.T) (stderr string) {
		t.Helper()
		_, errs, err := runRootCmd(t, "open")
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		return errs.String()
	}

	for name, tt := range doneToSessions {
		t.Run(name+", and beside the next picker, which waits for none of it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := stage(t, thenKeys(tt.keys, tt.open), outcome(attachkeys.Detach))
				var next time.Duration
				start := time.Now()
				a.pickers.landed = func() { next = time.Since(start) }
				said := open(t)
				tt.is(t, a.fake, a.dir)
				if said != tt.told || a.began != 0 || a.rec.onlyRun(t).Session != "blog-c3d4" || len(a.pickers.opened) != 2 || next != attached {
					t.Errorf("attached %q after %v, saying %q, the last of %d pickers up after %v; want blog at once, no wait told of, and another picker as it is left", ranSessions(a.rec), a.began, said, len(a.pickers.opened), next)
				}
			})
		})
		t.Run(name+", seen through before Portal exits", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := stage(t, thenKeys(tt.keys, tt.open), outcome(attachkeys.DetachToShell))
				if said := open(t); said != tt.told || a.began != 0 {
					t.Errorf("attached after %v, saying %q; want at once, and %q said", a.began, said, tt.told)
				}
				tt.is(t, a.fake, a.dir)
			})
		})
		t.Run(name+", seen through before an exec", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := stage(t, thenKeys(tt.keys, tt.open), runResult{err: runner.ErrNoTerminal})
				a.rec.onExec = func() { tt.is(t, a.fake, a.dir) }
				if said := open(t); len(a.rec.execs) != 1 || said != tt.told {
					t.Errorf("%d execs ran, saying %q; want one, and %q said", len(a.rec.execs), said, tt.told)
				}
			})
		})
	}

	const why = "api work isn't answering, so it hasn't ended yet, and may still. It'll be asleep if it does."
	t.Run("the next picker says why one had failed, and it is said once", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			a := stage(t, thenKeys(killKeys, doneToSessions["a kill"].open), outcome(attachkeys.Detach))
			stageSlow(t, a.fake, time.Second)
			a.fake.Fail(backendtest.OpKill, backend.ErrTimeout)
			said := open(t)
			if len(a.pickers.opened) != 2 || !strings.Contains(a.pickers.opened[1], why) {
				t.Errorf("the pickers opened on\n%s\nwant the second saying %q", strings.Join(a.pickers.opened, "\n"), why)
			}
			if said != why+"\n" { // Quit within 3s, unread.
				t.Errorf("stderr = %q, want it once, the picker quit before it could be read", said)
			}
		})
	})
	t.Run("Portal says why one failed before an exec, once", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			a := stage(t, thenKeys(killKeys, doneToSessions["a kill"].open), runResult{err: runner.ErrNoTerminal})
			a.fake.Fail(backendtest.OpKill, backend.ErrTimeout)
			if said := open(t); said != why+"\n" || len(a.rec.execs) != 1 {
				t.Errorf("stderr = %q over %d execs, want %q", said, len(a.rec.execs), why)
			}
		})
	})
	t.Run("Portal says why one failed as it exits", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			a := stage(t, thenKeys(killKeys, doneToSessions["a kill"].open), outcome(attachkeys.DetachToShell))
			a.fake.Fail(backendtest.OpKill, backend.ErrTimeout)
			if said := open(t); said != why+"\n" {
				t.Errorf("stderr = %q, want %q", said, why)
			}
		})
	})
}

func TestOpen_TellsWhyEachOfTwoThatLookAlikeWasNotAttached(t *testing.T) {
	up, down, enter := typedCode(tea.KeyUp), typedCode(tea.KeyDown), typedCode(tea.KeyEnter)
	for name, tt := range map[string]struct {
		then []pickerStep
		says int
	}{"one after the other": {[]pickerStep{rested, up, enter}, 2}, "one of them twice": {[]pickerStep{rested, enter}, 1}} {
		t.Run(name, func(t *testing.T) {
			fake, dir, rec := stageSnoozable(t)
			blog, _ := fake.Held("blog-c3d4")
			saveIndex(t, dir, sessionindex.Entry{Name: "api-x7Kd9a", Label: "work", CreatedAt: joinCreated, PID: 4242}, sessionindex.Entry{Name: "blog-c3d4", Label: "work", CreatedAt: blog.Created, PID: blog.PID})
			rec.answer(runResult{err: backend.ErrTimeout}, runResult{err: backend.ErrTimeout})
			stageRealPickers(t, fake, []pickerStep{down, enter}, tt.then, []pickerStep{typed('q')})

			_, stderr, err := runRootCmd(t, "open")

			const why = "session work is not answering; nothing was opened\n"
			if said := stderr.String(); err != nil || said != strings.Repeat(why, tt.says) {
				t.Errorf("open = %v, saying %q, want %q %d times", err, said, why, tt.says)
			}
		})
	}
}

// A picker its attach has failed comes back to tell why, until that has been read.
func TestOpen_WhyAnAttachFailedStaysUntilItIsRead(t *testing.T) {
	const why = "No session found: blog-c3d4"
	fake, _ := stageAttach(t, "api-x7Kd9a", "blog-c3d4")
	isolateStateDir(t)
	pickers := stageRealPickers(t, fake, []pickerStep{typedCode(tea.KeyDown), typedCode(tea.KeyEnter)}, []pickerStep{typedCode(tea.KeyDown), typed('q')})
	pickers.landed = func() { fake.Remove("blog-c3d4") }

	_, stderr, err := runRootCmd(t, "open")

	if err != nil || len(pickers.opened) != 2 || !strings.Contains(pickers.opened[1], why) || !strings.Contains(pickers.shown[1][0], why) {
		t.Fatalf("open = %v, the pickers showing\n%s\nwant the second saying %q, a key pressed since", err, strings.Join(append(pickers.opened, pickers.shown[len(pickers.shown)-1]...), "\n"), why)
	}
	if stderr.String() != why+"\n" {
		t.Errorf("stderr = %q, want %q, the picker quit before it could be read", stderr.String(), why)
	}
}

// A terminal that ignores OSC 111 keeps Portal's colour until it is given its own
// back, and one that tells of its turns goes on telling of them, which a ctrl+c during a
// wait would leave them at.
func TestOpen_GivesTheTerminalBackBeforeItWaits(t *testing.T) {
	setBack := ansi.ResetModeLightDark + ansi.ResetBackgroundColor + ansi.SetBackgroundColor("#123456")
	// open is what stdout held as the kill the picker was quit on ended.
	open := func(t *testing.T, ended error) (then string, err error) {
		t.Helper()
		fake, _, _ := stageSnoozable(t)
		stageRealPickers(t, fake, thenKeys(killKeys, []pickerStep{typed('q')}))
		run := runProgramFunc
		withFuncSeam(t, &runProgramFunc, func(m tui.Model, _ <-chan struct{}) (tea.Model, error) {
			quit, _ := run(m, nil)
			answered, _ := quit.Update(tea.BackgroundColorMsg{Color: color.RGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xff}})
			return answered, ended
		})
		written := stageStdout(t)
		withBackendDeps(t, BackendDeps{Backend: endingBy{Fake: fake, before: func() {
			time.Sleep(time.Second)
			then = written()
		}}})
		_, _, err = runRootCmd(t, "open")
		return then, err
	}

	t.Run("the picker quit", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			if then, err := open(t, nil); err != nil || then != setBack {
				t.Errorf("open = %v, stdout holding %q in the wait, want %q", err, then, setBack)
			}
		})
	})
	t.Run("the picker ended by an error", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			boom := errors.New("boom")
			if then, err := open(t, boom); !errors.Is(err, boom) || then != setBack {
				t.Errorf("open = %v, stdout holding %q in the wait, want %v and %q", err, then, boom, setBack)
			}
		})
	})
}

// stageStdout has Portal's stdout go to a file, giving what is in it so far.
func stageStdout(t *testing.T) (written func() string) {
	t.Helper()
	out, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = out.Close() })
	withFuncSeam(t, &os.Stdout, out)
	return func() string {
		so, err := os.ReadFile(out.Name())
		if err != nil {
			t.Error(err)
		}
		return string(so)
	}
}

// What a pick is handed the terminal for would be typed each turn between light and dark.
func TestOpen_GivesTheTerminalBackBeforeItsPickHasIt(t *testing.T) {
	pick := func(t *testing.T, inside bool, attaches func(rec *attachRecorder, now func())) {
		t.Helper()
		fake, rec := stageAttach(t, "api-x7Kd9a", "blog-c3d4")
		isolateStateDir(t)
		if inside {
			fake.SetCurrent("api-x7Kd9a")
		}
		stageRealPickers(t, fake, []pickerStep{typedCode(tea.KeyDown), typedCode(tea.KeyEnter)})
		written, handed := stageStdout(t), 0
		attaches(rec, func() {
			handed++
			if got, want := written(), ansi.ResetModeLightDark+ansi.ResetBackgroundColor; got != want {
				t.Errorf("stdout holds %q as the pick has the terminal, want %q", got, want)
			}
		})
		if _, _, err := runRootCmd(t, "open"); err != nil || handed != 1 {
			t.Errorf("open = %v, the terminal handed on %d times, want once", err, handed)
		}
	}
	t.Run("an attach", func(t *testing.T) {
		pick(t, false, func(rec *attachRecorder, now func()) { rec.answer(runResult{ended: now}) })
	})
	t.Run("an exec, from inside a session", func(t *testing.T) {
		pick(t, true, func(rec *attachRecorder, now func()) { rec.onExec = now })
	})
}

// typing is keys typed in one go, a while after whatever was typed before.
type typing struct {
	after time.Duration
	keys  string
}

// stageTypedPickers has each picker Portal opens run as it does, but on a terminal that
// is only what it drew, each typed in by its script in turn. Call it in a bubble.
func stageTypedPickers(t *testing.T, scripts ...[]typing) (opened *[]time.Duration, drawn func() string) {
	t.Helper()
	stageRealPickers(t, nil)
	began, screen := time.Now(), &syncBuffer{}
	opened = &[]time.Duration{}
	withFuncSeam(t, &runProgramFunc, func(m tui.Model, closed <-chan struct{}) (tea.Model, error) {
		n := len(*opened)
		if n == len(scripts) {
			t.Fatalf("picker %d opened, want %d", n+1, len(scripts))
		}
		*opened = append(*opened, time.Since(began))
		keyboard, typed := io.Pipe()
		// Bubble Tea can't cancel a read of a pipe, only of a terminal.
		defer func() { _ = typed.Close() }()
		go func() {
			for _, step := range scripts[n] {
				time.Sleep(step.after)
				if _, err := io.WriteString(typed, step.keys); err != nil {
					return
				}
			}
		}()
		return runProgram(m, closed, tea.WithInput(keyboard), tea.WithOutput(screen), tea.WithWindowSize(120, 40), tea.WithoutSignalHandler())
	})
	return opened, func() string { return ansi.Strip(screen.String()) }
}

// A kill that goes on for longer than anything is waited for can't land under the user:
// the picker they come back to knows of it, and won't open its session.
func TestOpen_TheNextPickerHasWhatTheLastLeftUnderWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake, dir, rec := stageSnoozable(t)
		stageSlow(t, fake, 30*time.Second)
		rec.answer(runResult{out: runner.Outcome{Action: attachkeys.Detach}, ended: func() { time.Sleep(time.Second) }})
		opened, drawn := stageTypedPickers(t,
			[]typing{{time.Second, "k"}, {time.Second, "\r"}},
			[]typing{{10 * time.Second, "\x1b[A"}, {time.Second, "\r"}, {time.Minute, "q"}})

		_, stderr, err := runRootCmd(t, "open")

		if want := []time.Duration{0, 3 * time.Second}; err != nil || !slices.Equal(*opened, want) {
			t.Errorf("open = %v, its pickers up after %v, want %v", err, *opened, want)
		}
		if ran := ranSessions(rec); !slices.Equal(ran, []string{"blog-c3d4"}) || !strings.Contains(drawn(), "api work is being killed.") {
			t.Errorf("it attached %q, drawing\n%s\nwant blog alone, and why not api", ran, drawn())
		}
		assertKilled(t, fake, dir)
		if said := stderr.String(); said != "" {
			t.Errorf("stderr = %q, want nothing, the kill having ended in the picker", said)
		}
	})
}

func TestOpen_TheNextPickerSaysWhyAnActFailsWithItUp(t *testing.T) {
	const why = "api work isn't answering, so it hasn't ended yet, and may still. It'll be asleep if it does."
	synctest.Test(t, func(t *testing.T) {
		fake, _, rec := stageSnoozable(t)
		stageSlow(t, fake, 30*time.Second)
		fake.Fail(backendtest.OpKill, backend.ErrTimeout)
		rec.answer(outcome(attachkeys.Detach))
		opened, drawn := stageTypedPickers(t,
			[]typing{{time.Second, "k"}, {time.Second, "\r"}},
			[]typing{{time.Minute, "q"}})
		var before, after string
		time.AfterFunc(30*time.Second, func() { before = drawn() }) // The kill was asked for 1 s in.
		time.AfterFunc(32*time.Second, func() { after = drawn() })

		_, stderr, err := runRootCmd(t, "open")

		if err != nil || len(*opened) != 2 || strings.Contains(before, why) || !strings.Contains(after, why) {
			t.Errorf("open = %v after %d pickers, the second having drawn\n%s\nwant it to say %q as the kill fails, and not before", err, len(*opened), after, why)
		}
		if said := stderr.String(); said != "" {
			t.Errorf("stderr = %q, want nothing, the picker having said it", said)
		}
	})
}

// The same failure is told once however many pickers it came from, but of two sessions
// that look alike each is told.
func TestOpen_TellsEachFailureOnce(t *testing.T) {
	const why = "api work isn't answering, so it hasn't ended yet, and may still. It'll be asleep if it does.\n"
	for name, tt := range map[string]struct {
		blog string // its label
		then []pickerStep
		want string
	}{
		"the same session, killed again":         {"blog", thenKeys([]pickerStep{rested, typedCode(tea.KeyUp)}, killKeys), why},
		"another labelled the same, killed next": {"api work", thenKeys([]pickerStep{rested}, killKeys), why + why},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fake, dir, rec := stageSnoozable(t)
				blog := made("blog-c3d4")
				blog.PID = 4343
				fake.Remove(blog.Name)
				fake.Add(blog)
				saveIndex(t, dir, sessionindex.Entry{Name: "api-x7Kd9a", Label: "api work", CreatedAt: joinCreated, PID: 4242}, sessionindex.Entry{Name: "blog-c3d4", Label: tt.blog, CreatedAt: blog.Created, PID: blog.PID})
				rec.answer(outcome(attachkeys.Detach))
				fake.Fail(backendtest.OpKill, backend.ErrTimeout)
				stageRealPickers(t, fake, thenKeys(killKeys, []pickerStep{typedCode(tea.KeyEnter)}), append(tt.then, typed('q')))
				stageSlow(t, fake, 0)

				_, stderr, err := runRootCmd(t, "open")

				if said := stderr.String(); err != nil || said != tt.want {
					t.Errorf("open = %v, saying %q, want %q", err, said, tt.want)
				}
			})
		})
	}
}

// Its window closing quits the picker as q does, and what it was doing is seen through,
// but no longer than anything is.
func TestOpen_SeesWhatItDoesThroughAsItsWindowCloses(t *testing.T) {
	// outlast has the 6 s of every window that closed be over.
	outlast := func() {
		time.Sleep(time.Minute)
		synctest.Wait()
	}
	stage := func(t *testing.T, takes time.Duration) (fake *backendtest.Fake, dir string, signalled *[]time.Duration) {
		t.Helper()
		fake, dir, _ = stageSnoozable(t)
		stageSlow(t, fake, takes)
		stageTypedPickers(t, []typing{{time.Second, "k"}})
		withFuncSeam(t, &catchHangups, func(c chan<- os.Signal) (stop func()) {
			go func() {
				time.Sleep(2500 * time.Millisecond)
				c <- syscall.SIGHUP
			}()
			return func() {}
		})
		began := time.Now()
		signalled = &[]time.Duration{}
		withFuncSeam(t, &signalProcess, func(pid int, sig syscall.Signal) error {
			if pid != os.Getpid() || sig != syscall.SIGHUP {
				t.Errorf("sent %v to %d, want Portal's own SIGHUP", sig, pid)
			}
			*signalled = append(*signalled, time.Since(began))
			return nil
		})
		return fake, dir, signalled
	}
	open := func(t *testing.T) (took time.Duration) {
		t.Helper()
		began := time.Now()
		_, _, err := runRootCmd(t, "open")
		if err != nil {
			t.Errorf("open: %v", err)
		}
		return time.Since(began)
	}

	t.Run("a kill is seen through", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			fake, dir, _ := stage(t, 3*time.Second)
			took := open(t)
			assertKilled(t, fake, dir)
			if took != 4*time.Second {
				t.Errorf("Portal went after %v, want as the kill ends, after 4s", took)
			}
			outlast()
		})
	})
	t.Run("the signal is let end Portal 6s on, whatever holds it up", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, _, signalled := stage(t, time.Minute)
			open(t)
			outlast()
			if want := []time.Duration{8500 * time.Millisecond}; !slices.Equal(*signalled, want) {
				t.Errorf("the signal was sent on after %v, want once, 6s after it came", *signalled)
			}
		})
	})
}

// signalledWindow is a window whose SIGHUPs do as real ones would: what catches them
// hears each, and one nothing catches ends Portal.
type signalledWindow struct {
	mu      sync.Mutex
	hangups chan<- os.Signal
	// ends is how often one ended Portal, uncaught, and sentOn how long after the first
	// Portal sent itself another.
	ends   int
	sentOn []time.Duration
	first  time.Time
}

func stageSignalledWindow(t *testing.T) *signalledWindow {
	t.Helper()
	w := &signalledWindow{}
	withFuncSeam(t, &catchHangups, func(c chan<- os.Signal) (stop func()) {
		w.catch(c)
		return func() { w.catch(nil) }
	})
	withFuncSeam(t, &signalProcess, func(int, syscall.Signal) error {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.sentOn = append(w.sentOn, time.Since(w.first))
		return nil
	})
	return w
}

func (w *signalledWindow) catch(c chan<- os.Signal) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hangups = c
}

func (w *signalledWindow) hangUp() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.first.IsZero() {
		w.first = time.Now()
	}
	if w.hangups == nil {
		w.ends++
		return
	}
	select {
	case w.hangups <- syscall.SIGHUP:
	default:
	}
}

// A kill the picker left under way as blog was picked is seen through wherever Portal
// has got to as its window closes. Nothing is attached to a terminal that has gone, nor
// taken from another or brought back for it, and nobody has looked at it there.
func TestOpen_SeesWhatAPickerLeftThroughAsItsWindowCloses(t *testing.T) {
	const hungUp = 128 + int(syscall.SIGHUP)
	now := (*signalledWindow).hangUp
	soon := func(w *signalledWindow) { time.AfterFunc(time.Second, w.hangUp) }
	twice := func(w *signalledWindow) { now(w); soon(w) }
	for name, tt := range map[string]struct {
		at          string // how far Portal has got as closes is run
		closes      func(w *signalledWindow)
		attach      runResult
		takes, runs int
		code        int
		looked      bool
	}{
		"as the picker closes":                      {at: "picked", closes: now},
		"before the take":                           {at: "directory", closes: now},
		"as it waits for another take or a snooze":  {at: "lock", closes: now},
		"as it takes the session":                   {at: "take", closes: now, takes: 1},
		"as it takes a session gone to sleep since": {at: "asleep", closes: now, takes: 1},
		"before an exec":                            {at: "attached", closes: soon, attach: runResult{err: runner.ErrNoTerminal}, takes: 1, runs: 1},
		"as Portal goes":                            {at: "attached", closes: soon, attach: outcome(attachkeys.DetachToShell), takes: 1, runs: 1, looked: true},
		"in the attach, and once more as Portal goes": {
			at: "attached", closes: twice, attach: runResult{out: runner.Outcome{ExitCode: hungUp}}, takes: 1, runs: 1, code: hungUp, looked: true,
		},
	} {
		for how, takes := range map[string]time.Duration{"": 3 * time.Second, ", for no more than 6s": time.Minute} {
			t.Run(name+how, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					fake, dir, rec := stageSnoozable(t)
					fake.Remove("blog-c3d4")
					fake.Add(backend.Session{Name: "blog-c3d4", Dir: "/work/blog", Created: joinCreated, PID: 5151})
					saveIndex(t, dir, sessionindex.Entry{Name: "api-x7Kd9a", Label: "api work", CreatedAt: joinCreated, PID: 4242}, sessionindex.Entry{Name: "blog-c3d4", CreatedAt: joinCreated, PID: 5151})
					w := stageSignalledWindow(t)
					reached := func(at string) {
						if at == tt.at {
							tt.closes(w)
							synctest.Wait()
						}
					}
					stageRealPickers(t, fake, thenKeys(killKeys, []pickerStep{typedCode(tea.KeyEnter)}))
					withBackendDeps(t, BackendDeps{Backend: reportingBackend{slowBackend{endingBy{Fake: fake}, takes}, func() { reached("directory") }}})
					rec.runners.onLock = func(string) { reached("lock") }
					rec.runners.onTake = func(name string) (int, error) {
						reached("take")
						if tt.at == "asleep" {
							if err := snoozeSession(context.Background(), fake, name, "tui", nil); err != nil {
								t.Error(err)
							}
							reached("asleep")
						}
						return 0, runnertoken.ErrNoRunner
					}
					withFuncSeam(t, &bringBackFunc, func(_ context.Context, name string) (restore.Brought, error) {
						t.Errorf("%s was brought back", name)
						return restore.BroughtBack, nil
					})
					run := runProgramFunc
					withFuncSeam(t, &runProgramFunc, func(m tui.Model, closed <-chan struct{}) (tea.Model, error) {
						defer reached("picked")
						return run(m, closed)
					})
					tt.attach.ended = func() { reached("attached") }
					rec.answer(tt.attach)

					_, _, err := runRootCmd(t, "open")
					w.hangUp() // It has still to write its last line of the log.

					code := 0
					if exit, ok := errors.AsType[*ExitCodeError](err); ok {
						code, err = exit.Code, nil
					}
					if err != nil || code != tt.code || len(rec.runs) != tt.runs || len(rec.execs) != 0 {
						t.Errorf("open = %v, %d, after %d attaches and %d execs; want %d after %d and none", err, code, len(rec.runs), len(rec.execs), tt.code, tt.runs)
					}
					if len(rec.runners.takes) != tt.takes {
						t.Errorf("took %+v from other terminals, want %d takes", rec.runners.takes, tt.takes)
					}
					if looked, err := state.LookedAt(dir, "blog-c3d4"); err != nil || looked.IsZero() == tt.looked {
						t.Errorf("blog was last looked at %v, %v; want it looked at %v", looked, err, tt.looked)
					}
					if how == "" {
						assertKilled(t, fake, dir)
					}
					time.Sleep(2 * time.Minute)
					synctest.Wait()
					if want := []time.Duration{tui.SeeThroughWait}; w.ends != 0 || !slices.Equal(w.sentOn, want) {
						t.Errorf("%d signals ended Portal as they came, and it sent itself one after %v, want none and %v", w.ends, w.sentOn, want)
					}
				})
			})
		}
	}
}

// reportingBackend is a slowBackend that runs reports as Portal tells a session it is
// about to attach where its work runs.
type reportingBackend struct {
	slowBackend
	reports func()
}

func (b reportingBackend) WorkDir(ctx context.Context, name string) (string, error) {
	b.reports()
	return b.Fake.WorkDir(ctx, name)
}

// The window may close as the picker is still starting.
func TestAPickerStartingAsItsWindowClosesQuits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		closed := make(chan struct{})
		close(closed)
		for range 200 {
			keyboard, typed := io.Pipe()
			unheard := time.AfterFunc(time.Second, func() { _, _ = io.WriteString(typed, "q") })
			began := time.Now()
			_, err := runProgram(buildTUIModel(testPickerDeps(), pickerLanding{}, nil), closed, tea.WithInput(keyboard), tea.WithOutput(io.Discard), tea.WithWindowSize(120, 40), tea.WithoutSignalHandler())
			unheard.Stop()
			_ = typed.Close()
			if took := time.Since(began); err != nil || took != 0 {
				t.Fatalf("it ended after %v, %v; want it to quit at once", took, err)
			}
		}
	})
}

// slowWindows opens each window in 3 s.
type slowWindows struct{ opened atomic.Int32 }

func (w *slowWindows) OpenWindow([]string) spawn.Result {
	time.Sleep(3 * time.Second)
	w.opened.Add(1)
	return spawn.Success("")
}

// The picker's caller goes on, for days under an attach or for as long as something is
// seen through, and no window is to open from behind it.
func TestOpen_OpensNoMoreWindowsAsItsWindowCloses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stageSnoozable(t)
		window, terminal := stageSignalledWindow(t), &slowWindows{}
		stageTypedPickers(t, []typing{{time.Second, "m"}, {time.Second, "\x1b[B"}, {time.Second, "m"}, {time.Second, "\x1b[B"}, {time.Second, "m"}, {time.Second, "\r"}})
		run := runProgramFunc
		withFuncSeam(t, &runProgramFunc, func(_ tui.Model, closed <-chan struct{}) (tea.Model, error) {
			deps := testPickerDeps()
			deps.Lister = fakePickerLister(backend.Session{Name: "alpha"}, backend.Session{Name: "bravo"}, backend.Session{Name: "charlie"})
			deps.Detector = fakeTerminalDetector{id: ghosttyIdentity()}
			deps.Resolve = func(spawn.Identity) (spawn.Adapter, spawn.Resolution) { return terminal, spawn.ResolutionNative }
			deps.Presence = func(string) spawn.Presence { return spawn.Present }
			deps.AckChannel = &spawntest.FakeAckChannel{}
			deps.SpawnExe = func() (string, error) { return "/opt/portal", nil }
			deps.SpawnEnv = func() (spawn.WindowEnvironment, error) { return spawn.WindowEnvironment{}, nil }
			time.AfterFunc(7*time.Second, window.hangUp)
			return run(buildTUIModel(deps, pickerLanding{}, nil), closed)
		})

		_, _, err := runRootCmd(t, "open")

		time.Sleep(time.Minute)
		synctest.Wait()
		if opened := terminal.opened.Load(); err != nil || opened != 1 {
			t.Errorf("open = %v, with %d windows opened; want the one it was opening as its own closed", err, opened)
		}
	})
}
