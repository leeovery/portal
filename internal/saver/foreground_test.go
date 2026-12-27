package saver_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/programstatus"
	"github.com/leeovery/portal/internal/sessionindex"
)

// assertForeground holds what name's entry says of a live session, by the last
// look, and once it has ended, by what had settled.
func (w *world) assertForeground(name string, last, settled foreground.State) {
	w.t.Helper()
	if e, _ := w.entry(name); e.Foreground.State != last || e.Foreground.Settled != settled {
		w.t.Errorf("%s's foreground = %+v, want %+v found last and %+v settled", name, e.Foreground, last, settled)
	}
}

func TestPoll_RecordsWhatHasASessionsTerminal(t *testing.T) {
	agent, npm, git := foreground.State{Program: "agent"}, foreground.State{Program: "npm"}, foreground.State{Program: "git"}
	none, prompt := foreground.State{}, foreground.AtPrompt()
	// finds polls once with has at web's terminal.
	finds := func(w *world, has foreground.State) {
		w.fake.SetHasTerminal("web", has)
		w.after(5 * time.Second)
	}
	// running is a session npm has settled in.
	running := func(t *testing.T) *world {
		w := newWorld(t)
		w.live("web", 1)
		finds(w, npm)
		finds(w, npm)
		return w
	}

	t.Run("the last look at once, and what two looks running find settled", func(t *testing.T) {
		w := newWorld(t)
		w.live("web", 1)
		w.poll()
		w.assertForeground("web", none, none)
		for _, look := range []struct{ has, settled foreground.State }{
			{prompt, prompt}, {none, none}, {prompt, prompt}, {npm, prompt}, {npm, npm}, {agent, npm}, {npm, npm}, {agent, npm}, {agent, agent}, {none, agent}, {prompt, agent},
		} {
			finds(w, look.has)
			w.assertForeground("web", look.has, look.settled)
		}
	})

	t.Run("an entry an older version saved, once it is looked at", func(t *testing.T) {
		w := newWorld(t)
		w.seed(entryOf(w.live("web", 1)))
		w.fake.SetHasTerminal("web", npm)
		w.poll()
		w.assertForeground("web", npm, none)
	})

	t.Run("one that can't be read leaves the one recorded", func(t *testing.T) {
		w := running(t)
		w.fake.Fail(backendtest.OpFindWork, errors.New("sysctl refused"))
		finds(w, prompt)
		w.assertForeground("web", npm, npm)
	})

	// The flush follows, then the session's own end, and a saver that finds it asleep.
	t.Run("a shutdown, which ends the program first, leaves the program settled", func(t *testing.T) {
		w := running(t)
		finds(w, prompt)
		finds(w, git)
		finds(w, prompt)
		w.flush(t.Context())
		w.assertForeground("web", prompt, npm)

		w.fake.Remove("web")
		w.update(func(idx *sessionindex.Index) { idx.Owe("web", w.clock.now()) })
		w.restart()
		w.after(5 * time.Second)
		w.assertForeground("web", prompt, npm)
	})

	t.Run("a helper two looks found, with a prompt between them, settles no more than one found once", func(t *testing.T) {
		w := running(t)
		for _, has := range []foreground.State{prompt, git, prompt, git} {
			w.fake.SetHasTerminal("web", has)
			w.after(5 * time.Second)
		}
		w.assertForeground("web", git, npm)
	})

	t.Run("a poll cut short by the shutdown leaves it too", func(t *testing.T) {
		w := running(t)
		w.fake.SetHistory("web", []byte("after"))
		w.clock.at = w.clock.at.Add(time.Hour)
		ctx, cancel := context.WithCancel(t.Context())
		w.race.afterHistory = func(string) { cancel() }
		w.fake.SetHasTerminal("web", prompt)
		if _, err := w.saver.Poll(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("Poll = %v, want it cut short", err)
		}
		w.assertForeground("web", npm, npm)
	})

	t.Run("a prompt settled once the program there has been missing for as long as a drop waits", func(t *testing.T) {
		w := running(t)
		w.fake.SetHasTerminal("web", prompt)
		w.pollFor(dropWait)
		w.assertForeground("web", prompt, npm)
		w.after(5 * time.Second)
		w.assertForeground("web", prompt, prompt)
	})

	t.Run("so too with helpers found there now and then", func(t *testing.T) {
		w := running(t)
		for range int(dropWait/(5*time.Second)) / 2 {
			finds(w, prompt)
			finds(w, git)
		}
		w.assertForeground("web", git, npm)
		finds(w, prompt)
		w.assertForeground("web", prompt, prompt)
	})

	t.Run("a helper found there as it gives way, for no longer than that", func(t *testing.T) {
		w := running(t)
		w.fake.SetHasTerminal("web", prompt)
		w.pollFor(dropWait)
		finds(w, git)
		w.assertForeground("web", git, git)
		finds(w, prompt)
		w.assertForeground("web", prompt, prompt)
	})

	t.Run("a program there again, by its name, missing no more", func(t *testing.T) {
		w := running(t)
		w.fake.SetHasTerminal("web", prompt)
		w.pollFor(dropWait / 2)
		finds(w, npm)
		w.fake.SetHasTerminal("web", prompt)
		w.pollFor(dropWait)
		w.assertForeground("web", prompt, npm)
	})

	t.Run("a program is found the moment it takes another's place", func(t *testing.T) {
		w := running(t)
		finds(w, prompt)
		finds(w, agent)
		w.assertForeground("web", agent, npm)
	})

	for name, between := range map[string]func(w *world){
		"couldn't read it": func(w *world) {
			w.fake.Fail(backendtest.OpFindWork, errors.New("sysctl refused"))
			w.after(5 * time.Second)
			w.fake.Fail(backendtest.OpFindWork, nil)
		},
		"was another saver's": func(w *world) { w.restart() },
	} {
		t.Run("a prompt, waited for afresh where a poll between "+name, func(t *testing.T) {
			w := running(t)
			w.fake.SetHasTerminal("web", prompt)
			w.pollFor(dropWait)
			between(w)
			w.fake.SetHasTerminal("web", prompt)
			w.pollFor(dropWait)
			w.assertForeground("web", prompt, npm)
			w.after(5 * time.Second)
			w.assertForeground("web", prompt, prompt)
		})
	}

	t.Run("a program started where one was left, its command still stored", func(t *testing.T) {
		p := newPrograms(t, "web")
		finds(p.world, agent)
		p.end("web")
		finds(p.world, npm)
		finds(p.world, npm)
		p.assertCommands("web")
		p.assertForeground("web", npm, npm)
	})

	t.Run("whatever becomes of the resume commands", func(t *testing.T) {
		p := newPrograms(t, "web")
		if err := os.Chmod(p.path, 0); err != nil {
			t.Fatal(err)
		}
		finds(p.world, npm)
		p.assertForeground("web", npm, none)
	})
}

// A script starts before the agent it runs, so a stop finds the agent's word
// standing, and a program opened since it left takes its place.
func TestPoll_AnAgentsWordStandsBesideItsScript(t *testing.T) {
	script := foreground.State{Program: "work.sh", PID: 101, Started: started(101)}
	vim := foreground.State{Program: "vim", PID: 103, Started: started(103)}
	w := newWorld(t)
	live := w.live("web", 1)
	heard := agents.Record{Created: live.Created, PID: live.PID, Program: backend.Process{PID: 102, Started: started(102)}}
	heard.Said.Apply(programstatus.Report{State: programstatus.Blocked}, started(102).Add(time.Millisecond))
	if err := agents.Write(w.dir, agents.Records{"web": heard}); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		has  foreground.State
		want agents.Mark
	}{{script, agents.Asking}, {vim, agents.Unheard}} {
		w.fake.SetHasTerminal("web", tt.has)
		w.after(5 * time.Second)
		w.after(5 * time.Second)
		sessions, err := agents.In(w.dir).Read()
		if err != nil {
			t.Fatal(err)
		}
		e, _ := w.entry("web")
		if got := sessions.Showed(e.Name, e.CreatedAt, e.PID, e.Foreground.Settled).Mark; got != tt.want {
			t.Errorf("with %s there it showed as %v, want %v", tt.has.Program, got, tt.want)
		}
	}
}

// A loop's command is a new process at every look, and written each time would
// have every open list read again.
func TestPoll_WritesNothingForALoopsNextCommand(t *testing.T) {
	w := newWorld(t)
	w.live("web", 1)
	at := func(pid int) foreground.State {
		return foreground.State{Program: "sleep", PID: pid, Started: started(pid)}
	}
	finds := func(has foreground.State) string {
		t.Helper()
		w.fake.SetHasTerminal("web", has)
		w.after(5 * time.Second)
		data, err := os.ReadFile(sessionindex.Path(w.dir))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	finds(at(101))
	was := finds(at(101))
	for pid := 102; pid < 110; pid++ {
		if finds(at(pid)) != was {
			t.Fatalf("the index was written for process %d", pid)
		}
	}
	w.assertForeground("web", at(101), at(101))
}

// A row reads what a poll recorded, a second after a poll and the next: what a
// script or a loop runs comes and goes between, and its session is at no prompt
// until it ends.
func TestARowKeepsItsPlaceAsCommandsComeAndGo(t *testing.T) {
	const own, inner, first, second = 100, 101, 102, 103
	at := func(pid int) foreground.State {
		return foreground.State{Program: map[int]string{inner: "deploy.sh", first: "sleep", second: "sleep"}[pid], PID: pid, Started: started(pid)}
	}
	// A moment is what is there: the group with the terminal, the processes that
	// run beside the session's own, and what a poll finds of it. late is that a row
	// has the moment before until that poll.
	type moment struct {
		group  int
		run    []int
		found  foreground.State
		reads  agents.Mark
		called string
		late   bool
	}
	left := moment{group: own, found: foreground.AtPrompt(), reads: agents.Shell}
	// nested is a shell under the session's own, at its prompt.
	nested := moment{inner, []int{inner}, foreground.AtPrompt(), agents.Shell, "", true}
	const typed, wrapped = "a program left in a shell typed inside the session", "a program left in a session 1.1.5 made, under its wrapper"
	for name, moments := range map[string][]moment{
		"a script, one command after another": {
			{inner, []int{inner, first}, at(inner), agents.Unheard, "deploy.sh", false},
			{inner, []int{inner}, at(inner), agents.Unheard, "deploy.sh", false},
			{inner, []int{inner, second}, at(inner), agents.Unheard, "deploy.sh", false},
			left,
		},
		"a script at a read": {
			{inner, []int{inner}, at(inner), agents.Unheard, "deploy.sh", false},
			{inner, []int{inner}, at(inner), agents.Unheard, "deploy.sh", false},
			left,
		},
		"a loop typed at the prompt": {
			{first, []int{first}, at(first), agents.Unheard, "sleep", false},
			{second, []int{second}, at(second), agents.Unheard, "sleep", false},
			{first, []int{first}, at(first), agents.Unheard, "sleep", false},
			left,
		},
		typed:   {{first, []int{inner, first}, at(first), agents.Unheard, "sleep", false}, nested},
		wrapped: {{first, []int{inner, first}, at(first), agents.Unheard, "sleep", false}, nested},
	} {
		argv := map[int]proctable.Args{own: {Argv: []string{"-zsh"}}, inner: {Argv: []string{"bash", "./deploy.sh"}}}
		switch name {
		case typed:
			argv[inner] = proctable.Args{Argv: []string{"bash"}}
		case wrapped:
			argv[own] = proctable.Args{Argv: []string{"sh", "-c", "trap : INT; agent; exec zsh -l"}}
			argv[inner] = proctable.Args{Argv: []string{"zsh", "-l"}}
		}
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.live("web", 1)
			reads := func(m moment) agents.Doing {
				t.Helper()
				judge := agents.In(w.dir)
				judge.Processes = agents.Processes{
					Read: func(pid int) (proctable.Process, error) {
						p := proctable.Process{PID: pid, Group: pid, Started: started(pid), Terminal: true, ForegroundGroup: m.group, Command: "sleep"}
						switch {
						case pid == own:
							p.Command = "zsh"
						case !slices.Contains(m.run, pid):
							return proctable.Process{}, proctable.ErrGone
						case pid == inner:
							p.Command = "bash"
						}
						return p, nil
					},
					ReadArgs: func(pid int) (proctable.Args, error) {
						return argv[pid], nil
					},
					ReadsTerminal: func(int) (bool, error) { return true, nil },
				}
				sessions, err := judge.Read()
				if err != nil {
					t.Fatal(err)
				}
				e, _ := w.entry("web")
				return sessions.Shows(e.Name, e.CreatedAt, own, e.Foreground.State)
			}
			for i, m := range moments {
				if i > 0 && !m.late {
					// Before the next poll, by what the last found.
					if got := reads(m); got.Mark != m.reads || got.Program != m.called {
						t.Errorf("at moment %d, before its poll, the row reads %+v, want %v %q", i, got, m.reads, m.called)
					}
				}
				w.fake.SetHasTerminal("web", m.found)
				w.after(5 * time.Second)
				if got := reads(m); got.Mark != m.reads || got.Program != m.called {
					t.Errorf("at moment %d the row reads %+v, want %v %q", i, got, m.reads, m.called)
				}
			}
		})
	}
}

// started is when the stand-in process pid started.
func started(pid int) time.Time {
	return time.Date(2026, 12, 26, 9, 0, pid, 0, time.UTC)
}
