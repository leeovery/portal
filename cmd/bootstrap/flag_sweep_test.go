package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/state"
)

// helperCommand is the command a flag sweep's RunsHelper counts as restore's
// helper.
const helperCommand = "/opt/portal/bin/portal state hydrate --session"

// flagWorld is a state directory of the test's own and the sessions a sweep
// over it finds live, each named in panels waiting on a resume panel. It
// records those stopped.
type flagWorld struct {
	dir     string
	live    []backend.Session
	panels  []string
	stopped []string
	// shielded names the sessions whose hydrating flag keeps another build's
	// saver off them.
	shielded []string
}

func newFlagWorld(t *testing.T, live ...backend.Session) *flagWorld {
	t.Helper()
	return &flagWorld{dir: t.TempDir(), live: live}
}

func (w *flagWorld) raise(t *testing.T, flag state.SessionFlag, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := flag.Set(w.dir, name); err != nil {
			t.Fatal(err)
		}
	}
}

func (w *flagWorld) raised(t *testing.T, flag state.SessionFlag) []string {
	t.Helper()
	names, err := flag.List(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func (w *flagWorld) sweeper() *FlagSweepCore {
	return &FlagSweepCore{
		Dir:           w.dir,
		List:          func(context.Context) ([]backend.Session, error) { return w.live, nil },
		RunsHelper:    func(s backend.Session) bool { return s.Command == helperCommand },
		KeepsSaverOff: func(name string) bool { return slices.Contains(w.shielded, name) },
		OnPanel:       func(s backend.Session) (bool, error) { return slices.Contains(w.panels, s.Name), nil },
		Stop:          func(_ context.Context, name string) error { w.stopped = append(w.stopped, name); return nil },
	}
}

func TestSweepStaleFlags(t *testing.T) {
	t.Run("it lowers both flags of a session that isn't live", func(t *testing.T) {
		w := newFlagWorld(t)
		w.raise(t, state.Hydrating, "gone")
		w.raise(t, state.ResumePending, "gone")

		if err := w.sweeper().SweepStaleFlags(t.Context()); err != nil {
			t.Fatalf("SweepStaleFlags: %v", err)
		}

		for _, flag := range []state.SessionFlag{state.Hydrating, state.ResumePending} {
			if got := w.raised(t, flag); len(got) != 0 {
				t.Errorf("%s flags = %v, want the gone session's lowered", flag, got)
			}
		}
	})

	t.Run("it lowers a hydrating flag on a live session that isn't restore's helper", func(t *testing.T) {
		w := newFlagWorld(t, backend.Session{Name: "made", Answered: true, Command: "vim notes.md"})
		w.raise(t, state.Hydrating, "made")

		if err := w.sweeper().SweepStaleFlags(t.Context()); err != nil {
			t.Fatalf("SweepStaleFlags: %v", err)
		}

		if got := w.raised(t, state.Hydrating); len(got) != 0 {
			t.Errorf("hydrating flags = %v, want the flag no helper will lower lowered", got)
		}
	})

	t.Run("it keeps what a live session's own helper lowers, and a session it can't read", func(t *testing.T) {
		w := newFlagWorld(t,
			backend.Session{Name: "restoring", Answered: true, Command: helperCommand},
			backend.Session{Name: "silent"},
		)
		w.raise(t, state.Hydrating, "restoring", "silent")

		if err := w.sweeper().SweepStaleFlags(t.Context()); err != nil {
			t.Fatalf("SweepStaleFlags: %v", err)
		}

		if got, want := w.raised(t, state.Hydrating), []string{"restoring", "silent"}; !slices.Equal(got, want) {
			t.Errorf("hydrating flags = %v, want %v kept", got, want)
		}
	})

	t.Run("it leaves up one that keeps another build's saver off a session left asleep, live or not", func(t *testing.T) {
		w := newFlagWorld(t, backend.Session{Name: "ending", Answered: true, Command: "vim notes.md"})
		w.shielded = []string{"asleep", "ending"}
		w.raise(t, state.Hydrating, "asleep", "ending", "gone")

		if err := w.sweeper().SweepStaleFlags(t.Context()); err != nil {
			t.Fatalf("SweepStaleFlags: %v", err)
		}

		if got, want := w.raised(t, state.Hydrating), []string{"asleep", "ending"}; !slices.Equal(got, want) {
			t.Errorf("hydrating flags = %v, want %v kept: a poll under way could repay either yet", got, want)
		}
	})

	t.Run("once that saver has gone, one it left up comes down, and one raised as the sweep ended its session", func(t *testing.T) {
		w := newFlagWorld(t, answering("waiting"), backend.Session{Name: "restoring", Answered: true, Command: helperCommand})
		w.shielded, w.panels = []string{"asleep", "waiting"}, []string{"waiting"}
		w.raise(t, state.Hydrating, "asleep", "restoring")
		w.raise(t, state.ResumePending, "waiting")
		sweeper := w.sweeper()
		sweeper.Stop = func(context.Context, string) error { w.raise(t, state.Hydrating, "waiting"); return nil }
		if err := sweeper.SweepStaleFlags(t.Context()); err != nil {
			t.Fatalf("SweepStaleFlags: %v", err)
		}

		sweeper.LowerShields()
		if got, want := w.raised(t, state.Hydrating), []string{"asleep", "restoring", "waiting"}; !slices.Equal(got, want) {
			t.Errorf("hydrating flags with that saver in charge still = %v, want %v kept", got, want)
		}

		w.shielded = nil
		sweeper.LowerShields()
		if got, want := w.raised(t, state.Hydrating), []string{"restoring"}; !slices.Equal(got, want) {
			t.Errorf("hydrating flags with that saver gone = %v, want %v, its helper's to lower", got, want)
		}
	})

	t.Run("with no listing to judge by, no shield comes down", func(t *testing.T) {
		w := newFlagWorld(t)
		w.raise(t, state.Hydrating, "unjudged")
		sweeper := w.sweeper()
		sweeper.List = func(context.Context) ([]backend.Session, error) { return nil, errBoom }
		if err := sweeper.SweepStaleFlags(t.Context()); !errors.Is(err, errBoom) {
			t.Fatalf("SweepStaleFlags = %v, want the listing's failure", err)
		}

		sweeper.LowerShields()

		if got := w.raised(t, state.Hydrating); !slices.Equal(got, []string{"unjudged"}) {
			t.Errorf("hydrating flags = %v, want it kept", got)
		}
	})

	t.Run("it removes the snoozing flag of a snooze cut short, live session or not, and leaves one under way", func(t *testing.T) {
		w := newFlagWorld(t, backend.Session{Name: "outlasted", Answered: true}, backend.Session{Name: "ending", Answered: true})
		for name, ago := range map[string]time.Duration{"outlasted": time.Hour, "ended": time.Hour, "ending": 0} {
			if err := state.Snoozing.Set(w.dir, name); err != nil {
				t.Fatal(err)
			}
			path, err := state.Snoozing.Path(w.dir, name)
			if err != nil {
				t.Fatal(err)
			}
			at := time.Now().Add(-ago)
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
		}

		if err := w.sweeper().SweepStaleFlags(t.Context()); err != nil {
			t.Fatalf("SweepStaleFlags: %v", err)
		}

		if got := w.raised(t, state.SessionFlag(state.Snoozing.String())); !slices.Equal(got, []string{"ending"}) {
			t.Errorf("snoozing flags = %v, want ending's alone", got)
		}
	})

	t.Run("a listing that fails lowers nothing, and is the error", func(t *testing.T) {
		w := newFlagWorld(t)
		w.raise(t, state.Hydrating, "gone")
		sweeper := w.sweeper()
		sweeper.List = func(context.Context) ([]backend.Session, error) { return nil, errBoom }

		if err := sweeper.SweepStaleFlags(t.Context()); !errors.Is(err, errBoom) {
			t.Errorf("SweepStaleFlags = %v, want the listing's failure", err)
		}
		if got := w.raised(t, state.Hydrating); !slices.Equal(got, []string{"gone"}) {
			t.Errorf("hydrating flags = %v, want none lowered", got)
		}
	})

	for seam, unset := range map[string]func(*FlagSweepCore){
		"RunsHelper":    func(c *FlagSweepCore) { c.RunsHelper = nil },
		"KeepsSaverOff": func(c *FlagSweepCore) { c.KeepsSaverOff = nil },
		"OnPanel":       func(c *FlagSweepCore) { c.OnPanel = nil },
		"Stop":          func(c *FlagSweepCore) { c.Stop = nil },
	} {
		t.Run("a sweep missing "+seam+" lowers nothing, and says so", func(t *testing.T) {
			w := newFlagWorld(t)
			w.raise(t, state.Hydrating, "gone")
			sweeper := w.sweeper()
			unset(sweeper)

			if err := sweeper.SweepStaleFlags(t.Context()); err == nil {
				t.Error("SweepStaleFlags = nil, want it refused")
			}
			if got := w.raised(t, state.Hydrating); !slices.Equal(got, []string{"gone"}) {
				t.Errorf("hydrating flags = %v, want none lowered", got)
			}
		})
	}

	t.Run("it logs each flag it lowered, and one summary, under clean", func(t *testing.T) {
		w := newFlagWorld(t, backend.Session{Name: "made", Answered: true})
		w.raise(t, state.Hydrating, "gone", "made")
		w.raise(t, state.ResumePending, "gone")
		sink := logtest.Install(t)

		if err := w.sweeper().SweepStaleFlags(t.Context()); err != nil {
			t.Fatalf("SweepStaleFlags: %v", err)
		}

		if got := sink.Records().Matching("clean", "stale flag lowered").AtExactLevel(slog.LevelDebug); len(got) != 3 {
			t.Errorf("lowered DEBUGs = %+v, want one per flag", got)
		}
		summary := sink.Records().Matching("clean", "stale-flag sweep complete").AtExactLevel(slog.LevelInfo).Only(t, "the summary")
		if got := summary.IntAttr(t, "unset"); got != 3 {
			t.Errorf("unset = %d, want 3", got)
		}
	})
}
