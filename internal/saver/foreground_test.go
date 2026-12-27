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
	npm, none, prompt := foreground.State{Program: "npm"}, foreground.State{}, foreground.AtPrompt()
	// finds polls once with has at web's terminal.
	finds := func(w *world, has foreground.State) {
		w.fake.SetHasTerminal("web", has)
		w.after(5 * time.Second)
	}
	// running is a session npm was found in.
	running := func(t *testing.T) *world {
		w := newWorld(t)
		w.live("web", 1)
		finds(w, npm)
		return w
	}

	t.Run("each look's at once", func(t *testing.T) {
		w := newWorld(t)
		w.live("web", 1)
		w.poll()
		w.assertForeground("web", none)
		for _, has := range []foreground.State{prompt, none, npm, {Program: "agent"}, none, npm, prompt} {
			finds(w, has)
			w.assertForeground("web", has)
		}
	})

	t.Run("one that can't be read leaves the one recorded", func(t *testing.T) {
		w := running(t)
		w.fake.Fail(backendtest.OpFindWork, errors.New("sysctl refused"))
		finds(w, prompt)
		w.assertForeground("web", npm)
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
		w.assertForeground("web", npm)
	})

	t.Run("a program started where one was left, its command still stored", func(t *testing.T) {
		p := newPrograms(t, "web")
		finds(p.world, foreground.State{Program: "agent"})
		p.end("web")
		finds(p.world, npm)
		p.assertCommands("web")
		p.assertForeground("web", npm)
	})

	t.Run("whatever becomes of the resume commands", func(t *testing.T) {
		p := newPrograms(t, "web")
		if err := os.Chmod(p.path, 0); err != nil {
			t.Fatal(err)
		}
		finds(p.world, npm)
		p.assertForeground("web", npm)
	})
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
	was := finds(at(101))
	for pid := 102; pid < 110; pid++ {
		if finds(at(pid)) != was {
			t.Fatalf("the index was written for process %d", pid)
		}
	}
	w.assertForeground("web", at(101))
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
	const typed, wrapped = "a program left in a shell typed inside the session", "a program left in a shell the session was made to run, under its wrapper"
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
			argv[own] = proctable.Args{Argv: []string{"sh", "-c", "trap : INT; zsh -l; exec zsh -l"}}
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
