package cmd

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/commitlock"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// recoverWorld is a live session of this boot, restored and owed nothing, that
// an older build's resume panel holds: its resume-pending flag raised, and the
// panel's last step about to run.
type recoverWorld struct {
	*hydrateWorld
	exec   *stubExecShell
	stdout bytes.Buffer
	cooked bool
	sink   *logtest.Sink
}

func newRecoverWorld(t *testing.T) *recoverWorld {
	t.Helper()
	t.Setenv("SHELL", "/bin/zsh")
	w := &recoverWorld{hydrateWorld: newHydrateWorld(t), exec: &stubExecShell{}}
	if _, err := state.Hydrating.Clear(w.stateDir, hydrateSession); err != nil {
		t.Fatal(err)
	}
	e := w.restored()
	e.Owed = false
	w.seedIndex(t, e)
	if err := state.ResumePending.Set(w.stateDir, hydrateSession); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *recoverWorld) recover(t *testing.T) {
	t.Helper()
	logger, sink := logtest.NewCaptureLogger(t)
	w.sink = sink
	runResumeRecover(resumeRecoverConfig{
		Context: t.Context(), Session: hydrateSession, Stdout: &w.stdout, Logger: logger, ExecShell: w.exec.fn(),
		CookInput: func() error { w.cooked = true; return nil },
	})
}

// asleep reports whether the session has ended and is asleep, by the one rule
// of it: a session ended that isn't is the saver's to drop.
func (w *recoverWorld) asleep(t *testing.T) bool {
	t.Helper()
	_, running := w.backend.Held(hydrateSession)
	e, held := w.entry(t)
	if running || !held {
		return false
	}
	return len(restore.Kept(t.Context(), []sessionindex.Entry{e}, nil, restore.Keeping{Rule: claimRule(w.stateDir, nil), Names: w.backend})) == 1
}

// An older build's resume panel runs whatever Portal is installed, so across
// an upgrade its last step is this build's, and the session ends with it
// unless the step hands it a shell.
func TestResumeRecover(t *testing.T) {
	t.Run("a session still waiting is left asleep, stopped rather than snoozed, its transcript the one saved, not the panel", func(t *testing.T) {
		w := newRecoverWorld(t)

		w.recover(t)

		if w.exec.called {
			t.Errorf("handed on to %q, want it left to end", w.exec.target)
		}
		if e, _ := w.entry(t); e.Asleep.By != sessionindex.AsleepByStop || e.Label != "api work" || !w.asleep(t) {
			t.Errorf("entry = %+v, want its session ended and asleep, a stop's, keeping its label", e)
		}
		if asked := w.backend.CallsTo(backendtest.OpHistory); len(asked) != 0 {
			t.Errorf("History asked %d times, want none: the panel is no transcript", len(asked))
		}
	})

	// It has done no work since a restore sent it where it is, which may only be
	// for want of its own folder. A bootstrap looked at the folders on record
	// besides, ahead of its lock, so it restores one it stops by no others.
	t.Run("the directory on record stands, wherever its panel runs", func(t *testing.T) {
		w := newRecoverWorld(t)
		e, _ := w.entry(t)
		e.Cwd = "/work/api"
		w.seedIndex(t, e)
		w.backend.SetWorkDir(hydrateSession, "/work/home")

		w.recover(t)

		if e, _ := w.entry(t); e.Cwd != "/work/api" || !w.asleep(t) {
			t.Errorf("entry = %+v, want it asleep, to come back in /work/api", e)
		}
	})

	// It ends hours, it may be, before a command replaces the saver of the build
	// that drew the panel, which reads nothing but the owed mark.
	for saver, tc := range map[string]struct {
		version string
		flagged bool
	}{
		"the older build's saver": {"1.1.5", true},
		"this build's own":        {Version(), false},
	} {
		t.Run("with "+saver+" in charge, its hydrating flag says whether that saver is to be kept off it", func(t *testing.T) {
			w := newRecoverWorld(t)
			if err := state.WriteVersionFile(w.stateDir, tc.version, nil); err != nil {
				t.Fatal(err)
			}

			w.recover(t)

			if e, _ := w.entry(t); !w.asleep(t) || w.hydrating(t) != tc.flagged || e.Asleep.Flagged != tc.flagged {
				t.Errorf("flag up = %v, entry = %+v; want it asleep, and both saying %v", w.hydrating(t), e, tc.flagged)
			}
			if kept := keepsSaverOff(w.stateDir, hydrateSession); kept != tc.flagged {
				t.Errorf("a bootstrap's sweep keeps the flag = %v, want %v", kept, tc.flagged)
			}
		})
	}

	t.Run("one answered before the upgrade is left as it is", func(t *testing.T) {
		w := newRecoverWorld(t)
		if _, err := state.ResumePending.Clear(w.stateDir, hydrateSession); err != nil {
			t.Fatal(err)
		}

		w.recover(t)

		_, running := w.backend.Held(hydrateSession)
		if e, _ := w.entry(t); e.Owed || !running || w.exec.called {
			t.Errorf("entry = %+v, running = %v, handed on = %v; want nothing done", e, running, w.exec.called)
		}
	})

	// Ended unmarked, each of these would read as one the user closed.
	for name, fail := range map[string]func(t *testing.T, w *recoverWorld){
		"whose state directory can't be found": func(t *testing.T, _ *recoverWorld) {
			for _, unset := range []string{"PORTAL_STATE_DIR", "XDG_CONFIG_HOME", "HOME"} {
				t.Setenv(unset, "")
			}
		},
		"whose flag can't be looked for": func(t *testing.T, w *recoverWorld) {
			standInTheWay(t, filepath.Join(w.stateDir, string(state.ResumePending)))
		},
		"whose snoozing flag can't be raised": func(t *testing.T, w *recoverWorld) {
			standInTheWay(t, filepath.Join(w.stateDir, state.Snoozing.String()))
		},
		"whose session doesn't answer": func(_ *testing.T, w *recoverWorld) { w.backend.StopAnswering(hydrateSession) },
		"whose entry can't be marked": func(t *testing.T, w *recoverWorld) {
			commitlock.SetTimeoutForTest(t, 20*time.Millisecond)
			held := commitlock.HoldForTest(t, w.stateDir)
			t.Cleanup(func() { _ = held.Close() })
		},
		"with no entry to bring it back by": func(t *testing.T, w *recoverWorld) {
			w.seedIndex(t, sessionindex.Entry{Name: "other", CreatedAt: testBoot})
		},
	} {
		t.Run("one "+name+" is handed its login shell, never ended", func(t *testing.T) {
			w := newRecoverWorld(t)
			before, _ := w.entry(t)
			fail(t, w)

			w.recover(t)

			if w.exec.target != "/bin/zsh" || !slices.Equal(w.exec.args, []string{"-zsh"}) {
				t.Fatalf("handed on to %q %q, want its login shell", w.exec.target, w.exec.args)
			}
			if w.stdout.String() != hydrateResetPreamble || !w.cooked {
				t.Errorf("wrote %q, terminal cooked = %v; want the panel's screen left and the modes a shell needs", w.stdout.String(), w.cooked)
			}
			w.sink.Records().WithMessage("session not put to sleep, so it has its shell").AtExactLevel(slog.LevelWarn).Only(t, "why it runs on")
			if name == "with no entry to bring it back by" {
				return
			}
			if after, held := w.entry(t); !held || after != before {
				t.Errorf("entry = %+v, %v; want it as it was, %+v: its session runs on", after, held, before)
			}
		})
	}

	t.Run("one handed its shell waits no longer, so its flags come down", func(t *testing.T) {
		w := newRecoverWorld(t)
		w.seedIndex(t)

		w.recover(t)

		if up, err := state.ResumePending.Exists(w.stateDir, hydrateSession); err != nil || up || state.Snoozing.Raised(w.stateDir, hydrateSession) {
			t.Errorf("resume-pending = %v, %v, snoozing = %v; want both down, or it isn't saved again", up, err, state.Snoozing.Raised(w.stateDir, hydrateSession))
		}
	})
}

// The panel held a session a restart stopped, and the record of it is when
// Portal ended it, which is no restart. It ran until that restart all the same,
// and the user has used Portal since, so nothing is told of it.
func TestStateResumeRecover_LeavesASessionThatRanBeforeTheRestart(t *testing.T) {
	w := newRecoverWorld(t)
	w.recover(t)
	if !w.asleep(t) {
		t.Fatal("setup: the session isn't asleep")
	}
	e, _ := w.entry(t)
	if stop := lastStop(t, w.stateDir); !stop.Took(e) || !stop.Restarted || !stop.Told {
		t.Errorf("the last stop is %+v, the entry %+v; want this boot's restart, told of, to have stopped it", stop, e)
	}
}

func TestStateResumeRecover_IgnoresWhatItIsNotToldOf(t *testing.T) {
	var got resumeRecoverConfig
	withFuncSeam(t, &resumeRecoverRunFunc, func(cfg resumeRecoverConfig) { got = cfg })

	if _, _, err := runRootCmd(t, "state", "resume-recover", "--session", hydrateSession, "--replies-owed", "1@170000", "--unheard-of"); err != nil {
		t.Fatalf("resume-recover = %v, want another build's flags ignored: a step that refused one would end the session", err)
	}
	if got.Session != hydrateSession || got.ExecShell == nil || got.CookInput == nil {
		t.Errorf("ran with %+v, want session %s and its hand-off", got, hydrateSession)
	}
}

// standInTheWay puts a file where the directory path is, so nothing beneath it
// can be made or looked for.
func standInTheWay(t *testing.T, path string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}
