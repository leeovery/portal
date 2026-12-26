package cmd

import (
	"context"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/sessionindex"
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
	killKeys   = []pickerStep{typed('k'), typed('y')}
	renameKeys = []pickerStep{typed('r'), typed('!'), typedCode(tea.KeyEnter)}
	snoozeKeys = []pickerStep{typed('z')}
)

func thenKeys(first, then []pickerStep) []pickerStep {
	return append(append([]pickerStep{}, first...), then...)
}

// assertKilled holds api ended, with nothing saved to bring it back.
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

// doneToSessions is each thing a picker does to a session, how it is told of, and the
// keys that then open blog, the only other.
var doneToSessions = map[string]struct {
	keys []pickerStep
	done string
	is   func(t *testing.T, fake *backendtest.Fake, dir string)
	open []pickerStep
}{
	"a kill":   {killKeys, "killed", assertKilled, []pickerStep{typedCode(tea.KeyEnter)}},
	"a rename": {renameKeys, "renamed", assertRenamed, []pickerStep{typedCode(tea.KeyDown), typedCode(tea.KeyEnter)}},
	"a snooze": {snoozeKeys, "snoozed", assertSnoozed, []pickerStep{typedCode(tea.KeyEnter)}},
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
		t.Run(name+", saying nothing of one that takes a moment", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fake, dir, said, _ := quit(t, tt.keys, 100*time.Millisecond)
				if tt.is(t, fake, dir); said != "" {
					t.Errorf("stderr = %q, want nothing", said)
				}
			})
		})
		t.Run(name+", naming one that takes a while, the screen showing nothing meanwhile", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fake, dir, said, _ := quit(t, tt.keys, 4*time.Second)
				tt.is(t, fake, dir)
				if want := "Waiting for api work to be " + tt.done + "…\n"; said != want {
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
		t.Run(name+", seen through before the next picker opens", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := stage(t, thenKeys(tt.keys, tt.open), outcome(attachkeys.Detach))
				a.pickers.landed = func() {
					if len(a.pickers.opened) == 2 {
						tt.is(t, a.fake, a.dir)
					}
				}
				if said := open(t); said != "" || a.began != 0 || a.rec.onlyRun(t).Session != "blog-c3d4" || len(a.pickers.opened) != 2 {
					t.Errorf("attached %q after %v, saying %q, over %d pickers; want blog at once, nothing said, and then another picker", ranSessions(a.rec), a.began, said, len(a.pickers.opened))
				}
			})
		})
		t.Run(name+", seen through before Portal exits", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := stage(t, thenKeys(tt.keys, tt.open), outcome(attachkeys.DetachToShell))
				if said := open(t); said != "" || a.began != 0 {
					t.Errorf("attached after %v, saying %q; want at once, and nothing said", a.began, said)
				}
				tt.is(t, a.fake, a.dir)
			})
		})
		t.Run(name+", seen through before an exec", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := stage(t, thenKeys(tt.keys, tt.open), runResult{err: runner.ErrNoTerminal})
				a.rec.onExec = func() { tt.is(t, a.fake, a.dir) }
				if open(t); len(a.rec.execs) != 1 {
					t.Errorf("%d execs ran, want one", len(a.rec.execs))
				}
			})
		})
	}

	const why = "session api-x7Kd9a is not answering; the kill may still land"
	t.Run("the next picker says why one failed, and it is said once", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			a := stage(t, thenKeys(killKeys, doneToSessions["a kill"].open), outcome(attachkeys.Detach))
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
// back, which a ctrl+c during a wait would have it never be.
func TestOpen_PutsTheBackgroundBackBeforeItWaits(t *testing.T) {
	setBack := ansi.SetBackgroundColor("#123456")
	// open is what stdout held as the kill the picker was quit on ended.
	open := func(t *testing.T, ended error) (then string, err error) {
		t.Helper()
		fake, _, _ := stageSnoozable(t)
		stageRealPickers(t, fake, thenKeys(killKeys, []pickerStep{typed('q')}))
		run := runProgramFunc
		withFuncSeam(t, &runProgramFunc, func(m tui.Model) (tea.Model, error) {
			quit, _ := run(m)
			answered, _ := quit.Update(tea.BackgroundColorMsg{Color: color.RGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xff}})
			return answered, ended
		})
		out, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = out.Close() })
		withFuncSeam(t, &os.Stdout, out)
		withBackendDeps(t, BackendDeps{Backend: endingBy{Fake: fake, before: func() {
			time.Sleep(time.Second)
			written, readErr := os.ReadFile(out.Name())
			if readErr != nil {
				t.Error(readErr)
			}
			then = string(written)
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
