package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/programstatus"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

// stageSnoozeLine is stageSnoozable with more in it: web runs too, both twin
// sessions share a label, night sleeps, and Portal's saver runs.
func stageSnoozeLine(t *testing.T) (fake *backendtest.Fake, dir string) {
	t.Helper()
	fake, dir, _ = stageSnoozable(t)
	entries := []sessionindex.Entry{
		{Name: "api-x7Kd9a", Label: "api work", CreatedAt: joinCreated, PID: 4242},
		{Name: "night-Rf4TmZ", Label: "night shift", CreatedAt: savedBeforeBoot},
	}
	for i, name := range []string{"web-aaaaaa", "twin-bbbbbb", "twin-cccccc", "_portal-saver"} {
		s := backend.Session{Name: name, Dir: "/work", Created: joinCreated, PID: 5000 + i}
		fake.Add(s)
		label, _, twin := strings.Cut(name, "-")
		if !twin || label != "twin" {
			label = ""
		}
		entries = append(entries, sessionindex.Entry{Name: name, Label: label, CreatedAt: s.Created, PID: s.PID})
	}
	saveIndex(t, dir, entries...)
	return fake, dir
}

// killed is each session ended, in turn.
func killed(fake *backendtest.Fake) []string {
	var names []string
	for _, call := range fake.CallsTo(backendtest.OpKill) {
		names = append(names, call.Name)
	}
	return names
}

func TestSnoozeCommand(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		prints string
		ends   []string
		fails  []string
	}{
		{"by its name", []string{"api-x7Kd9a"}, "api-x7Kd9a\tsnoozed\n", []string{"api-x7Kd9a"}, nil},
		{"by its label", []string{"api work"}, "api-x7Kd9a\tsnoozed\n", []string{"api-x7Kd9a"}, nil},
		{"several, each once, in turn", []string{"web-aaaaaa", "api work", "web-aaaaaa", "api-x7Kd9a"}, "web-aaaaaa\tsnoozed\napi-x7Kd9a\tsnoozed\n", []string{"web-aaaaaa", "api-x7Kd9a"}, nil},
		{"one asleep stays so", []string{"night shift"}, "night-Rf4TmZ\talready asleep\n", nil, nil},
		{"part of a name is none", []string{"api"}, "", nil, []string{"No session found: api.", "portal list --long"}},
		{"part of a label is none", []string{"work"}, "", nil, []string{"No session found: work."}},
		{"another case of a name is none", []string{"API-x7Kd9a"}, "", nil, []string{"No session found: API-x7Kd9a."}},
		{"a pattern is none", []string{"api-*"}, "", nil, []string{"No session found: api-*. A pattern isn't taken"}},
		{"a label two share picks neither", []string{"twin"}, "", nil, []string{"2 sessions are labelled twin", "twin-bbbbbb or twin-cccccc"}},
		{"Portal's own is none", []string{"_portal-saver"}, "", nil, []string{"No session found: _portal-saver."}},
		{"one that fails stops none after it", []string{"nope", "web-aaaaaa", "twin"}, "web-aaaaaa\tsnoozed\n", []string{"web-aaaaaa"}, []string{"No session found: nope", "labelled twin"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake, dir := stageSnoozeLine(t)

			stdout, _, err := runRootCmd(t, append([]string{"snooze"}, tc.args...)...)

			if stdout.String() != tc.prints {
				t.Errorf("printed %q, want %q", stdout, tc.prints)
			}
			if got := killed(fake); !slices.Equal(got, tc.ends) {
				t.Errorf("ended %q, want %q alone", got, tc.ends)
			}
			if (err != nil) != (tc.fails != nil) {
				t.Errorf("error = %v, want one saying %q", err, tc.fails)
			}
			for _, says := range tc.fails {
				if err != nil && !strings.Contains(err.Error(), says) {
					t.Errorf("error = %v, want it saying %q", err, says)
				}
			}
			if slices.Contains(tc.ends, "api-x7Kd9a") {
				assertSnoozed(t, fake, dir)
			}
		})
	}

	t.Run("a name comes before a label spelled the same", func(t *testing.T) {
		fake, dir := stageSnoozeLine(t)
		labelSession(t, dir, backend.Session{Name: "api-x7Kd9a", Created: joinCreated, PID: 4242}, "web-aaaaaa")

		if _, _, err := runRootCmd(t, "snooze", "web-aaaaaa"); err != nil {
			t.Fatal(err)
		}
		if got := killed(fake); !slices.Equal(got, []string{"web-aaaaaa"}) {
			t.Errorf("ended %q, want the session of the name", got)
		}
	})

	t.Run("a label one that doesn't answer shares picks neither", func(t *testing.T) {
		fake, _ := stageSnoozeLine(t)
		fake.StopAnswering("twin-cccccc")

		_, _, err := runRootCmd(t, "snooze", "twin")

		if err == nil || !strings.Contains(err.Error(), "2 sessions are labelled twin") || len(killed(fake)) != 0 {
			t.Errorf("error = %v, ended %q; want neither", err, killed(fake))
		}
	})

	for name, stage := range map[string]func(t *testing.T, fake *backendtest.Fake, dir string){
		"the sessions can't be listed": func(_ *testing.T, fake *backendtest.Fake, _ string) {
			fake.Fail(backendtest.OpList, errors.New("unreadable"))
		},
		"sessions.json's labels can't be read": func(t *testing.T, _ *backendtest.Fake, _ string) { blockStateDir(t) },
	} {
		t.Run("nothing is snoozed when "+name, func(t *testing.T) {
			fake, dir := stageSnoozeLine(t)
			stage(t, fake, dir)
			if _, _, err := runRootCmd(t, "snooze", "api-x7Kd9a"); err == nil || len(killed(fake)) != 0 {
				t.Errorf("error = %v, ended %q; want a failure and nothing ended", err, killed(fake))
			}
		})
	}

	for name, args := range map[string][]string{"nothing named": nil, "an empty name": {"api-x7Kd9a", ""}} {
		t.Run(name+" is a usage error", func(t *testing.T) {
			fake, _ := stageSnoozeLine(t)
			_, _, err := runRootCmd(t, append([]string{"snooze"}, args...)...)
			if _, ok := errors.AsType[*UsageError](err); !ok || len(killed(fake)) != 0 {
				t.Errorf("error = %T %v, ended %q; want a usage error alone", err, err, killed(fake))
			}
		})
	}
}

func TestSnoozeCommand_AProgramAtWork(t *testing.T) {
	stage := func(t *testing.T, state programstatus.State) *backendtest.Fake {
		t.Helper()
		fake, dir := stageSnoozeLine(t)
		stageAgents(t, dir, agents.Records{"api-x7Kd9a": heardRecord(state, joinCreated, suspendedProgram(t))})
		return fake
	}

	t.Run("is left running and said to be, and the rest snoozed", func(t *testing.T) {
		fake := stage(t, programstatus.Working)

		stdout, _, err := runRootCmd(t, "snooze", "api work", "web-aaaaaa")

		if err == nil || !strings.Contains(err.Error(), "api-x7Kd9a was left running: its program is working. --force") {
			t.Errorf("error = %v, want it left running, and how to snooze it", err)
		}
		if stdout.String() != "web-aaaaaa\tsnoozed\n" || !slices.Equal(killed(fake), []string{"web-aaaaaa"}) {
			t.Errorf("printed %q, ended %q; want web alone", stdout, killed(fake))
		}
	})

	for name, tc := range map[string]struct {
		heard func(r agents.Record) agents.Record
		why   string
	}{
		"while a part of it asks": {func(r agents.Record) agents.Record { return alsoSaying(r, programstatus.Blocked) }, "its program is working"},
		"in a part, the rest finished": {func(r agents.Record) agents.Record {
			r.Said.Apply(programstatus.Report{State: programstatus.Done}, joinCreated)
			return alsoSaying(r, programstatus.Working)
		}, "its program is working"},
		"by a program yet to be told": {untraced, "nothing says whether its program is working"},
	} {
		t.Run("at work "+name+", it is left running but for --force", func(t *testing.T) {
			fake, dir := stageSnoozeLine(t)
			stageAgents(t, dir, agents.Records{"api-x7Kd9a": tc.heard(heardRecord(programstatus.Working, joinCreated, suspendedProgram(t)))})

			_, _, err := runRootCmd(t, "snooze", "api-x7Kd9a")
			if err == nil || !strings.Contains(err.Error(), "api-x7Kd9a was left running: "+tc.why) || len(killed(fake)) != 0 {
				t.Errorf("error = %v, ended %q; want it left, since %s", err, killed(fake), tc.why)
			}

			if _, _, err := runRootCmd(t, "snooze", "api-x7Kd9a", "--force"); err != nil || len(killed(fake)) != 1 {
				t.Errorf("with --force: error = %v, ended %q; want it snoozed", err, killed(fake))
			}
		})
	}

	for name, missed := range map[string]func(*backend.Session){
		"missed the listing's probe":         func(s *backend.Session) { *s = backend.Session{Name: s.Name} },
		"answered it with no creation in it": func(s *backend.Session) { s.Created, s.PID = time.Time{}, 0 },
	} {
		t.Run("is left running though its session "+name, func(t *testing.T) {
			fake := stage(t, programstatus.Working)
			withBackendDeps(t, BackendDeps{Backend: &lateInListings{envBackend{Fake: fake, env: attachEnv}, missed}})

			_, _, err := runRootCmd(t, "snooze", "api-x7Kd9a")

			if err == nil || !strings.Contains(err.Error(), "its program is working") || len(killed(fake)) != 0 {
				t.Errorf("error = %v, ended %q; want it left at work", err, killed(fake))
			}
		})
	}

	t.Run("one that isn't answering is left running, and --force, which can't end it, isn't offered", func(t *testing.T) {
		for _, args := range [][]string{nil, {"--force"}} {
			fake := stage(t, programstatus.Working)
			fake.StopAnswering("api-x7Kd9a")

			_, _, err := runRootCmd(t, append([]string{"snooze", "api-x7Kd9a"}, args...)...)

			if err == nil || !strings.Contains(err.Error(), "it isn't answering. It's still running.") || strings.Contains(err.Error(), "--force") || len(killed(fake)) != 0 {
				t.Errorf("snooze %q = %v, ended %q; want it left, saying why alone", args, err, killed(fake))
			}
		}
	})

	t.Run("one that ended since it was listed is said to be gone", func(t *testing.T) {
		fake := stage(t, programstatus.Working)
		withBackendDeps(t, BackendDeps{Backend: &goneOnceListed{envBackend{Fake: fake, env: attachEnv}}})

		_, _, err := runRootCmd(t, "snooze", "web-aaaaaa")

		if err == nil || strings.Contains(err.Error(), "left running") {
			t.Errorf("error = %v, want it not said to be running", err)
		}
	})

	t.Run("goes with --force", func(t *testing.T) {
		fake := stage(t, programstatus.Working)
		if _, _, err := runRootCmd(t, "snooze", "api-x7Kd9a", "--force"); err != nil || !slices.Equal(killed(fake), []string{"api-x7Kd9a"}) {
			t.Errorf("error = %v, ended %q; want it snoozed", err, killed(fake))
		}
	})

	for _, state := range []programstatus.State{programstatus.Blocked, programstatus.Error, programstatus.Done, programstatus.Idle} {
		t.Run("one "+state.String()+" is snoozed", func(t *testing.T) {
			fake := stage(t, state)
			if _, _, err := runRootCmd(t, "snooze", "api-x7Kd9a"); err != nil || !slices.Equal(killed(fake), []string{"api-x7Kd9a"}) {
				t.Errorf("error = %v, ended %q; want it snoozed", err, killed(fake))
			}
		})
	}

	t.Run("one idle, running on in the background, is left running, since it may be at work", func(t *testing.T) {
		fake, dir := stageSnoozeLine(t)
		stageAgents(t, dir, agents.Records{"api-x7Kd9a": heardRecord(programstatus.Idle, joinCreated, backgroundProgram(t))})
		if _, _, err := runRootCmd(t, "snooze", "api-x7Kd9a"); err == nil || !strings.Contains(err.Error(), "nothing says whether its program is working. --force") || len(killed(fake)) != 0 {
			t.Errorf("error = %v, ended %q; want it left, since nothing can tell", err, killed(fake))
		}
	})

	for name, tc := range map[string]struct {
		runs foreground.Jobs
		says string
	}{
		"a program":                   {foreground.Jobs{There: []foreground.Job{{Name: "npm", PID: 4300}}}, "npm is running in it"},
		"one suspended at the prompt": {foreground.Jobs{There: []foreground.Job{{Name: "vim", PID: 4300, Suspended: true}}}, "vim is suspended in it"},
		"one that can't be told":      {foreground.Jobs{Untold: true}, "Portal can't tell what's running in it"},
	} {
		t.Run(name+" is left running, but for --force", func(t *testing.T) {
			fake, _ := stageSnoozeLine(t)
			fake.SetJobs("api-x7Kd9a", tc.runs)
			want := "api-x7Kd9a was left running: " + tc.says + ". --force snoozes it all the same, ending that"
			if _, _, err := runRootCmd(t, "snooze", "api-x7Kd9a"); err == nil || err.Error() != want || len(killed(fake)) != 0 {
				t.Errorf("error = %v, ended %q; want it left, saying %q", err, killed(fake), want)
			}
			if _, _, err := runRootCmd(t, "snooze", "api-x7Kd9a", "--force"); err != nil || len(killed(fake)) != 1 {
				t.Errorf("with --force: error = %v, ended %q; want it snoozed", err, killed(fake))
			}
		})
	}

	t.Run("one nothing can tell of is left running, but for --force", func(t *testing.T) {
		fake, dir := stageSnoozeLine(t)
		if err := os.WriteFile(agents.Path(dir), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := runRootCmd(t, "snooze", "api-x7Kd9a"); err == nil || !strings.Contains(err.Error(), "nothing says whether its program is working") || len(killed(fake)) != 0 {
			t.Errorf("error = %v, ended %q; want it left", err, killed(fake))
		}
		if _, _, err := runRootCmd(t, "snooze", "api-x7Kd9a", "--force"); err != nil || len(killed(fake)) != 1 {
			t.Errorf("with --force: error = %v, ended %q; want it snoozed", err, killed(fake))
		}
	})
}

// A snooze can wait seconds for a session another terminal is opening, whose
// program may be given work meanwhile.
func TestSnooze_AProgramThatBeginsWorkingAsItsSessionIsLocked(t *testing.T) {
	stage := func(t *testing.T) (b backend.Backend, fake *backendtest.Fake, dir string) {
		t.Helper()
		fake, dir = stageSnoozeLine(t)
		stageAgents(t, dir, agents.Records{"api-x7Kd9a": heardRecord(programstatus.Idle, joinCreated, thisProcess(t))})
		b = &worksOnceLocked{envBackend: envBackend{Fake: fake, env: attachEnv}, t: t, dir: dir}
		withBackendDeps(t, BackendDeps{Backend: b})
		return b, fake, dir
	}

	t.Run("is left running by the command, as it was", func(t *testing.T) {
		_, fake, dir := stage(t)
		before := entryOf(t, dir, "api-x7Kd9a")

		_, _, err := runRootCmd(t, "snooze", "api-x7Kd9a")

		if want := "api-x7Kd9a was left running: its program is working. --force snoozes it all the same, cutting that short"; err == nil || err.Error() != want {
			t.Errorf("error = %v, want %q", err, want)
		}
		if after := entryOf(t, dir, "api-x7Kd9a"); after != before || len(killed(fake)) != 0 || state.Snoozing.Raised(dir, "api-x7Kd9a") {
			t.Errorf("entry = %+v, ended %q; want nothing done", after, killed(fake))
		}
	})

	t.Run("goes with --force", func(t *testing.T) {
		_, fake, _ := stage(t)
		if _, _, err := runRootCmd(t, "snooze", "api-x7Kd9a", "--force"); err != nil || !slices.Equal(killed(fake), []string{"api-x7Kd9a"}) {
			t.Errorf("error = %v, ended %q; want it snoozed", err, killed(fake))
		}
	})

	t.Run("is left running from the list, which had nothing to ask", func(t *testing.T) {
		b, fake, _ := stage(t)
		err := pickerSnoozer{ctx: t.Context(), b: b}.Snooze(tui.Session{Name: "api-x7Kd9a", Label: "api work"}, false)
		if want := "api work was left running: its program is working."; err == nil || err.Error() != want || len(killed(fake)) != 0 {
			t.Errorf("error = %v, ended %q; want %q", err, killed(fake), want)
		}
	})

	t.Run("goes from the list, whose question was answered", func(t *testing.T) {
		b, fake, _ := stage(t)
		err := pickerSnoozer{ctx: t.Context(), b: b}.Snooze(tui.Session{Name: "api-x7Kd9a", Label: "api work"}, true)
		if err != nil || !slices.Equal(killed(fake), []string{"api-x7Kd9a"}) {
			t.Errorf("error = %v, ended %q; want it snoozed", err, killed(fake))
		}
	})
}

// worksOnceLocked has api's program begin working as its session is read under
// its take lock, and never before.
type worksOnceLocked struct {
	envBackend
	t   *testing.T
	dir string
}

func (b *worksOnceLocked) Session(ctx context.Context, name string) (backend.Session, error) {
	if release, err := runnerreg.New(b.dir).LockTake(ctx, name, 0); err == nil {
		release()
	} else {
		stageAgents(b.t, b.dir, agents.Records{"api-x7Kd9a": heardRecord(programstatus.Working, joinCreated, thisProcess(b.t))})
	}
	return b.envBackend.Session(ctx, name)
}

// lateInListings lists every session as missed leaves it, each answering when it
// is asked on its own.
type lateInListings struct {
	envBackend
	missed func(*backend.Session)
}

func (b *lateInListings) List(ctx context.Context) ([]backend.Session, error) {
	sessions, err := b.envBackend.List(ctx)
	for i := range sessions {
		b.missed(&sessions[i])
	}
	return sessions, err
}

type goneOnceListed struct{ envBackend }

func (b *goneOnceListed) Session(ctx context.Context, name string) (backend.Session, error) {
	return backend.Session{}, fmt.Errorf("read %s: %w", name, backend.ErrNoSuchSession)
}

// hangingUp has a kill of the current session hang this process up, as the end
// of the session it runs in does.
type hangingUp struct {
	envBackend
}

func (b hangingUp) Kill(ctx context.Context, name string) error {
	if name == b.Current() {
		if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
			return err
		}
	}
	return b.envBackend.Kill(ctx, name)
}

func TestSnoozeCommand_TheSessionItRunsIn(t *testing.T) {
	stage := func(t *testing.T) (*backendtest.Fake, string) {
		t.Helper()
		fake, dir := stageSnoozeLine(t)
		withBackendDeps(t, BackendDeps{Backend: hangingUp{envBackend{Fake: fake, env: attachEnv}}})
		fake.SetCurrent("api-x7Kd9a")
		return fake, dir
	}

	t.Run("is left out unless named", func(t *testing.T) {
		fake, _ := stage(t)
		if _, _, err := runRootCmd(t, "snooze", "web-aaaaaa"); err != nil || !slices.Equal(killed(fake), []string{"web-aaaaaa"}) {
			t.Errorf("error = %v, ended %q; want web alone", err, killed(fake))
		}
	})

	t.Run("named, it goes last, and is recorded asleep though its end hangs this up", func(t *testing.T) {
		fake, dir := stage(t)

		stdout, _, err := runRootCmd(t, "snooze", "api-x7Kd9a", "web-aaaaaa")

		if err != nil || stdout.String() != "web-aaaaaa\tsnoozed\napi-x7Kd9a\tsnoozed\n" {
			t.Errorf("printed %q, %v; want both snoozed, its own last", stdout, err)
		}
		if got := killed(fake); !slices.Equal(got, []string{"web-aaaaaa", "api-x7Kd9a"}) {
			t.Errorf("ended %q, want its own last", got)
		}
		assertSnoozed(t, fake, dir)
	})
}

func TestSnoozeCommand_Completion(t *testing.T) {
	stageSnoozeLine(t)
	stdout, _, err := runRootCmd(t, "__complete", "snooze", "web-aaaaaa", "ap")
	if err != nil || !strings.HasPrefix(stdout.String(), "api-x7Kd9a") {
		t.Errorf("completion = %q, %v; want api-x7Kd9a", stdout, err)
	}
}
