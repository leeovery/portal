package zmx_test

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/proctable"
)

func TestJobs(t *testing.T) {
	const pid, inner, agent, later = 100, 101, 102, 103
	began := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	run := func(p zmx.Process, seconds int, argv ...string) zmx.Process {
		p.Args.Argv, p.Started = argv, began.Add(time.Duration(seconds)*time.Second)
		return p
	}
	stopped := func(p zmx.Process) zmx.Process {
		p.Stopped = true
		return p
	}
	failing := func(p zmx.Process, err error) zmx.Process {
		p.Err = err
		return p
	}
	forked := func(p zmx.Process) zmx.Process {
		p.Forked = true
		return p
	}
	elsewhere := func(p zmx.Process) zmx.Process {
		p.ReadsTerminal = false
		return p
	}
	detached := func(p zmx.Process) zmx.Process {
		p.Terminal = false
		return p
	}
	unseen := func(p zmx.Process, err error) zmx.Process {
		p.InputErr = err
		return p
	}
	job := func(name string, pid, seconds int) foreground.Job {
		return foreground.Job{Name: name, PID: pid, Started: began.Add(time.Duration(seconds) * time.Second)}
	}
	away := func(j foreground.Job) foreground.Job {
		j.Suspended = true
		return j
	}
	there := func(jobs ...foreground.Job) foreground.Jobs { return foreground.Jobs{There: jobs} }
	untold := foreground.Jobs{Untold: true}
	prompt := run(leading(pid, pid, "zsh", ""), 0, "-zsh")
	behind := func(front int) zmx.Process { return run(leading(pid, front, "zsh", ""), 0, "-zsh") }

	for _, tt := range []struct {
		name  string
		procs []zmx.Process
		want  foreground.Jobs
	}{
		{"nothing of a shell at its prompt", []zmx.Process{prompt}, there()},
		{"nor of a job in the background", []zmx.Process{prompt, run(child(agent, pid, agent, "make", ""), 60, "make")}, there()},
		{"nor of another shell there, as a prompt's own helper is", []zmx.Process{prompt, forked(run(child(inner, pid, pid, "zsh", ""), 60, "-zsh"))}, there()},
		{"nor of a helper its startup files left in a bash's own group, however long since the shell began", []zmx.Process{
			run(leading(pid, pid, "bash", ""), 0, "bash"), elsewhere(run(child(inner, pid, pid, "statusd", ""), 600, "statusd")),
			elsewhere(forked(run(child(agent, pid, pid, "bash", ""), 600, "bash"))), elsewhere(run(child(later, agent, pid, "tee", ""), 600, "tee")),
		}, there()},
		{"but what the last line of its startup files runs", []zmx.Process{
			run(leading(pid, pid, "bash", ""), 0, "-bash"), run(child(inner, pid, pid, "npm", ""), 1, "npm"),
		}, there(job("npm", inner, 1))},
		{"but a program in the shell's own group , as a substitution's is", []zmx.Process{
			run(leading(pid, pid, "bash", ""), 0, "-bash"), run(child(inner, pid, pid, "make", ""), 60, "make"),
		}, there(job("make", inner, 60))},
		{"a program just started, in a session just made", []zmx.Process{behind(agent), run(child(agent, pid, agent, "node", ""), 1, "npm run dev --token=hunter2", "")}, there(job("npm", agent, 1))},
		{"a program in a subshell, whatever it reads", []zmx.Process{
			behind(inner), forked(run(child(inner, pid, inner, "zsh", ""), 60, "-zsh")), elsewhere(run(child(agent, inner, inner, "make", ""), 60, "make")),
		}, there(job("make", agent, 60))},
		{"each of a pipeline, the first started first", []zmx.Process{
			behind(agent), run(child(inner, pid, agent, "tee", ""), 2, "tee"), run(child(agent, pid, agent, "make", ""), 1, "make"),
		}, there(job("make", agent, 1), job("tee", inner, 2))},
		{"what a script runs, by the script's name", []zmx.Process{
			behind(inner), run(child(inner, pid, inner, "bash", ""), 1, "bash", "./deploy.sh", "hunter2"), run(child(agent, inner, inner, "ssh", ""), 2, "ssh"),
		}, there(job("deploy.sh", agent, 2))},
		{"a script between its commands", []zmx.Process{behind(inner), run(child(inner, pid, inner, "bash", ""), 1, "bash", "deploy.sh")}, there(job("deploy.sh", inner, 1))},
		{"a prompt a script opens, by the script's name", []zmx.Process{
			behind(agent), run(child(inner, pid, inner, "bash", ""), 1, "bash", "deploy.sh"), run(child(agent, inner, agent, "bash", ""), 2, "bash"),
		}, there(job("deploy.sh", agent, 2))},
		{"a script, another user's program under it", []zmx.Process{run(leading(pid, agent, "bash", ""), 0, "bash", "deploy.sh")}, there(job("deploy.sh", pid, 0))},
		{"what a script runs ahead of what it is piped to", []zmx.Process{
			behind(inner), run(child(inner, pid, inner, "bash", ""), 1, "bash", "deploy.sh"), run(child(later, inner, inner, "ssh", ""), 3, "ssh"), run(child(agent, pid, inner, "tee", ""), 2, "tee"),
		}, there(job("deploy.sh", later, 3), job("tee", agent, 2))},
		{"a shell reading its commands from a file", []zmx.Process{behind(inner), elsewhere(run(child(inner, pid, inner, "bash", ""), 1, "bash"))}, there(job("bash", inner, 1))},
		{"what one runs", []zmx.Process{
			behind(inner), elsewhere(run(child(inner, pid, inner, "bash", ""), 1, "bash", "-s", "--", "hunter2")), elsewhere(run(child(agent, inner, inner, "make", ""), 2, "make")),
		}, there(job("make", agent, 2))},
		{"a shell reading its commands from a pipe, a line of it at the terminal", []zmx.Process{
			behind(agent), exiting(child(agent, pid, agent, "curl", "")), run(child(inner, pid, agent, "bash", ""), 1, "bash"),
		}, there(job("bash", inner, 1))},
		{"a loop reading a pipe", []zmx.Process{behind(agent), elsewhere(forked(run(child(inner, pid, agent, "bash", ""), 1, "-bash")))}, there(job("bash", inner, 1))},
		{"nothing of a subshell running none", []zmx.Process{behind(inner), forked(run(child(inner, pid, inner, "zsh", ""), 1, "-zsh"))}, there()},
		{"a shell whose input can't be read", []zmx.Process{unseen(prompt, errors.New("EPERM"))}, untold},
		{"what shares a prompt's group and can't be read", []zmx.Process{prompt, unseen(run(child(inner, pid, pid, "make", ""), 1, "make"), errors.New("EPERM"))}, untold},
		{"nothing of one there that went meanwhile", []zmx.Process{prompt, unseen(run(child(inner, pid, pid, "make", ""), 1, "make"), proctable.ErrGone)}, there()},
		{"the program under a shell given a command", []zmx.Process{
			run(leading(pid, pid, "bash", ""), 0, "sh", "-c", "agent; exec zsh"), run(child(inner, pid, pid, "agent", ""), 1, "agent"),
		}, there(job("agent", inner, 1))},
		{"the session's own program, with no shell", []zmx.Process{run(leading(pid, pid, "agent", ""), 0, "agent")}, there(job("agent", pid, 0))},
		{"and one on no terminal", []zmx.Process{run(zmx.Process{Process: proctable.Process{PID: pid, Command: "agent"}}, 0, "agent")}, there(job("agent", pid, 0))},
		{"another user's program under a shell given a command", []zmx.Process{run(leading(pid, inner, "bash", ""), 0, "sh", "-c", "sudo top")}, untold},
		{"nothing of a shell started in the session, at its prompt", []zmx.Process{behind(inner), run(child(inner, pid, inner, "bash", ""), 1, "bash")}, there()},
		{"one suspended at the prompt", []zmx.Process{prompt, stopped(run(child(agent, pid, agent, "vim", ""), 60, "vim", "secret.txt"))}, there(away(job("vim", agent, 60)))},
		{"a script suspended whole", []zmx.Process{
			prompt, stopped(run(child(inner, pid, inner, "bash", ""), 1, "bash", "deploy.sh")), stopped(run(child(agent, inner, inner, "vim", ""), 2, "vim")),
		}, there(away(job("deploy.sh", agent, 2)))},
		{"nothing of a shell suspended", []zmx.Process{prompt, stopped(run(child(inner, pid, inner, "bash", ""), 1, "bash"))}, there()},
		{"what is there ahead of what was suspended before it", []zmx.Process{
			behind(later), stopped(run(child(agent, pid, agent, "vim", ""), 1, "vim")), run(child(later, pid, later, "make", ""), 2, "make"),
		}, there(job("make", later, 2), away(job("vim", agent, 1)))},
		{"another user's program, which isn't listed", []zmx.Process{behind(agent)}, untold},
		{"another user's, one of the user's suspended", []zmx.Process{behind(agent), stopped(run(child(inner, pid, inner, "vim", ""), 1, "vim"))}, foreground.Jobs{There: []foreground.Job{away(job("vim", inner, 1))}, Untold: true}},
		{"a program of no name", []zmx.Process{behind(agent), run(child(agent, pid, agent, "agent", ""), 1)}, there(job("", agent, 1))},
		{"nothing of what Portal has a session wait under", []zmx.Process{behind(agent), run(child(agent, pid, agent, "portal", ""), 1, "/opt/homebrew/bin/portal", "state", "await-terminal")}, there()},
		{"nothing of the Portal that asks, run in the session", []zmx.Process{behind(os.Getpid()), run(child(os.Getpid(), pid, os.Getpid(), "portal", ""), 1, "portal", "snooze", "work")}, there()},
		{"but Portal's picker, which can't be named", []zmx.Process{behind(agent), run(child(agent, pid, agent, "portal", ""), 1, "/opt/homebrew/bin/portal", "open")}, there(job("", agent, 1))},
		{"a session whose own process is ending, a program there yet", []zmx.Process{exiting(prompt), run(child(agent, pid, pid, "make", ""), 1, "make")}, untold},
		{"nothing of one suspended that is exiting", []zmx.Process{prompt, exiting(stopped(run(child(agent, pid, agent, "vim", ""), 1, "vim")))}, there()},
		{"nothing of one stopped on no terminal", []zmx.Process{prompt, detached(stopped(run(child(agent, pid, agent, "serve", ""), 1, "serve")))}, there()},
		{"one whose arguments can't be read", []zmx.Process{behind(agent), failing(run(child(agent, pid, agent, "make", ""), 1), errors.New("EINVAL"))}, untold},
		{"one suspended that can't be read", []zmx.Process{prompt, stopped(failing(run(child(agent, pid, agent, "vim", ""), 1), errors.New("EINVAL")))}, untold},
		{"nothing of one suspended that went meanwhile", []zmx.Process{prompt, stopped(failing(run(child(agent, pid, agent, "vim", ""), 1), proctable.ErrGone))}, there()},
		{"a session whose own process is ending", []zmx.Process{exiting(prompt)}, untold},
		{"a session whose own process has gone", nil, untold},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := newBackend(t, "/tmp/zx-jobs")
			zmx.FakeProcesses(b, tt.procs, nil)
			zmx.FakeNow(b, began.Add(2*time.Second))
			if got, err := b.Jobs(t.Context(), backend.Session{Name: "work", PID: pid, Created: began}); err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Jobs = %+v, %v; want %+v", got, err, tt.want)
			}
			agree(t, b, tt.procs)
		})
	}

	t.Run("it fails with the processes' listing", func(t *testing.T) {
		b, listing := newBackend(t, "/tmp/zx-jobs"), errors.New("sysctl failed")
		zmx.FakeProcesses(b, nil, listing)
		if got, err := b.Jobs(t.Context(), backend.Session{Name: "work", PID: pid}); !errors.Is(err, listing) || !reflect.DeepEqual(got, foreground.Jobs{}) {
			t.Errorf("Jobs = %+v, %v; want the listing's failure", got, err)
		}
	})
}

// agree holds what the row names, of a session of procs, to what a snooze of it asks
// about: the same program, nothing at a prompt, and never nothing where the row can't
// tell, but of a command of Portal's own.
func agree(t *testing.T, b *zmx.Backend, procs []zmx.Process) {
	t.Helper()
	s := backend.Session{Name: "work", PID: 100}
	found, err := b.FindWork(t.Context(), []backend.Work{{Session: s}})
	jobs, jobsErr := b.Jobs(t.Context(), s)
	if err != nil || jobsErr != nil {
		t.Fatal(err, jobsErr)
	}
	row, front := found.Foregrounds["work"], slices.DeleteFunc(slices.Clone(jobs.There), func(j foreground.Job) bool { return j.Suspended })
	waits := slices.ContainsFunc(procs, func(p zmx.Process) bool { return foreground.Own(p.Args.Argv) || p.PID == os.Getpid() })
	unasked := len(jobs.There) == 0 && !jobs.Untold
	if unasked && !waits && !row.Prompt || row.Prompt && len(front) > 0 || row.Program != "" && (len(front) == 0 || front[0].Name != row.Program) {
		t.Errorf("the row has %+v, a snooze asks about %+v", row, jobs)
	}
}
