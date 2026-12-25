package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/state"
)

func answering(name string) backend.Session {
	return backend.Session{Name: name, Answered: true, PID: 700}
}

func TestSweepStaleFlags_EndsWaitingSessions(t *testing.T) {
	t.Run("a session waiting on its panel is put to sleep, its flag lowered, and logged", func(t *testing.T) {
		w := newFlagWorld(t, answering("waiting"), answering("untouched"))
		w.panels = []string{"waiting", "untouched"}
		w.raise(t, state.ResumePending, "waiting")
		sink := logtest.Install(t)

		if err := w.sweeper().SweepStaleFlags(t.Context()); err != nil {
			t.Fatalf("SweepStaleFlags: %v", err)
		}

		if !slices.Equal(w.snoozed, []string{"waiting"}) {
			t.Errorf("snoozed %v, want waiting alone: a session with no flag waits on nothing", w.snoozed)
		}
		if got := w.raised(t, state.ResumePending); len(got) != 0 {
			t.Errorf("resume-pending flags = %v, want none", got)
		}
		rec := sink.Records().Matching("clean", "session put to sleep").AtExactLevel(slog.LevelInfo).Only(t, "the sleep")
		if got := rec.AttrString(t, "session"); got != "waiting" {
			t.Errorf("session = %q, want waiting", got)
		}
	})

	t.Run("one that has left its panel runs on, its flag lowered", func(t *testing.T) {
		w := newFlagWorld(t, answering("resumed"))
		w.raise(t, state.ResumePending, "resumed")

		if err := w.sweeper().SweepStaleFlags(t.Context()); err != nil {
			t.Fatalf("SweepStaleFlags: %v", err)
		}

		if len(w.snoozed) != 0 {
			t.Errorf("snoozed %v, want none: its command is running", w.snoozed)
		}
		if got := w.raised(t, state.ResumePending); len(got) != 0 {
			t.Errorf("resume-pending flags = %v, want none", got)
		}
	})

	for _, tc := range []struct {
		name  string
		live  backend.Session
		stage func(c *FlagSweepCore)
	}{
		{"one that isn't answering", backend.Session{Name: "s"}, func(*FlagSweepCore) {}},
		{"one whose processes can't be read", answering("s"), func(c *FlagSweepCore) {
			c.OnPanel = func(backend.Session) (bool, error) { return false, errBoom }
		}},
		{"one that can't be ended", answering("s"), func(c *FlagSweepCore) {
			c.Snooze = func(context.Context, string) error { return errBoom }
		}},
	} {
		t.Run(tc.name+" keeps its flag for the next bootstrap, warned of", func(t *testing.T) {
			w := newFlagWorld(t, tc.live)
			w.panels = []string{"s"}
			w.raise(t, state.ResumePending, "s")
			sweeper := w.sweeper()
			tc.stage(sweeper)
			logger, sink := logtest.NewCaptureLogger(t)
			sweeper.Logger = logger

			if err := sweeper.SweepStaleFlags(t.Context()); err != nil {
				t.Fatalf("SweepStaleFlags: %v", err)
			}

			if got := w.raised(t, state.ResumePending); !slices.Equal(got, []string{"s"}) || len(w.snoozed) != 0 {
				t.Errorf("flags = %v, snoozed = %v; want the flag kept and nothing ended", got, w.snoozed)
			}
			sink.Records().WithMessage("flag sweep: session left on its resume panel").AtExactLevel(slog.LevelWarn).Only(t, "the session left")
		})
	}
}

func TestOnPanel(t *testing.T) {
	const portal = "/opt/homebrew/bin/portal"
	draw := []string{portal, "state", "resume-draw", "--command", "agent --resume 41", "--session", "work"}
	child := func(pid int) proctable.Process { return proctable.Process{PID: pid, PPID: 700} }
	for _, tc := range []struct {
		name  string
		procs []proctable.Process
		argv  map[int][]string
		want  bool
	}{
		{"its shell runs the panel's draw", []proctable.Process{child(701)}, map[int][]string{701: draw}, true},
		{"its shell runs the panel's wait, a report before its name", []proctable.Process{child(701)}, map[int][]string{
			701: {portal, "state", "resume-wait", "--command", "x", "--report", "gone", "--session", "work", "--screen", "discard"},
		}, true},
		{"its command is running", []proctable.Process{child(701)}, map[int][]string{701: {"agent", "--resume", "41"}}, false},
		{"it has no process but its shell", []proctable.Process{{PID: 700, PPID: 1}}, map[int][]string{
			700: {"sh", "-c", portal + " state resume-draw --session work"},
		}, false},
		{"another session's shell runs a panel", []proctable.Process{{PID: 701, PPID: 900}}, map[int][]string{701: draw}, false},
		{"the panel's step is another session's", []proctable.Process{child(701)}, map[int][]string{
			701: {portal, "state", "resume-draw", "--command", "x", "--session", "blog"},
		}, false},
		{"a resume command that reads as the flag names it", []proctable.Process{child(701)}, map[int][]string{
			701: {portal, "state", "resume-draw", "--command", "--session", "--session", "blog"},
		}, false},
		{"its shell runs another portal command", []proctable.Process{child(701)}, map[int][]string{
			701: {portal, "state", "hydrate", "--session", "work"},
		}, false},
		{"a program of another name", []proctable.Process{child(701)}, map[int][]string{
			701: {"/work/portal-dev", "state", "resume-draw", "--session", "work"},
		}, false},
		{"the step's process has exited", []proctable.Process{{PID: 701, PPID: 700, Gone: true}}, map[int][]string{701: draw}, false},
		{"the step's process exits as it is read", []proctable.Process{child(701)}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := onPanel(answering("work"),
				func() ([]proctable.Process, error) { return tc.procs, nil },
				func(pid int) (proctable.Args, error) {
					argv, ok := tc.argv[pid]
					if !ok {
						return proctable.Args{}, proctable.ErrGone
					}
					return proctable.Args{Argv: argv}, nil
				})

			if err != nil || got != tc.want {
				t.Errorf("onPanel = %v, %v; want %v", got, err, tc.want)
			}
		})
	}

	t.Run("a process table it can't read tells nothing", func(t *testing.T) {
		_, err := onPanel(answering("work"),
			func() ([]proctable.Process, error) { return nil, errBoom },
			func(int) (proctable.Args, error) { return proctable.Args{}, nil })
		if !errors.Is(err, errBoom) {
			t.Errorf("onPanel = %v, want the read's failure", err)
		}
	})

	t.Run("nor does an argv it can't read", func(t *testing.T) {
		_, err := onPanel(answering("work"),
			func() ([]proctable.Process, error) { return []proctable.Process{child(701)}, nil },
			func(int) (proctable.Args, error) { return proctable.Args{}, errBoom })
		if !errors.Is(err, errBoom) {
			t.Errorf("onPanel = %v, want the read's failure", err)
		}
	})
}
