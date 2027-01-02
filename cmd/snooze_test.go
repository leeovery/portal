package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/proctest"
	"github.com/leeovery/portal/internal/programstatus"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/snooze"
	"github.com/leeovery/portal/internal/tui"
)

const snoozedScreen = "$ make build\r\ndone\r\n"

// stageSnoozable stages api running, saved with a label and a resume command,
// beside blog, as a surface that can snooze it finds it.
func stageSnoozable(t *testing.T) (fake *backendtest.Fake, dir string, rec *attachRecorder) {
	t.Helper()
	live := backend.Session{Name: "api-x7Kd9a", Dir: "/work/api", Created: joinCreated, PID: 4242}
	fake, rec = stageAttach(t, "blog-c3d4")
	fake.Add(live)
	fake.SetHistory(live.Name, []byte(snoozedScreen))
	fake.SetWorkDir(live.Name, "/work/api/worktree")
	dir = isolateStateDir(t)
	saveIndex(t, dir, sessionindex.Entry{Name: live.Name, Label: "api work", CreatedAt: live.Created, PID: live.PID})
	seedHooksFile(t, `{"api-x7Kd9a":{"on-resume":"claude --resume 41"}}`)
	return fake, dir, rec
}

func snoozable(fake *backendtest.Fake) (pickerSnoozer, tui.Session) {
	return pickerSnoozer{ctx: context.Background(), b: fake}, tui.Session{Name: "api-x7Kd9a", Label: "api work"}
}

// assertSnoozed holds api ended and asleep, with all it goes back to.
func assertSnoozed(t *testing.T, fake *backendtest.Fake, dir string) {
	t.Helper()
	if _, running := fake.Held("api-x7Kd9a"); running {
		t.Error("the session runs still, want it ended")
	}
	idx, err := sessionindex.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := idx.Lookup("api-x7Kd9a")
	if !e.Owed || !e.Snoozed() || e.Label != "api work" || e.Cwd != "/work/api/worktree" {
		t.Errorf("entry = %+v, want it snoozed, keeping its label, to come back where its work ran", e)
	}
	if saved, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(e.ScrollbackFile))); err != nil || string(saved) != snoozedScreen {
		t.Errorf("its scrollback = %q, %v; want the last it showed", saved, err)
	}
	store, err := loadHookStore()
	if err != nil {
		t.Fatal(err)
	}
	if hook, err := store.LookupOnResume("api-x7Kd9a", hooks.ViaInternal); err != nil || hook.Command != "claude --resume 41" {
		t.Errorf("its resume command = %+v, %v; want it kept", hook, err)
	}
}

func TestPickerSnoozerTellsWhatIsAtWork(t *testing.T) {
	program, inBackground := suspendedProgram(t), backgroundProgram(t)
	gone := program
	gone.Started = gone.Started.Add(-time.Hour)
	heard := func(state programstatus.State, program backend.Process) agents.Records {
		return agents.Records{"api-x7Kd9a": heardRecord(state, joinCreated, program)}
	}
	none := foreground.Jobs{}
	npm := foreground.Jobs{There: []foreground.Job{{Name: "npm", PID: 4300, Started: joinCreated}}}
	agent := foreground.Jobs{There: []foreground.Job{{Name: "agent", PID: program.PID, Started: program.Started, Suspended: true}}}
	for _, tc := range []struct {
		name   string
		staged agents.Records
		runs   foreground.Jobs
		of     tui.Session
		want   agents.Work
	}{
		{"at work", heard(programstatus.Working, program), none, tui.Session{Created: joinCreated, PID: 4242}, agents.AtWork},
		{"asking, a part of it at work", agents.Records{"api-x7Kd9a": alsoSaying(heardRecord(programstatus.Blocked, joinCreated, program), programstatus.Working)}, none, tui.Session{Created: joinCreated, PID: 4242}, agents.AtWork},
		{"finished, a part of it at work", agents.Records{"api-x7Kd9a": alsoSaying(heardRecord(programstatus.Done, joinCreated, program), programstatus.Working)}, none, tui.Session{Created: joinCreated, PID: 4242}, agents.AtWork},
		{"at work, by a program yet to be told", agents.Records{"api-x7Kd9a": untraced(heardRecord(programstatus.Working, joinCreated, program))}, none, tui.Session{Created: joinCreated, PID: 4242}, agents.WorkUntold},
		{"at work in a session made again since the row was read", heard(programstatus.Working, program), none, tui.Session{Created: joinCreated.Add(-time.Minute), PID: 4100}, agents.WorkUntold},
		{"not answering, so of a creation the row doesn't give", heard(programstatus.Working, program), none, tui.Session{NotAnswering: true}, agents.WorkUntold},
		{"asking", heard(programstatus.Blocked, program), none, tui.Session{Created: joinCreated, PID: 4242}, agents.NotAtWork},
		{"finished", heard(programstatus.Done, program), none, tui.Session{Created: joinCreated, PID: 4242}, agents.NotAtWork},
		{"idle", heard(programstatus.Idle, program), none, tui.Session{Created: joinCreated, PID: 4242}, agents.NotAtWork},
		{"idle, running on in the background", heard(programstatus.Idle, inBackground), none, tui.Session{Created: joinCreated, PID: 4242}, agents.WorkUntold},
		{"gone, its pid another program's since", heard(programstatus.Working, gone), none, tui.Session{Created: joinCreated, PID: 4242}, agents.NotAtWork},
		{"at work in an earlier session of the name", heard(programstatus.Working, program), none, tui.Session{Created: joinCreated.Add(time.Minute), PID: 4243}, agents.NotAtWork},
		{"a shell at its prompt", nil, none, tui.Session{Created: joinCreated, PID: 4242}, agents.NotAtWork},
		{"a program no agent speaks for", nil, npm, tui.Session{Created: joinCreated, PID: 4242}, agents.Runs(npm.There[0])},
		{"an agent idle, where it is what runs", heard(programstatus.Idle, program), agent, tui.Session{Created: joinCreated, PID: 4242}, agents.NotAtWork},
		{"an agent idle, something else running", heard(programstatus.Idle, program), npm, tui.Session{Created: joinCreated, PID: 4242}, agents.Runs(npm.There[0])},
		{"what can't be told", nil, foreground.Jobs{Untold: true}, tui.Session{Created: joinCreated, PID: 4242}, agents.RunsUntold},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stageAgents(t, isolateStateDir(t), tc.staged)
			tc.of.Name = "api-x7Kd9a"
			fake := backendtest.New(backend.Session{Name: tc.of.Name, Created: tc.of.Created, PID: tc.of.PID})
			fake.SetJobs(tc.of.Name, tc.runs)

			if got := (pickerSnoozer{t.Context(), fake}).Work(tc.of); !slices.Equal(got, []agents.Work{tc.want}) {
				t.Errorf("Work = %+v, want %+v", got, tc.want)
			}
			if asked := fake.CallsTo(backendtest.OpSession); len(asked) != 0 {
				t.Errorf("it asked the session %+v, want the processes alone read", asked)
			}
		})
	}

	t.Run("with a states file that can't be read, which may say so", func(t *testing.T) {
		if err := os.WriteFile(agents.Path(isolateStateDir(t)), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := (pickerSnoozer{t.Context(), backendtest.New()}).Work(tui.Session{Name: "api-x7Kd9a", Created: joinCreated, PID: 4242}); !slices.Equal(got, []agents.Work{agents.WorkUntold}) {
			t.Errorf("Work = %+v, want it untold", got)
		}
	})

	t.Run("where the processes can't be listed, or don't answer in time", func(t *testing.T) {
		isolateStateDir(t)
		held := backend.Session{Name: "api-x7Kd9a", Created: joinCreated, PID: 4242}
		row := tui.Session{Name: held.Name, Created: held.Created, PID: held.PID}
		failing := backendtest.New(held)
		failing.Fail(backendtest.OpJobs, errors.New("sysctl failed"))
		if got := (pickerSnoozer{t.Context(), failing}).Work(row); !slices.Equal(got, []agents.Work{agents.RunsUntold}) {
			t.Errorf("Work = %+v, want it untold", got)
		}

		answer := make(chan struct{})
		defer close(answer)
		began := time.Now()
		if got := (pickerSnoozer{t.Context(), stuckJobs{backendtest.New(held), answer}}).Work(row, row, row); !slices.Equal(got, []agents.Work{agents.RunsUntold, agents.RunsUntold, agents.RunsUntold}) {
			t.Errorf("Work = %+v, want each untold", got)
		}
		if took := time.Since(began); took < snooze.RefuseWait || took > 2*snooze.RefuseWait {
			t.Errorf("it gave up after %s, want about %s for all three", took, snooze.RefuseWait)
		}
	})

	t.Run("of several, each its own, in one look", func(t *testing.T) {
		at := func(name string, pid int) tui.Session {
			return tui.Session{Name: name, Created: joinCreated, PID: pid}
		}
		stageAgents(t, isolateStateDir(t), agents.Records{
			"api-x7Kd9a": heardRecord(programstatus.Working, joinCreated, program),
			"docs-2nVb":  heardOf(joinCreated, 4244, programstatus.Idle, joinCreated, program),
		})
		rows := []tui.Session{at("web-x2Lq", 4243), at("api-x7Kd9a", 4242), at("docs-2nVb", 4244), {Name: "slow-8sWe", NotAnswering: true}}
		fake := backendtest.New()
		for _, s := range rows {
			fake.Add(backend.Session{Name: s.Name, Created: s.Created, PID: s.PID})
		}
		fake.SetJobs("web-x2Lq", npm)

		got := (pickerSnoozer{t.Context(), fake}).Work(rows...)

		if want := []agents.Work{agents.Runs(npm.There[0]), agents.AtWork, agents.NotAtWork, agents.WorkUntold}; !slices.Equal(got, want) {
			t.Errorf("Work = %+v, want %+v", got, want)
		}
		if looks := len(fake.CallsTo(backendtest.OpJobs)); looks != 1 {
			t.Errorf("it looked at the processes %d times, want once", looks)
		}
	})

	t.Run("a picker whose context has ended is told nothing of any", func(t *testing.T) {
		isolateStateDir(t)
		ended, cancel := context.WithCancel(t.Context())
		cancel()
		answer := make(chan struct{})
		defer close(answer)
		if got := (pickerSnoozer{ended, stuckJobs{backendtest.New(), answer}}).Work(tui.Session{Name: "a"}, tui.Session{Name: "b"}); !slices.Equal(got, []agents.Work{agents.WorkUntold, agents.WorkUntold}) {
			t.Errorf("Work = %+v, want both untold", got)
		}
	})
}

// stuckJobs doesn't say what a session runs until answer closes.
type stuckJobs struct {
	*backendtest.Fake
	answer chan struct{}
}

func (b stuckJobs) Jobs(ctx context.Context, sessions ...backend.Session) ([]foreground.Jobs, error) {
	<-b.answer
	return b.Fake.Jobs(ctx, sessions...)
}

// alsoSaying is r with a part of its program saying state.
func alsoSaying(r agents.Record, state programstatus.State) agents.Record {
	r.Said.Apply(programstatus.Report{State: state, ID: "helper"}, r.Created)
	return r
}

// untraced is r with none of what it holds traced to a program yet.
func untraced(r agents.Record) agents.Record {
	r.Untraced = r.Created
	return r
}

// heardRecord is of the session created at joinCreated and running 4242, whose
// program reported state at at.
func heardRecord(state programstatus.State, at time.Time, program backend.Process) agents.Record {
	return heardOf(joinCreated, 4242, state, at, program)
}

// heardOf is what the agent of a session, created and running pid, reported.
func heardOf(created time.Time, pid int, state programstatus.State, at time.Time, program backend.Process) agents.Record {
	r := agents.Record{Created: created, PID: pid, Program: program}
	r.Said.Apply(programstatus.Report{State: state}, at)
	return r
}

// suspendedProgram stands in for an agent suspended with ctrl-Z, whose last word
// of its work can be taken.
func suspendedProgram(t *testing.T) backend.Process {
	t.Helper()
	held, program := startProgram(t)
	if err := held.Signal(held.PID(), syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	if !harnesstest.PollUntil(t, 10*time.Second, time.Millisecond, func() bool {
		p, err := proctable.Read(program.PID)
		return err == nil && p.Stopped
	}) {
		t.Fatalf("process %d never stopped", program.PID)
	}
	return program
}

// backgroundProgram stands in for an agent that runs on without a terminal's
// foreground, wherever the tests run.
func backgroundProgram(t *testing.T) backend.Process {
	t.Helper()
	_, program := startProgram(t)
	return program
}

func startProgram(t *testing.T) (*proctest.Held, backend.Process) {
	t.Helper()
	cmd := exec.Command("/bin/sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	held := proctest.Start(t, cmd, "")
	p, err := proctable.Read(held.PID())
	if err != nil {
		t.Fatalf("read a program just started: %v", err)
	}
	return held, backend.Process{PID: p.PID, Started: p.Started}
}

// thisProcess stands in for a running agent, wherever it runs.
func thisProcess(t *testing.T) backend.Process {
	t.Helper()
	p, err := proctable.Read(os.Getpid())
	if err != nil {
		t.Fatalf("read the test's own process: %v", err)
	}
	return backend.Process{PID: p.PID, Started: p.Started}
}

func stageAgents(t *testing.T, dir string, records agents.Records) {
	t.Helper()
	if err := agents.Write(dir, records); err != nil {
		t.Fatal(err)
	}
}

func TestPickerSnoozer(t *testing.T) {
	t.Run("it puts the session to sleep", func(t *testing.T) {
		fake, dir, _ := stageSnoozable(t)
		z, s := snoozable(fake)
		if err := z.Snooze(s, false); err != nil {
			t.Fatalf("Snooze: %v", err)
		}
		assertSnoozed(t, fake, dir)
	})

	t.Run("one that fails is told by its label, and logged", func(t *testing.T) {
		sink := logtest.Install(t)
		fake, _, _ := stageSnoozable(t)
		fake.StopAnswering("api-x7Kd9a")
		z, s := snoozable(fake)

		err := z.Snooze(s, false)

		if want := "Couldn't snooze api work: it isn't answering. It's still running."; err == nil || err.Error() != want {
			t.Errorf("Snooze = %v, want %q", err, want)
		}
		sink.Records().Matching("sessions", "snooze failed").AtExactLevel(slog.LevelWarn).Only(t, "the failure")
	})

	t.Run("one whose session stops answering as it is ended is said to be untold", func(t *testing.T) {
		fake, _, _ := stageSnoozable(t)
		_, s := snoozable(fake)
		z := pickerSnoozer{ctx: context.Background(), b: endingBy{Fake: fake, before: func() { fake.TurnAway(s.Name) }}}

		err := z.Snooze(s, false)

		if want := "Couldn't snooze api work: it isn't answering. Portal couldn't tell whether it's still running."; err == nil || err.Error() != want {
			t.Errorf("Snooze = %v, want %q", err, want)
		}
	})

	// Until its attach leads it, an open of the session holds the take lock.
	t.Run("it waits for an open under way", func(t *testing.T) {
		fake, dir, _ := stageSnoozable(t)
		release, err := runnerreg.New(dir).LockTake(t.Context(), "api-x7Kd9a", time.Second)
		if err != nil {
			t.Fatal(err)
		}
		z, s := snoozable(fake)
		ended := make(chan error, 1)
		go func() { ended <- z.Snooze(s, false) }()

		time.Sleep(50 * time.Millisecond)
		if _, running := fake.Held("api-x7Kd9a"); !running {
			t.Error("the session was ended under an open, whose attach would have made a new one of its name")
		}
		release()

		if err := <-ended; err != nil {
			t.Fatalf("Snooze: %v", err)
		}
		assertSnoozed(t, fake, dir)
	})
}

// The command an agent's start hook stored goes with a snooze only when the
// agent has gone, and says where the session comes back while it stays.
func TestPickerSnoozer_AnAgentsResumeCommand(t *testing.T) {
	const agent, command = 7120, "agent --resume 'first-1'"
	started := joinCreated.Add(time.Minute)
	stage := func(t *testing.T) (fake *backendtest.Fake, snoozed func() (sessionindex.Entry, string), procs map[int]proctable.Process) {
		fake, dir, _ := stageSnoozable(t)
		fake.SetWorkDir("api-x7Kd9a", "/work/shell")
		fake.SetProgramDir(agent, "/work/agent")
		procs = map[int]proctable.Process{agent: {PID: agent, Command: "agent", Started: started}}
		withFuncSeam(t, &readProcess, func(pid int) (proctable.Process, error) {
			if p, ok := procs[pid]; ok {
				return p, nil
			}
			return proctable.Process{}, proctable.ErrGone
		})
		store, err := loadHookStore()
		if err != nil {
			t.Fatal(err)
		}
		process := hooks.Process{PID: agent, Started: started}
		if err := store.Set("api-x7Kd9a", hooks.EventOnResume, hooks.Registration{Command: command, Owner: &hooks.Owner{Nearest: process, Outermost: process}}, hooks.ViaCLI); err != nil {
			t.Fatal(err)
		}
		return fake, func() (sessionindex.Entry, string) {
			t.Helper()
			z, s := snoozable(fake)
			if err := z.Snooze(s, false); err != nil {
				t.Fatalf("Snooze: %v", err)
			}
			idx, err := sessionindex.Read(dir)
			if err != nil {
				t.Fatal(err)
			}
			held, err := store.Load(hooks.ViaInternal)
			if err != nil {
				t.Fatal(err)
			}
			e, _ := idx.Lookup("api-x7Kd9a")
			return e, held["api-x7Kd9a"][hooks.EventOnResume.String()].Command
		}, procs
	}

	t.Run("running, it is kept, to run where the agent works", func(t *testing.T) {
		_, snoozed, _ := stage(t)
		if e, kept := snoozed(); kept != command || e.Cwd != "/work/agent" {
			t.Errorf("resume command = %q, in %q; want %q, in /work/agent", kept, e.Cwd, command)
		}
	})

	t.Run("left, it is removed, and the session comes back where its shell is", func(t *testing.T) {
		_, snoozed, procs := stage(t)
		delete(procs, agent)
		if e, kept := snoozed(); kept != "" || e.Cwd != "/work/shell" {
			t.Errorf("resume command = %q, in %q; want none, in /work/shell", kept, e.Cwd)
		}
	})

	t.Run("left, but not to be removed, it is kept to run where the agent worked", func(t *testing.T) {
		_, snoozed, procs := stage(t)
		if _, err := sessionindex.Update(os.Getenv("PORTAL_STATE_DIR"), "internal", func(idx *sessionindex.Index) error {
			idx.RecordCwd("api-x7Kd9a", "/work/agent")
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		delete(procs, agent)
		unwritable := filepath.Dir(os.Getenv("PORTAL_HOOKS_FILE"))
		if err := os.Chmod(unwritable, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(unwritable, 0o700) })

		if e, kept := snoozed(); kept != command || e.Cwd != "/work/agent" {
			t.Errorf("resume command = %q, in %q; want %q, in /work/agent", kept, e.Cwd, command)
		}
	})

	// Its login shell may still be starting, which works elsewhere for a moment.
	for name, kept := range map[string]string{"running": command, "left": ""} {
		t.Run(name+" in a session just made, the session comes back where that was started", func(t *testing.T) {
			fake, snoozed, procs := stage(t)
			fake.Now = func() time.Time { return joinCreated.Add(4 * time.Second) }
			if kept == "" {
				delete(procs, agent)
			}
			if e, got := snoozed(); got != kept || e.Cwd != "/work/api" {
				t.Errorf("resume command = %q, in %q; want %q, in /work/api", got, e.Cwd, kept)
			}
		})
	}
}

func TestNotSnoozed_Words(t *testing.T) {
	const running = " It's still running."
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"a session that doesn't answer":   {fmt.Errorf("read: %w", backend.ErrTimeout), "Couldn't snooze api work: it isn't answering." + running},
		"a kill never sent":               {fmt.Errorf("%w: %w", backend.ErrKillUnsent, backend.ErrTimeout), "Couldn't snooze api work: it isn't answering." + running},
		"a session that may have ended":   {fmt.Errorf("%w: %w", snooze.ErrUntold, backend.ErrTimeout), "Couldn't snooze api work: it isn't answering. Portal couldn't tell whether it's still running."},
		"a kill never confirmed":          {fmt.Errorf("%w: %w", snooze.ErrUnconfirmed, backend.ErrTimeout), "api work hasn't ended yet, and may still go to sleep."},
		"a session being opened":          {fmt.Errorf("%w: timed out", errBeingOpened), "Couldn't snooze api work: another terminal is opening it." + running},
		"a session being ended already":   {fmt.Errorf("%w: timed out", errBeingEnded), "api work is being snoozed or killed already."},
		"a mark that couldn't be made":    {fmt.Errorf("%w: disk full", snooze.ErrUnmarked), "api work has ended, but Portal couldn't record it as asleep: disk full."},
		"a session not saved":             {snooze.ErrUnsaved, "Couldn't snooze api work: Portal hasn't saved it yet." + running},
		"anything else":                   {errors.New("disk full"), "Couldn't snooze api work: disk full." + running},
		"a session killed meanwhile":      {snooze.ErrKilled, "Couldn't snooze api work: it was killed meanwhile."},
		"a session gone before it began":  {backend.ErrNoSuchSession, "No session found: api work"},
		"a session held under other case": {&backend.HeldAsError{Held: "API-x7Kd9a"}, "No session found: api work; did you mean API-x7Kd9a?"},
	} {
		t.Run(name, func(t *testing.T) {
			shown := notSnoozed(tui.Session{Name: "api-x7Kd9a", Label: "api work"}, tc.err)
			if got := shown.Error(); got != tc.want {
				t.Errorf("shown as %q, want %q", got, tc.want)
			}
			_, ended := errors.AsType[tui.EndedError](shown)
			if want := errors.Is(tc.err, snooze.ErrUnmarked); ended != want {
				t.Errorf("it says the session has ended %v, want %v", ended, want)
			}
		})
	}
}

// endingBy is the Fake, each Kill running before first.
type endingBy struct {
	*backendtest.Fake
	before func()
}

func (e endingBy) Kill(ctx context.Context, name string) error {
	e.before()
	return e.Fake.Kill(ctx, name)
}

func (e endingBy) AttachCommand(ctx context.Context, name string) (backend.Command, error) {
	return envBackend{Fake: e.Fake, env: attachEnv}.AttachCommand(ctx, name)
}

// Each snooze takes the session's take lock, so a second waits for the first.
func TestPickerSnoozer_OneWaitingOnAnotherSaysSo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake, dir, _ := stageSnoozable(t)
		first := pickerSnoozer{ctx: context.Background(), b: endingBy{Fake: fake, before: func() { time.Sleep(2 * snooze.LockWait) }}}
		_, s := snoozable(fake)
		firstEnd := make(chan error, 1)
		go func() { firstEnd <- first.Snooze(s, false) }()
		synctest.Wait()
		second, _ := snoozable(fake)

		err := second.Snooze(s, false)

		if want := "api work is being snoozed or killed already."; err == nil || err.Error() != want {
			t.Errorf("the second = %v, want %q", err, want)
		}
		if err := <-firstEnd; err != nil {
			t.Errorf("the first: %v", err)
		}
		assertSnoozed(t, fake, dir)
	})
}

// A snooze is only known to have failed once the picker that began it has gone,
// as on z then q.
func TestOpen_TellsOfASnoozeThatFailedOnceItsPickerHadClosed(t *testing.T) {
	// One not answering is asked about first: nothing says whether its agent is at
	// work. The highlight then goes on to the other.
	const why = "Couldn't snooze api work: it isn't answering. It's still running."
	stage := func(t *testing.T, scripts ...[]pickerStep) (*attachRecorder, *realPickers) {
		t.Helper()
		fake, _, rec := stageSnoozable(t)
		fake.StopAnswering("api-x7Kd9a")
		return rec, stageRealPickers(t, fake, scripts...)
	}
	open := func(t *testing.T, args ...string) (stderr string) {
		t.Helper()
		_, errs, err := runRootCmd(t, append([]string{"open"}, args...)...)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		return errs.String()
	}

	runInBubble(t, "the picker quit, Portal says so as it exits", func(t *testing.T) {
		stage(t, []pickerStep{typed('z'), rested, typed('y'), typed('q')})
		if got := open(t); got != why+"\n" {
			t.Errorf("stderr = %q, want %q", got, why)
		}
	})

	runInBubble(t, "another session opened, the next picker opens saying so, and Portal again where that is quit unread", func(t *testing.T) {
		rec, pickers := stage(t, []pickerStep{typed('z'), rested, typed('y'), typedCode(tea.KeyDown), typedCode(tea.KeyEnter)}, []pickerStep{typed('q')})
		// The snooze has failed by the time blog is left.
		rec.answer(runResult{out: runner.Outcome{Action: attachkeys.Detach}, ended: synctest.Wait})

		stderr := open(t)

		if len(pickers.opened) != 2 || strings.Contains(pickers.opened[0], why) || !strings.Contains(pickers.opened[1], why) {
			t.Errorf("the pickers opened on\n%s\nwant the second alone saying %q", strings.Join(pickers.opened, "\n"), why)
		}
		if stderr != why+"\n" || rec.onlyRun(t).Session != "blog-c3d4" {
			t.Errorf("stderr = %q, attached %q; want %q, and the pick attached", stderr, rec.runs[0].Session, why)
		}
	})

	runInBubble(t, "another session opened, and left for the shell, Portal says so as it exits", func(t *testing.T) {
		rec, _ := stage(t, []pickerStep{typed('z'), rested, typed('y'), typedCode(tea.KeyDown), typedCode(tea.KeyEnter)})
		rec.answer(outcome(attachkeys.DetachToShell))
		if got := open(t); got != why+"\n" {
			t.Errorf("stderr = %q, want %q", got, why)
		}
	})

	runInBubble(t, "another session opened by an exec, which runs nothing after it, Portal says so first", func(t *testing.T) {
		rec, _ := stage(t, []pickerStep{typed('z'), rested, typed('y'), typedCode(tea.KeyDown), typedCode(tea.KeyEnter)})
		rec.answer(runResult{err: runner.ErrNoTerminal})
		var said string
		rec.onExec = func() { said = rootCmd.ErrOrStderr().(fmt.Stringer).String() }
		if open(t); len(rec.execs) != 1 || said != why+"\n" {
			t.Errorf("stderr = %q as the last of %d execs ran, want %q", said, len(rec.execs), why)
		}
	})

	runInBubble(t, "begun by the snooze key, Portal says so as it exits", func(t *testing.T) {
		fake, _, rec := stageSnoozable(t)
		rec.answer(runResult{out: runner.Outcome{Action: attachkeys.Snooze}, ended: func() { fake.StopAnswering("api-x7Kd9a") }})
		stageRealPickers(t, fake, []pickerStep{rested, typed('y'), typedCode(tea.KeyEscape), typed('q')})
		if got := open(t, "api-x7Kd9a"); got != why+"\n" {
			t.Errorf("stderr = %q, want %q", got, why)
		}
	})

	runInBubble(t, "one the picker showed, and was quit at once, Portal says as it exits", func(t *testing.T) {
		_, pickers := stage(t, []pickerStep{typed('z'), rested, typedAndLanded('y'), typed('q')})
		if got := open(t); got != why+"\n" || !strings.Contains(pickers.shown[0][2], why) {
			t.Errorf("stderr = %q, the picker showing\n%s\nwant %q in both", got, pickers.shown[0][2], why)
		}
	})
}

func TestOpenRun_HandsOnEachFailureOnce(t *testing.T) {
	run, one, two := &openRun{}, errors.New("One."), errors.New("Two.")
	run.add(two, one)
	run.add(errors.New("Two."))
	if got, _ := run.take(); len(got) != 2 || !errors.Is(got[0], one) || got[1].Error() != two.Error() {
		t.Errorf("took %v, want each once, the one that failed last behind", got)
	}
	if got, _ := run.take(); len(got) != 0 {
		t.Errorf("took %v again, want none", got)
	}
}

func TestAttach_SnoozeKey(t *testing.T) {
	t.Run("it opens the picker to snooze the session, snoozing nothing itself", func(t *testing.T) {
		fake, rec := stageAttach(t, "api-x7Kd9a", "blog-c3d4")
		rec.answer(runResult{out: runner.Outcome{Switch: "blog-c3d4"}}, outcome(attachkeys.Snooze))
		picker := stagePicker(t)

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if !slices.Equal(picker.asks, []tui.SessionAsk{{Session: "blog-c3d4"}}) || !slices.Equal(picker.failed, []string{""}) {
			t.Errorf("the picker was asked for %v, telling %q; want one snooze of the session switched to", picker.asks, picker.failed)
		}
		if kills := fake.CallsTo(backendtest.OpKill); len(kills) != 0 {
			t.Errorf("Kill calls = %+v, want none before the picker's", kills)
		}
	})

	t.Run("one the runner refused, unsure of the session, opens the picker on why, snoozing nothing", func(t *testing.T) {
		_, rec := stageAttach(t, "api-x7Kd9a")
		refused := fmt.Errorf("snooze refused: %w", runner.ErrUnconfirmed)
		rec.answer(runResult{out: runner.Outcome{Action: attachkeys.Snooze, Err: refused}})
		picker := stagePicker(t)

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if !slices.Equal(picker.failed, []string{refused.Error()}) || !slices.Equal(picker.asks, []tui.SessionAsk{{}}) {
			t.Errorf("the picker opened to tell %q, to snooze %v; want why alone", picker.failed, picker.asks)
		}
	})

	runInBubble(t, "quitting the picker after leaves the shell where the snooze found its work, not where the attach did", func(t *testing.T) {
		fake, _, rec := stageSnoozable(t)
		moved, cwdFile := t.TempDir(), filepath.Join(t.TempDir(), "cwd")
		rec.answer(runResult{out: runner.Outcome{Action: attachkeys.Snooze}, ended: func() { fake.SetWorkDir("api-x7Kd9a", moved) }})
		stageRealPickers(t, fake, []pickerStep{typedCode(tea.KeyEscape), typed('q')})

		if _, _, err := runRootCmd(t, "open", "--cwd-file", cwdFile, "api-x7Kd9a"); err != nil {
			t.Fatalf("open: %v", err)
		}
		if left, err := os.ReadFile(cwdFile); err != nil || string(left) != moved {
			t.Errorf("the shell is left in %q, %v; want %q", left, err, moved)
		}
	})

	t.Run("the picker puts it to sleep on the screen that says so, which Esc leaves for the list", func(t *testing.T) {
		fake, dir, _ := stageSnoozable(t)
		pickers := stageRealPickers(t, fake, []pickerStep{typedCode(tea.KeyEscape), typed('q')})

		if _, err := reopenPicker(contextCommand(), fake, pickerLanding{ask: tui.SessionAsk{Session: "api-x7Kd9a"}}); err != nil {
			t.Fatalf("reopenPicker: %v", err)
		}

		assertSnoozed(t, fake, dir)
		if screen, list := pickers.opened[0], pickers.shown[0][0]; !strings.Contains(screen, "⏾ Snoozing") || !strings.Contains(list, "most recent") {
			t.Errorf("the picker opened on\n%s\nand Esc led to\n%s\nwant it snoozed unasked, then the list", screen, list)
		}
	})
}

func TestAttach_SnoozeToShellKey(t *testing.T) {
	const name = "api-x7Kd9a"
	stage := func(t *testing.T) (*backendtest.Fake, string, *attachRecorder) {
		t.Helper()
		fake, dir, rec := stageSnoozable(t)
		rec.answer(outcome(attachkeys.SnoozeToShell))
		return fake, dir, rec
	}
	atWork := func(t *testing.T, dir string) {
		t.Helper()
		stageAgents(t, dir, agents.Records{name: heardRecord(programstatus.Working, joinCreated, suspendedProgram(t))})
	}
	// open is the line's stderr.
	open := func(t *testing.T, args ...string) string {
		t.Helper()
		_, stderr, err := runRootCmd(t, append([]string{"open"}, args...)...)
		if err != nil {
			t.Errorf("open = %v, want nil", err)
		}
		return stderr.String()
	}

	runInBubble(t, "the session is snoozed and Portal exits in its directory, no picker drawn", func(t *testing.T) {
		fake, dir, rec := stage(t)
		stageRealPickers(t, fake)
		cwdFile, moved := filepath.Join(t.TempDir(), "cwd"), t.TempDir()
		rec.results[0].ended = func() { fake.SetWorkDir(name, moved) }

		said := open(t, "--cwd-file", cwdFile, name)

		if _, running := fake.Held(name); running || said != "" {
			t.Errorf("running %v, saying %q; want it snoozed, nothing said", running, said)
		}
		idx, err := sessionindex.Read(dir)
		if err != nil {
			t.Fatal(err)
		}
		if e, _ := idx.Lookup(name); !e.Snoozed() {
			t.Errorf("entry = %+v, want it snoozed", e)
		}
		if left, err := os.ReadFile(cwdFile); err != nil || string(left) != moved {
			t.Errorf("the shell is left in %q, %v; want where its work had moved to, %q", left, err, moved)
		}
	})

	runInBubble(t, "one that fails says why as Portal exits", func(t *testing.T) {
		fake, _, _ := stage(t)
		stageRealPickers(t, fake)
		fake.Fail(backendtest.OpKill, backend.ErrTimeout)
		if said := open(t, name); !strings.Contains(said, "api work") || strings.Count(said, "\n") != 1 {
			t.Errorf("stderr = %q, want why once", said)
		}
	})

	// In no bubble, whose time stands still while the program at work runs.
	t.Run("one at work is asked about, and y snoozes it and goes to the shell", func(t *testing.T) {
		fake, dir, rec := stage(t)
		atWork(t, dir)
		pickers := stageRealPickers(t, fake, []pickerStep{rested, typed('y')})

		said := open(t, name)

		if assertSnoozed(t, fake, dir); said != "" || len(rec.runs) != 1 || !strings.Contains(pickers.opened[0], "Snooze session?") {
			t.Errorf("saying %q after %d attaches, the picker\n%s\nwant the question, then the shell", said, len(rec.runs), pickers.opened[0])
		}
	})

	t.Run("and Esc goes back into it", func(t *testing.T) {
		fake, dir, rec := stage(t)
		atWork(t, dir)
		stageRealPickers(t, fake, []pickerStep{rested, typedCode(tea.KeyEscape)})

		open(t, name)

		if _, running := fake.Held(name); !running || len(rec.runs) != 2 || rec.runs[1].Session != name {
			t.Errorf("running %v after %d attaches; want it left running and attached again", running, len(rec.runs))
		}
	})

	runInBubble(t, "one that isn't answering is asked about, since nothing can tell", func(t *testing.T) {
		fake, _, rec := stage(t)
		rec.results[0].ended = func() { fake.StopAnswering(name) }
		pickers := stageRealPickers(t, fake, []pickerStep{rested, typedCode(tea.KeyEscape), typed('q')})
		open(t, name)
		if !strings.Contains(pickers.opened[0], "Snooze session?") {
			t.Errorf("the picker shows\n%s\nwant the question", pickers.opened[0])
		}
	})

	runInBubble(t, "one gone already leaves nothing to do but go to the shell", func(t *testing.T) {
		fake, _, rec := stage(t)
		rec.results[0].ended = func() { fake.Remove(name) }
		stageRealPickers(t, fake)
		if said := open(t, name); said != "" {
			t.Errorf("stderr = %q, want nothing", said)
		}
	})

	t.Run("one the runner refused, unsure of the session, opens the picker on why, snoozing nothing", func(t *testing.T) {
		_, rec := stageAttach(t, name)
		refused := fmt.Errorf("snooze refused: %w", runner.ErrUnconfirmed)
		rec.answer(runResult{out: runner.Outcome{Action: attachkeys.SnoozeToShell, Err: refused}})
		picker := stagePicker(t)

		if err := openSession(contextCommand(), name); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if !slices.Equal(picker.failed, []string{refused.Error()}) || !slices.Equal(picker.asks, []tui.SessionAsk{{}}) {
			t.Errorf("the picker opened to tell %q, to snooze %v; want why alone", picker.failed, picker.asks)
		}
	})

	runInBubble(t, "its window closing as it snoozes, no picker having been up, cuts nothing short", func(t *testing.T) {
		fake, dir, _ := stage(t)
		stageRealPickers(t, fake)
		stageSlow(t, fake, 3*time.Second)
		w := stageSignalledWindow(t)
		time.AfterFunc(time.Second, w.hangUp)
		open(t, name)
		if assertSnoozed(t, fake, dir); w.ends != 0 {
			t.Error("the hangup ended Portal with its session half snoozed")
		}
		time.Sleep(time.Minute)
	})
}

// A session snoozed is one more asleep: the picker's own list says so, and
// opening it brings it back.
func TestSnoozedSessionIsListedAsleep(t *testing.T) {
	fake, _, _ := stageSnoozable(t)
	z, s := snoozable(fake)
	if err := z.Snooze(s, false); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	listed, err := pickerLister{ctx: t.Context(), b: fake}.ListSessions()

	if err != nil || !slices.ContainsFunc(listed, func(s tui.Session) bool { return s.Name == "api-x7Kd9a" && s.Asleep }) {
		t.Errorf("listed %+v, %v; want api asleep", listed, err)
	}
	if kept, err := (keptSessions{ctx: t.Context()}).IsKept("api-x7Kd9a"); err != nil || !kept {
		t.Errorf("IsKept = %v, %v; want it there to open", kept, err)
	}
}

// An open waits for the take lock a snooze of its session holds, and then finds
// the session ended.
func TestAttach_BringsBackASessionSnoozedAsItWasOpened(t *testing.T) {
	const name = "api-x7Kd9a"
	// stage has the attach's wait for the lock see end run, and the bring-back
	// make the session again unless it fails with err.
	stage := func(t *testing.T, end func(fake *backendtest.Fake) error, err error) (rec *attachRecorder, brought *[]string) {
		t.Helper()
		fake, _, rec := stageSnoozable(t)
		rec.runners.onLock = func(session string) {
			if _, running := fake.Held(name); session == name && running && len(*brought) == 0 {
				if err := end(fake); err != nil {
					t.Fatal(err)
				}
			}
		}
		brought = &[]string{}
		withFuncSeam(t, &bringBackFunc, func(_ context.Context, session string) (restore.Brought, error) {
			*brought = append(*brought, session)
			if err != nil {
				return 0, err
			}
			fake.Add(backend.Session{Name: session, Created: joinCreated.Add(time.Hour), PID: 5151})
			return restore.BroughtBack, nil
		})
		return rec, brought
	}
	snoozed := func(fake *backendtest.Fake) error { return snoozeSession(context.Background(), fake, name, "tui", nil) }
	pick := func(t *testing.T) error {
		b, err := attachingBackend()
		if err != nil {
			t.Fatal(err)
		}
		return newSessionConnector(contextCommand(), b).ConnectPick(name)
	}

	for how, open := range map[string]func(t *testing.T) error{
		"by name":                func(*testing.T) error { return runOpen(name) },
		"picked in the picker":   pick,
		"in a window of a burst": func(*testing.T) error { return runOpen("--session", name, "--ack", "b1:t1") },
	} {
		t.Run(how, func(t *testing.T) {
			rec, brought := stage(t, snoozed, nil)

			if err := open(t); err != nil {
				t.Fatalf("open = %v, want the session brought back", err)
			}

			if !slices.Equal(*brought, []string{name}) || !slices.Equal(ranSessions(rec), []string{name}) {
				t.Errorf("brought back %q, attached %q; want it once each", *brought, ranSessions(rec))
			}
		})
	}

	t.Run("switched to from another session", func(t *testing.T) {
		rec, brought := stage(t, snoozed, nil)
		rec.answer(runResult{out: runner.Outcome{Switch: name}})

		if err := runOpen("blog-c3d4"); err != nil {
			t.Fatalf("open = %v, want the session brought back", err)
		}

		if !slices.Equal(*brought, []string{name}) || !slices.Equal(ranSessions(rec), []string{"blog-c3d4", name}) {
			t.Errorf("brought back %q, attached %q", *brought, ranSessions(rec))
		}
	})

	t.Run("one killed meanwhile is no session found", func(t *testing.T) {
		rec, brought := stage(t, func(fake *backendtest.Fake) error {
			return killSession(context.Background(), fake, tui.Session{Name: name}, "cli", nil)
		}, nil)

		err := runOpen(name)

		if err == nil || err.Error() != "No session found: "+name || len(*brought) != 0 || len(rec.runs) != 0 {
			t.Errorf("open = %v, brought back %q, attached %q; want no session found", err, *brought, ranSessions(rec))
		}
	})

	// Why it can't be may read as a fault of a running session's own.
	for _, cause := range []error{errors.New("refused"), backend.ErrNoSuchSession, backend.ErrTimeout} {
		why := fmt.Sprintf("Couldn't bring back api work: %v. It's still asleep.", cause)

		t.Run(fmt.Sprintf("by name, one that can't be brought back says why: %v", cause), func(t *testing.T) {
			stage(t, snoozed, cause)
			if err := runOpen(name); err == nil || err.Error() != why || !errors.Is(err, cause) {
				t.Errorf("open = %v, want %q", err, why)
			}
		})

		t.Run(fmt.Sprintf("picked, one that can't be brought back opens the picker again on why: %v", cause), func(t *testing.T) {
			stage(t, snoozed, cause)
			picker := stagePicker(t)
			if err := pick(t); err != nil {
				t.Fatalf("pick = %v", err)
			}
			if !slices.Equal(picker.failed, []string{why}) {
				t.Errorf("the picker opened to tell %q, want %q", picker.failed, why)
			}
		})
	}
}
