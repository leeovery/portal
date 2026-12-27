package zmx_test

import (
	"errors"
	"maps"
	"reflect"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/foreground"
)

func TestForeground(t *testing.T) {
	started := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	at := func(p zmx.Process) zmx.Process {
		p.Started = started
		return p
	}
	const pid, inner, agent = 100, 101, 102
	for _, tt := range []struct {
		name  string
		procs []zmx.Process
		want  []int
	}{
		{"a program under Portal's shells, its own children not followed", []zmx.Process{
			leading(pid, pid, "sh", ""), child(inner, pid, pid, "sh", ""), at(child(agent, inner, pid, "agent", "")), child(agent+1, agent, pid, "bun", ""),
		}, []int{agent}},
		{"a shell's foreground job", []zmx.Process{leading(pid, agent, "zsh", ""), at(child(agent, pid, agent, "agent", ""))}, []int{agent}},
		{"the session's own program, with no shell", []zmx.Process{at(leading(pid, pid, "agent", ""))}, []int{pid}},
		{"a program that waits on a shell of its own, whose job has the terminal", []zmx.Process{
			leading(pid, agent+1, "zsh", ""), at(child(agent, pid, agent, "vault", "")), child(inner, agent, inner, "zsh", ""), child(agent+1, inner, agent+1, "vim", ""),
		}, []int{agent}},
		{"no shell at its prompt", []zmx.Process{leading(pid, pid, "zsh", "")}, nil},
		{"no job suspended or in the background", []zmx.Process{leading(pid, pid, "zsh", ""), child(agent, pid, agent, "agent", "")}, nil},
		{"each of a pipeline", []zmx.Process{leading(pid, agent, "zsh", ""), at(child(agent+1, pid, agent, "tee", "")), at(child(agent, pid, agent, "agent", ""))}, []int{agent, agent + 1}},
		{"what is left of a pipeline whose first program has gone", []zmx.Process{
			leading(pid, agent, "zsh", ""), exiting(child(agent, pid, agent, "cat", "")), at(child(agent+1, pid, agent, "agent", "")),
		}, []int{agent + 1}},
		{"a program under a pipeline's own shell, beside the rest of it", []zmx.Process{
			leading(pid, inner, "zsh", ""), child(inner, pid, inner, "zsh", ""), at(child(agent, inner, inner, "agent", "")),
			child(agent+2, agent, inner, "bun", ""), at(child(agent+1, pid, inner, "tee", "")),
		}, []int{agent, agent + 1}},
		{"a script's agent and the helper it began beside it, the script itself being a shell", []zmx.Process{
			leading(pid, inner, "zsh", ""), child(inner, pid, inner, "sh", ""), at(child(agent, inner, inner, "node", "")), at(child(agent+1, inner, inner, "agent", "")),
		}, []int{agent, agent + 1}},
		{"none of one suspended whole", []zmx.Process{leading(pid, pid, "zsh", ""), child(agent, pid, agent, "agent", ""), child(agent+1, pid, agent, "tee", "")}, nil},
		{"no other shell in the foreground, as a prompt's own helper is", []zmx.Process{leading(pid, pid, "zsh", ""), child(inner, pid, pid, "zsh", ""), child(agent, pid, pid, "zsh", "")}, nil},
		{"no program exiting", []zmx.Process{exiting(leading(pid, pid, "agent", ""))}, nil},
		{"no process gone", nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := newBackend(t, "/tmp/zx-foreground")
			zmx.FakeProcesses(b, tt.procs, nil)

			want := map[string][]backend.Process{}
			for _, pid := range tt.want {
				want["work"] = append(want["work"], backend.Process{PID: pid, Started: started})
			}
			if got, err := b.Foreground([]backend.Session{{Name: "work", PID: pid}, {Name: "silent"}}); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("Foreground = %+v, %v; want %+v", got, err, want)
			}
		})
	}

	t.Run("it fails with the processes' listing", func(t *testing.T) {
		b, listing := newBackend(t, "/tmp/zx-foreground"), errors.New("sysctl failed")
		zmx.FakeProcesses(b, nil, listing)
		if got, err := b.Foreground([]backend.Session{{Name: "work", PID: pid}}); !errors.Is(err, listing) || got != nil {
			t.Errorf("Foreground = %v, %v; want the listing's failure", got, err)
		}
	})
}

func TestFindWork_WhatHasTheTerminal(t *testing.T) {
	const pid, inner, agent = 100, 101, 102
	began := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	// run is p exec'd with argv, seconds after the session.
	run := func(p zmx.Process, seconds int, argv ...string) zmx.Process {
		p.Args.Argv, p.Started = argv, began.Add(time.Duration(seconds)*time.Second)
		return p
	}
	unread := run(leading(pid, pid, "2.1.0", ""), 0, "agent")
	unread.Err = errors.New("EINVAL")
	// named is the program name, the process pid, seconds after the session.
	named := func(name string, pid, seconds int) foreground.State {
		return foreground.State{Program: name, PID: pid, Started: began.Add(time.Duration(seconds) * time.Second)}
	}
	spaced := run(child(inner, pid, inner, "my_tool", ""), 1, "/opt/My Tools/my_tool")
	spaced.Args.Path = "/opt/My Tools/my_tool"
	unreadAfter := run(child(agent, pid, inner, "tee", ""), 2)
	unreadAfter.Err = errors.New("EINVAL")
	noArgs := leading(pid, pid, "zsh", "")
	noArgs.Err = errors.New("EINVAL")
	for _, tt := range []struct {
		name  string
		procs []zmx.Process
		// left is that the session is left out.
		left bool
		want foreground.State
	}{
		{name: "a program by its argv, not the kernel's name for it", want: named("agent", inner, 1), procs: []zmx.Process{
			leading(pid, inner, "zsh", ""), run(child(inner, pid, inner, "2.1.0", ""), 1, "/opt/bin/agent", "--key", "hunter2"),
		}},
		{name: "one that wrote its whole command over argv[0]", want: named("npm", inner, 1), procs: []zmx.Process{
			leading(pid, inner, "zsh", ""), run(child(inner, pid, inner, "node", ""), 1, "npm run dev --token=hunter2", ""),
		}},
		{name: "a login shell at its prompt", want: foreground.AtPrompt(), procs: []zmx.Process{run(leading(pid, pid, "zsh", ""), 0, "-zsh")}},
		{name: "the first of a pipeline, whatever its pid", want: named("make", agent, 1), procs: []zmx.Process{
			leading(pid, agent, "zsh", ""), run(child(inner, pid, agent, "tee", ""), 2, "tee", "log"), run(child(agent, pid, agent, "make", ""), 1, "make"),
		}},
		{name: "a script by its file, not the command it runs", want: named("deploy.sh", inner, 1), procs: []zmx.Process{
			leading(pid, inner, "zsh", ""), run(child(inner, pid, inner, "bash", ""), 1, "/bin/bash", "./deploy.sh", "hunter2"), run(child(agent, inner, inner, "vim", ""), 2, "vim"),
		}},
		{name: "a script between its commands, or at a read", want: named("deploy.sh", inner, 1), procs: []zmx.Process{
			leading(pid, inner, "zsh", ""), run(child(inner, pid, inner, "bash", ""), 1, "/bin/bash", "./deploy.sh"),
		}},
		{name: "a script with jobs of its own, one of them there", want: named("deploy.sh", inner, 1), procs: []zmx.Process{
			leading(pid, agent, "zsh", ""), run(child(inner, pid, inner, "bash", ""), 1, "bash", "-m", "deploy.sh"), run(child(agent, inner, agent, "vim", ""), 2, "vim"),
		}},
		{name: "the first of a script and what its output is piped to", want: named("deploy.sh", inner, 1), procs: []zmx.Process{
			leading(pid, inner, "zsh", ""), run(child(inner, pid, inner, "bash", ""), 1, "bash", "deploy.sh"), run(child(agent, inner, inner, "vim", ""), 2, "vim"),
			run(child(agent+1, pid, inner, "tee", ""), 3, "tee"),
		}},
		{name: "a script at a command of a shell's own, whatever it is piped to", want: named("deploy.sh", inner, 1), procs: []zmx.Process{
			leading(pid, inner, "zsh", ""), run(child(inner, pid, inner, "bash", ""), 1, "bash", "deploy.sh"), run(child(agent, inner, inner, "bash", ""), 2, "sh", "-c", "read answer"),
			run(child(agent+1, pid, inner, "tee", ""), 3, "tee"),
		}},
		{name: "the first of a pipeline, the rest of which can't be read", want: named("make", inner, 1), procs: []zmx.Process{
			leading(pid, inner, "zsh", ""), run(child(inner, pid, inner, "make", ""), 1, "make"), unreadAfter,
		}},
		{name: "the program under a shell given a command", want: named("agent", inner, 1), procs: []zmx.Process{
			run(leading(pid, pid, "bash", ""), 0, "sh", "-c", "agent --key hunter2; exec zsh"), run(child(inner, pid, pid, "agent", ""), 1, "agent"),
		}},
		{name: "a shell given a command, with nothing under it", want: named("sh", pid, 0), procs: []zmx.Process{
			run(leading(pid, pid, "bash", ""), 0, "/bin/sh", "-c", "read answer"),
		}},
		{name: "left out as the program under one ends, its shell yet to go on", left: true, procs: []zmx.Process{
			run(leading(pid, pid, "bash", ""), 0, "sh", "-c", "agent; exec zsh"), exiting(child(inner, pid, pid, "agent", "")),
		}},
		{name: "nothing of another user's program under one", procs: []zmx.Process{run(leading(pid, inner, "bash", ""), 0, "sh", "-c", "sudo top")}},
		{name: "a program beside a shell given a command, whichever began first", want: named("tee", agent, 2), procs: []zmx.Process{
			leading(pid, inner, "zsh", ""), run(child(inner, pid, inner, "bash", ""), 1, "sh", "-c", "read answer"), run(child(agent, pid, inner, "tee", ""), 2, "tee"),
		}},
		{name: "a shell started in the session, at its prompt", want: foreground.AtPrompt(), procs: []zmx.Process{
			leading(pid, inner, "zsh", ""), run(child(inner, pid, inner, "bash", ""), 1, "bash", "-i"),
		}},
		{name: "a shell at its prompt under one given a command", want: foreground.AtPrompt(), procs: []zmx.Process{
			run(leading(pid, inner, "bash", ""), 0, "sh", "-c", "zsh; echo left"), run(child(inner, pid, inner, "zsh", ""), 1, "zsh"),
		}},
		{name: "a program in a shell started in the session", want: named("vim", agent, 2), procs: []zmx.Process{
			leading(pid, agent, "zsh", ""), run(child(inner, pid, inner, "bash", ""), 1, "bash"), run(child(agent, inner, agent, "vim", ""), 2, "vim"),
		}},
		{name: "a program at a path with a space in it", want: named("my_tool", inner, 1), procs: []zmx.Process{
			leading(pid, inner, "zsh", ""), spaced,
		}},
		{name: "a program, not the one it runs", want: named("npm", pid, 0), procs: []zmx.Process{
			run(leading(pid, pid, "node", ""), 0, "npm"), run(child(inner, pid, pid, "node", ""), 1, "vite"),
		}},
		{name: "the shell a program is suspended under", want: foreground.AtPrompt(), procs: []zmx.Process{
			leading(pid, pid, "zsh", ""), run(child(agent, pid, agent, "vim", ""), 1, "vim"),
		}},
		{name: "nothing of an empty argv", procs: []zmx.Process{run(leading(pid, pid, "agent", ""), 0)}},
		{name: "nothing of Portal's own helper", procs: []zmx.Process{
			leading(pid, pid, "sh", ""), run(child(inner, pid, pid, "portal", ""), 1, "/opt/homebrew/bin/portal", "state", "hydrate"),
		}},
		{name: "nothing of another user's program, which isn't listed, not a shell at its prompt", procs: []zmx.Process{leading(pid, inner, "zsh", "")}},
		{name: "left out as a job ends, its shell yet to take the terminal back", left: true, procs: []zmx.Process{
			leading(pid, inner, "zsh", ""), exiting(child(inner, pid, inner, "vim", "")),
		}},
		{name: "a shell given a command, beside one at its prompt", want: named("sh", agent, 2), procs: []zmx.Process{
			leading(pid, inner, "zsh", ""), run(child(inner, pid, inner, "zsh", ""), 1, "-zsh"), run(child(agent, pid, inner, "bash", ""), 2, "sh", "-c", "read answer"),
		}},
		{name: "left out as the session's own process ends, another group in its foreground", left: true, procs: []zmx.Process{
			exiting(leading(pid, inner, "zsh", "")), run(child(inner, pid, inner, "vim", ""), 1, "vim"),
		}},
		{name: "left out as the session's own process ends", left: true, procs: []zmx.Process{exiting(leading(pid, pid, "zsh", ""))}},
		{name: "left out once that has gone", left: true},
		{name: "left out while the program's arguments can't be read", left: true, procs: []zmx.Process{unread}},
		{name: "left out while a shell's can't be read", left: true, procs: []zmx.Process{noArgs}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := newBackend(t, "/tmp/zx-foreground")
			zmx.FakeProcesses(b, tt.procs, nil)
			want := map[string]foreground.State{"work": tt.want}
			if tt.left {
				want = map[string]foreground.State{}
			}

			got, err := b.FindWork(t.Context(), []backend.Work{{Session: backend.Session{Name: "work", PID: pid}}, {Session: backend.Session{Name: "silent"}}})

			if err != nil || !maps.Equal(got.Foregrounds, want) {
				t.Errorf("FindWork found %+v, %v with the terminal; want %+v", got.Foregrounds, err, want)
			}
			agree(t, b, tt.procs)
		})
	}
}

// A login shell still starting has helpers of its own there.
func TestFindWork_LeavesOutWhatASessionJustMadeRuns(t *testing.T) {
	b, made := newBackend(t, "/tmp/zx-foreground"), time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	helper := child(101, 100, 101, "path_helper", "")
	helper.Args.Argv = []string{"/usr/libexec/path_helper", "-s"}
	zmx.FakeProcesses(b, []zmx.Process{leading(100, 101, "zsh", ""), helper}, nil)
	for age, want := range map[time.Duration]int{time.Second: 0, time.Minute: 1} {
		zmx.FakeNow(b, made.Add(age))
		got, err := b.FindWork(t.Context(), []backend.Work{{Session: backend.Session{Name: "work", PID: 100, Created: made}}})
		if err != nil || len(got.Foregrounds) != want {
			t.Errorf("FindWork %s on found %+v, %v; want %d with the terminal", age, got, err, want)
		}
	}
}
