package saver_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/sessionindex"
)

func (w *world) assertForeground(name string, want foreground.State) {
	w.t.Helper()
	if e, _ := w.entry(name); e.Foreground.State != want {
		w.t.Errorf("%s's foreground = %+v, want %+v", name, e.Foreground, want)
	}
}

func TestPoll_RecordsWhatHasASessionsTerminal(t *testing.T) {
	agent, npm, vim := foreground.State{Program: "agent"}, foreground.State{Program: "npm"}, foreground.State{Program: "vim"}

	t.Run("at once, but for a prompt where a program is recorded", func(t *testing.T) {
		w := newWorld(t)
		w.live("web", 1)
		w.poll()
		w.assertForeground("web", foreground.State{})
		for _, has := range []foreground.State{foreground.AtPrompt(), npm, vim, {}, foreground.AtPrompt(), {}, npm} {
			w.fake.SetHasTerminal("web", has)
			w.after(5 * time.Second)
			w.assertForeground("web", has)
		}
	})

	t.Run("an entry an older version saved, once it is looked at", func(t *testing.T) {
		w := newWorld(t)
		w.seed(entryOf(w.live("web", 1)))
		w.fake.SetHasTerminal("web", npm)
		w.poll()
		w.assertForeground("web", npm)
	})

	t.Run("one that can't be read leaves the one recorded", func(t *testing.T) {
		w := newWorld(t)
		w.live("web", 1)
		w.fake.SetHasTerminal("web", npm)
		w.poll()
		w.fake.SetHasTerminal("web", foreground.AtPrompt())
		w.fake.Fail(backendtest.OpFindWork, errors.New("sysctl refused"))
		w.after(5 * time.Second)
		w.assertForeground("web", npm)
	})

	// The flush follows, then the session's own end, and a saver that finds it asleep.
	t.Run("a shutdown, which ends the program first, leaves the program", func(t *testing.T) {
		p := newPrograms(t, "api")
		p.fake.SetHasTerminal("api", agent)
		p.after(5 * time.Second)

		p.end("api")
		p.fake.SetHasTerminal("api", foreground.AtPrompt())
		p.after(5 * time.Second)
		p.flush(t.Context())
		p.assertForeground("api", agent)

		p.fake.Remove("api")
		p.update(func(idx *sessionindex.Index) { idx.Owe("api", p.clock.now()) })
		p.restart()
		p.after(5 * time.Second)
		p.assertForeground("api", agent)
	})

	t.Run("a poll cut short by the shutdown leaves it too", func(t *testing.T) {
		w := newWorld(t)
		w.live("web", 1)
		w.fake.SetHasTerminal("web", npm)
		w.fake.SetHistory("web", []byte("before"))
		w.poll()
		w.fake.SetHistory("web", []byte("after"))
		w.clock.at = w.clock.at.Add(time.Hour)
		ctx, cancel := context.WithCancel(t.Context())
		w.race.afterHistory = func(string) { cancel() }
		w.fake.SetHasTerminal("web", foreground.AtPrompt())
		if _, err := w.saver.Poll(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("Poll = %v, want it cut short", err)
		}
		w.assertForeground("web", npm)
	})

	t.Run("a prompt, once every poll has found it there for as long as a drop waits", func(t *testing.T) {
		w := newWorld(t)
		w.live("web", 1)
		w.fake.SetHasTerminal("web", npm)
		w.poll()
		w.fake.SetHasTerminal("web", foreground.AtPrompt())
		w.pollFor(dropWait)
		w.assertForeground("web", npm)
		w.after(5 * time.Second)
		w.assertForeground("web", foreground.AtPrompt())
	})

	for name, between := range map[string]func(w *world){
		"found a program there": func(w *world) {
			w.fake.SetHasTerminal("web", npm)
			w.after(5 * time.Second)
		},
		"couldn't read it": func(w *world) {
			w.fake.Fail(backendtest.OpFindWork, errors.New("sysctl refused"))
			w.after(5 * time.Second)
			w.fake.Fail(backendtest.OpFindWork, nil)
		},
		"was another saver's": func(w *world) { w.restart() },
	} {
		t.Run("a prompt, waited for afresh where a poll between "+name, func(t *testing.T) {
			w := newWorld(t)
			w.live("web", 1)
			w.fake.SetHasTerminal("web", npm)
			w.poll()
			w.fake.SetHasTerminal("web", foreground.AtPrompt())
			w.pollFor(dropWait)
			between(w)
			w.fake.SetHasTerminal("web", foreground.AtPrompt())
			w.pollFor(dropWait)
			w.assertForeground("web", npm)
			w.after(5 * time.Second)
			w.assertForeground("web", foreground.AtPrompt())
		})
	}

	t.Run("a program started where one was left, its command still stored", func(t *testing.T) {
		p := newPrograms(t, "api")
		p.fake.SetHasTerminal("api", agent)
		p.after(5 * time.Second)
		p.end("api")
		p.fake.SetHasTerminal("api", npm)
		p.after(5 * time.Second)
		p.assertCommands("api")
		p.assertForeground("api", npm)
	})

	t.Run("whatever becomes of the resume commands", func(t *testing.T) {
		p := newPrograms(t, "api")
		if err := os.Chmod(p.path, 0); err != nil {
			t.Fatal(err)
		}
		p.fake.SetHasTerminal("api", npm)
		p.after(5 * time.Second)
		p.assertForeground("api", npm)
	})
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
	// run beside the session's own shell, and what a poll finds of it.
	type moment struct {
		group  int
		run    []int
		found  foreground.State
		reads  agents.Mark
		called string
	}
	left := moment{group: own, found: foreground.AtPrompt(), reads: agents.Shell}
	for name, moments := range map[string][]moment{
		"a script, one command after another": {
			{inner, []int{inner, first}, at(inner), agents.Unheard, "deploy.sh"},
			{inner, []int{inner}, at(inner), agents.Unheard, "deploy.sh"},
			{inner, []int{inner, second}, at(inner), agents.Unheard, "deploy.sh"},
			left,
		},
		"a script at a read": {
			{inner, []int{inner}, at(inner), agents.Unheard, "deploy.sh"},
			{inner, []int{inner}, at(inner), agents.Unheard, "deploy.sh"},
			left,
		},
		"a loop typed at the prompt": {
			{first, []int{first}, at(first), agents.Unheard, "sleep"},
			{second, []int{second}, at(second), agents.Unheard, "sleep"},
			{first, []int{first}, at(first), agents.Unheard, "sleep"},
			left,
		},
	} {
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
						return map[int]proctable.Args{own: {Argv: []string{"-zsh"}}, inner: {Argv: []string{"bash", "./deploy.sh"}}}[pid], nil
					},
				}
				sessions, err := judge.Read()
				if err != nil {
					t.Fatal(err)
				}
				e, _ := w.entry("web")
				return sessions.Shows(e.Name, e.CreatedAt, own, e.Foreground.State)
			}
			for i, m := range moments {
				if i > 0 {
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
				if m.group == own || m.group == inner {
					continue
				}
				// Caught between a loop's commands, a poll finds its shell there.
				w.fake.SetHasTerminal("web", foreground.AtPrompt())
				w.after(5 * time.Second)
				if got := reads(m); got.Mark != m.reads || got.Program != m.called {
					t.Errorf("at moment %d, after a poll between commands, the row reads %+v, want %v %q", i, got, m.reads, m.called)
				}
			}
		})
	}
}

// started is when the stand-in process pid started.
func started(pid int) time.Time {
	return time.Date(2026, 12, 26, 9, 0, pid, 0, time.UTC)
}
