package zmx_test

import (
	"errors"
	"reflect"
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
		{"nor of another shell there, as a prompt's own helper is", []zmx.Process{prompt, run(child(inner, pid, pid, "zsh", ""), 60, "-zsh")}, there()},
		{"nor of a helper left in a bash's own group by its startup files", []zmx.Process{
			run(leading(pid, pid, "bash", ""), 0, "-bash"), run(child(inner, pid, pid, "statusd", ""), 1, "statusd"),
		}, there()},
		{"but a program in the shell's own group since, as a substitution's is", []zmx.Process{
			run(leading(pid, pid, "bash", ""), 0, "-bash"), run(child(inner, pid, pid, "make", ""), 60, "make"),
		}, there(job("make", inner, 60))},
		{"a program just started, in a session just made", []zmx.Process{behind(agent), run(child(agent, pid, agent, "node", ""), 1, "npm run dev --token=hunter2", "")}, there(job("npm", agent, 1))},
		{"a program in a subshell just started", []zmx.Process{
			behind(inner), run(child(inner, pid, inner, "zsh", ""), 60, "-zsh"), run(child(agent, inner, inner, "make", ""), 60, "make"),
		}, there(job("make", agent, 60))},
		{"each of a pipeline, the first started first", []zmx.Process{
			behind(agent), run(child(inner, pid, agent, "tee", ""), 2, "tee"), run(child(agent, pid, agent, "make", ""), 1, "make"),
		}, there(job("make", agent, 1), job("tee", inner, 2))},
		{"what a script runs, by the script's name", []zmx.Process{
			behind(inner), run(child(inner, pid, inner, "bash", ""), 1, "bash", "./deploy.sh", "hunter2"), run(child(agent, inner, inner, "ssh", ""), 2, "ssh"),
		}, there(job("deploy.sh", agent, 2))},
		{"a script between its commands", []zmx.Process{behind(inner), run(child(inner, pid, inner, "bash", ""), 1, "bash", "deploy.sh")}, there(job("deploy.sh", inner, 1))},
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
		{"nothing of Portal's own", []zmx.Process{behind(agent), run(child(agent, pid, agent, "portal", ""), 1, "/opt/homebrew/bin/portal", "open")}, there()},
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
