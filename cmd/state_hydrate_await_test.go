package cmd

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/resumemode"
)

// awaitingConfig is the config of a helper whose session is being opened, held
// answering whether a terminal holds it, its log captured.
func (w *hydrateWorld) awaitingConfig(t *testing.T, exec *stubExecShell, held func() (bool, error)) (hydrateConfig, *logtest.Sink) {
	t.Helper()
	logger, sink := logtest.NewCaptureLogger(t)
	cfg := w.config(exec)
	cfg.Logger = logger
	cfg.AwaitTerminal, cfg.TerminalWait = true, terminalWait
	cfg.Held = func(context.Context, string) (bool, error) { return held() }
	cfg.HoldInput = func() (func() error, error) { return func() error { return nil }, nil }
	cfg.HookStore = hydrateStoreWithMode(t, hydrateSession, "agent --resume 41", resumemode.Unset)
	return cfg, sink
}

func TestHydrate_AwaitsItsTerminal(t *testing.T) {
	t.Run("its command starts as soon as a terminal holds the session", func(t *testing.T) {
		w := newHydrateWorld(t)
		synctest.Test(t, func(t *testing.T) {
			exec := &stubExecShell{}
			start := time.Now()
			cfg, sink := w.awaitingConfig(t, exec, func() (bool, error) { return time.Since(start) >= 3*time.Second, nil })

			runHydrate(t.Context(), cfg)

			if waited := time.Since(start); waited < 3*time.Second || waited > 3*time.Second+terminalAskEvery {
				t.Errorf("the command started after %s, want within %s of the terminal at 3s", waited, terminalAskEvery)
			}
			if !strings.Contains(strings.Join(exec.args, " "), "agent --resume 41") {
				t.Errorf("handed on to %q, want its resume command", exec.args)
			}
			sink.Records().WithMessage("terminal attached").AtExactLevel(slog.LevelInfo).Only(t, "the terminal's arrival")
			if warned := sink.Records().AtOrAboveLevel(slog.LevelWarn); len(warned) != 0 {
				t.Errorf("warned %+v, want nothing", warned)
			}
		})
	})

	t.Run("after 10 seconds with none it starts anyway, saying so", func(t *testing.T) {
		w := newHydrateWorld(t)
		synctest.Test(t, func(t *testing.T) {
			exec := &stubExecShell{}
			start := time.Now()
			cfg, sink := w.awaitingConfig(t, exec, func() (bool, error) { return false, nil })

			runHydrate(t.Context(), cfg)

			if waited := time.Since(start); waited != 10*time.Second {
				t.Errorf("the command started after %s, want 10s", waited)
			}
			if !strings.Contains(strings.Join(exec.args, " "), "agent --resume 41") {
				t.Errorf("handed on to %q, want its resume command", exec.args)
			}
			warn := sink.Records().WithMessage("started with no terminal").AtExactLevel(slog.LevelWarn).Only(t, "the wait's end")
			if err := warn.ErrorAttr(t, "error"); err == nil || !strings.Contains(err.Error(), "no terminal in 10s") {
				t.Errorf("WARN error = %v, want it to say none came in 10s", err)
			}
		})
	})

	t.Run("a session that can't be judged is asked again", func(t *testing.T) {
		w := newHydrateWorld(t)
		synctest.Test(t, func(t *testing.T) {
			exec := &stubExecShell{}
			asks := 0
			cfg, sink := w.awaitingConfig(t, exec, func() (bool, error) {
				asks++
				if asks < 4 {
					return false, backend.ErrTimeout
				}
				return true, nil
			})

			runHydrate(t.Context(), cfg)

			if asks != 4 || !exec.called {
				t.Errorf("asked %d times, handed on = %v; want 4 and the session handed on", asks, exec.called)
			}
			sink.Records().WithMessage("terminal attached").Only(t, "the terminal's arrival")
		})
	})

	t.Run("one never judged says why", func(t *testing.T) {
		w := newHydrateWorld(t)
		synctest.Test(t, func(t *testing.T) {
			exec := &stubExecShell{}
			cfg, sink := w.awaitingConfig(t, exec, func() (bool, error) { return false, backend.ErrTimeout })

			runHydrate(t.Context(), cfg)

			warn := sink.Records().WithMessage("started with no terminal").Only(t, "the wait's end")
			if err := warn.ErrorAttr(t, "error"); !errors.Is(err, backend.ErrTimeout) || !exec.called {
				t.Errorf("WARN error = %v, handed on = %v; want the reads' failure and the session handed on", err, exec.called)
			}
		})
	})

	t.Run("the command run is the one stored when the wait ends", func(t *testing.T) {
		w := newHydrateWorld(t)
		exec := &stubExecShell{}
		var cfg hydrateConfig
		cfg, _ = w.awaitingConfig(t, exec, func() (bool, error) {
			later := hooks.Registration{Command: "agent --resume 42"}
			if err := cfg.HookStore.Set(hydrateSession, hooks.EventOnResume, later, hooks.ViaCLI); err != nil {
				t.Errorf("Set: %v", err)
			}
			return true, nil
		})

		runHydrate(t.Context(), cfg)

		if got := strings.Join(exec.args, " "); !strings.Contains(got, "agent --resume 42") {
			t.Errorf("handed on to %q, want the command stored during the wait", got)
		}
	})

	t.Run("a session with no command waits as well, then has its shell", func(t *testing.T) {
		w := newHydrateWorld(t)
		t.Setenv("SHELL", "/bin/zsh")
		exec := &stubExecShell{}
		asked := false
		cfg, _ := w.awaitingConfig(t, exec, func() (bool, error) { asked = true; return true, nil })
		cfg.HookStore = emptyHookStore(t)

		runHydrate(t.Context(), cfg)

		if !asked || exec.target != "/bin/zsh" {
			t.Errorf("asked = %v, handed %q; want the wait, then its shell", asked, exec.target)
		}
	})

	for name, hold := range map[string]func() (func() error, error){
		"held":      func() (func() error, error) { return nil, syscall.ENOTTY },
		"let go of": func() (func() error, error) { return func() error { return syscall.ENOTTY }, nil },
	} {
		t.Run("a terminal that can't be "+name+" is one WARN, and the command starts all the same", func(t *testing.T) {
			w := newHydrateWorld(t)
			exec := &stubExecShell{}
			cfg, sink := w.awaitingConfig(t, exec, func() (bool, error) { return true, nil })
			cfg.HoldInput = hold

			runHydrate(t.Context(), cfg)

			if !exec.called {
				t.Error("the session was handed to nothing")
			}
			warn := sink.Records().AtOrAboveLevel(slog.LevelWarn).Only(t, "the terminal's failure")
			if err := warn.ErrorAttr(t, "error"); !errors.Is(err, syscall.ENOTTY) {
				t.Errorf("WARN error = %v, want the terminal's", err)
			}
		})
	}
}
