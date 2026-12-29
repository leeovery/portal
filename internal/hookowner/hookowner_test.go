package hookowner_test

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/hookowner"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/hookstest"
	"github.com/leeovery/portal/internal/proctable"
)

// The processes of the table: the session's own shell, and, in the order they
// come and go, what runs under it.
const (
	daemon  = 90
	shell   = 100
	wrapper = 110
	agent   = 120
	manager = 130
	script  = 131
	hook    = 140
	nested  = 150
	again   = 160
)

// created is when the session was, to the whole second as zmx reports it.
var created = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)

// began is when pid started, but where a test says otherwise: later the higher
// it is, to a microsecond past the session's creation.
func began(pid int) time.Time {
	return created.Add(time.Duration(pid)*time.Second + 123456*time.Microsecond)
}

// table is a process table of the test's own.
type table struct {
	procs  map[int]proctable.Process
	unread map[int]error
}

// chain is a table of the session's daemon and shell, and under them each of
// commands, the first the shell's child and each the child of the one before,
// by pid.
func chain(commands ...proctable.Process) *table {
	tb := &table{procs: map[int]proctable.Process{}, unread: map[int]error{}}
	tb.start(proctable.Process{PID: daemon, PPID: 1, Command: "zmx"})
	tb.start(proctable.Process{PID: shell, PPID: daemon, Command: "zsh"})
	parent := shell
	for _, p := range commands {
		p.PPID = parent
		tb.start(p)
		parent = p.PID
	}
	return tb
}

func running(pid int, command string) proctable.Process {
	return proctable.Process{PID: pid, Command: command}
}

func (tb *table) start(p proctable.Process) {
	if p.Started.IsZero() {
		p.Started = began(p.PID)
	}
	tb.procs[p.PID] = p
}

func (tb *table) end(pids ...int) {
	for _, pid := range pids {
		delete(tb.procs, pid)
	}
}

func (tb *table) judge() hookowner.Judge {
	return hookowner.Judge{Read: func(pid int) (proctable.Process, error) {
		if err := tb.unread[pid]; err != nil {
			return proctable.Process{}, err
		}
		p, ok := tb.procs[pid]
		if !ok {
			return proctable.Process{}, fmt.Errorf("read process %d: %w", pid, proctable.ErrGone)
		}
		return p, nil
	}}
}

// lineage is that of the hook running now.
func (tb *table) lineage(t *testing.T) hookowner.Lineage {
	t.Helper()
	l, err := tb.judge().Lineage(hook, shell)
	if err != nil {
		t.Fatalf("Lineage = %v", err)
	}
	return l
}

func TestLineage(t *testing.T) {
	for _, tt := range []struct {
		name string
		tb   *table
		want []int
	}{
		{"an agent whose hook runs in a shell", chain(running(agent, "agent"), running(script, "sh"), running(hook, "portal")), []int{agent}},
		{"an agent under a wrapper", chain(running(wrapper, "npx"), running(agent, "agent"), running(script, "sh"), running(hook, "portal")), []int{agent, wrapper}},
		{"an agent whose hooks a program runs", chain(running(agent, "agent"), running(manager, "python3"), running(hook, "portal")), []int{manager, agent}},
		{"an agent in Portal's own shell wrappers", chain(running(wrapper, "bash"), running(agent, "agent"), running(hook, "portal")), []int{agent}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := tt.tb.lineage(t)

			var got []int
			for _, p := range l {
				got = append(got, p.PID)
				if !p.Started.Equal(began(p.PID)) {
					t.Errorf("process %d started at %s, want %s", p.PID, p.Started, began(p.PID))
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Lineage = %v, want %v", got, tt.want)
			}
			o := l.Owner()
			if o.Nearest.PID != tt.want[0] || o.Outermost.PID != tt.want[len(tt.want)-1] {
				t.Errorf("Owner = %+v, want the ends of %v", o, tt.want)
			}
		})
	}

	t.Run("a session whose own process is the agent", func(t *testing.T) {
		tb := chain(running(hook, "portal"))
		tb.start(proctable.Process{PID: shell, PPID: daemon, Command: "agent"})

		if l := tb.lineage(t); len(l) != 1 || l[0].PID != shell {
			t.Errorf("Lineage = %+v, want the session's own process", l)
		}
	})
}

func TestLineageRefusesAHookItCannotPlace(t *testing.T) {
	for _, tt := range []struct {
		name  string
		stage func() *table
		want  error
	}{
		{"with only shells above it, run by hand", func() *table {
			return chain(running(script, "sh"), running(hook, "portal"))
		}, hookowner.ErrNoProgram},
		{"under another session, its environment naming this one", func() *table {
			tb := chain()
			tb.start(proctable.Process{PID: 200, PPID: daemon, Command: "zsh"})
			tb.start(proctable.Process{PID: agent, PPID: 200, Command: "agent"})
			tb.start(proctable.Process{PID: hook, PPID: agent, Command: "portal"})
			return tb
		}, hookowner.ErrOutsideSession},
		{"whose parent has gone", func() *table {
			tb := chain(running(agent, "agent"), running(hook, "portal"))
			tb.end(agent)
			return tb
		}, hookowner.ErrOutsideSession},
		{"left to launchd", func() *table {
			tb := chain(running(agent, "agent"))
			tb.start(proctable.Process{PID: hook, PPID: 1, Command: "portal"})
			return tb
		}, hookowner.ErrOutsideSession},
		{"under processes that go round", func() *table {
			tb := chain(running(agent, "agent"), running(hook, "portal"))
			tb.start(proctable.Process{PID: agent, PPID: hook, Command: "agent"})
			return tb
		}, hookowner.ErrOutsideSession},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if l, err := tt.stage().judge().Lineage(hook, shell); !errors.Is(err, tt.want) {
				t.Errorf("Lineage = %+v, %v; want %v", l, err, tt.want)
			}
		})
	}
}

// by is the registration the hook running now hands over, of command.
func (tb *table) by(t *testing.T, command string) hooks.Registration {
	t.Helper()
	return hooks.Registration{Command: command, Owner: tb.lineage(t).Owner()}
}

const (
	stored = "agent --resume 1"
	other  = "agent --resume 2"
)

// Each case stores the command of the hook run in recorded, with its owner,
// changes what runs, and asks of the hook running then.
func TestReplaceWaitsForTheRecordedProgramToEnd(t *testing.T) {
	beside := func(commands ...proctable.Process) *table {
		tb := chain(commands...)
		tb.start(proctable.Process{PID: agent, PPID: shell, Command: "agent"})
		return tb
	}
	for _, tt := range []struct {
		name          string
		recorded, now *table
		want          error
	}{
		{
			"the same program again, as after a clear",
			chain(running(agent, "agent"), running(hook, "portal")),
			chain(running(agent, "agent"), running(hook, "portal")),
			nil,
		},
		{
			"an agent the recorded one started",
			chain(running(agent, "agent"), running(hook, "portal")),
			chain(running(agent, "agent"), running(script, "zsh"), running(nested, "agent"), running(hook, "portal")),
			hookowner.ErrOwnerRunning,
		},
		{
			"an agent the recorded one started, both under a wrapper",
			chain(running(wrapper, "mise"), running(agent, "agent"), running(hook, "portal")),
			chain(running(wrapper, "mise"), running(agent, "agent"), running(nested, "npx"), running(nested+1, "agent"), running(hook, "portal")),
			hookowner.ErrOwnerRunning,
		},
		{
			"an agent beside the recorded one, suspended",
			chain(running(agent, "agent"), running(hook, "portal")),
			beside(running(again, "agent"), running(hook, "portal")),
			hookowner.ErrOwnerRunning,
		},
		{
			"the next agent, the recorded one left",
			chain(running(agent, "agent"), running(hook, "portal")),
			chain(running(again, "agent"), running(hook, "portal")),
			nil,
		},
		{
			"the next agent, deeper under an editor that ran on",
			chain(running(wrapper, "vim"), running(agent, "agent"), running(hook, "portal")),
			chain(running(wrapper, "vim"), running(again, "npx"), running(again+1, "agent"), running(hook, "portal")),
			nil,
		},
		{
			"the next agent, under a process given the pid the recorded one had",
			chain(running(agent, "agent"), running(hook, "portal")),
			chain(proctable.Process{PID: agent, Command: "vim", Started: began(again)}, running(nested, "agent"), running(hook, "portal")),
			nil,
		},
		{
			"the same program again, what runs its hooks started afresh",
			chain(running(agent, "agent"), running(manager, "python3"), running(hook, "portal")),
			chain(running(agent, "agent"), running(manager+1, "python3"), running(hook, "portal")),
			nil,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.now.judge().Replace(tt.recorded.by(t, stored), tt.now.by(t, other), created); !errors.Is(err, tt.want) {
				t.Errorf("Replace = %v, want %v", err, tt.want)
			}
		})
	}

	t.Run("one that can't be read may be running", func(t *testing.T) {
		held := chain(running(agent, "agent"), running(hook, "portal")).by(t, stored)
		now, refused := chain(running(again, "agent"), running(hook, "portal")), errors.New("sysctl refused")
		now.unread[agent] = refused
		if err := now.judge().Replace(held, now.by(t, other), created); !errors.Is(err, refused) {
			t.Errorf("Replace = %v, want the failure to read", err)
		}
	})
}

// Nothing says which program above the hook a command with no owner belongs
// to, nor one whose owner is of the session's earlier life.
func TestReplaceOfACommandThatBelongsToNoneRunning(t *testing.T) {
	alone := chain(running(again, "agent"), running(hook, "portal"))
	under := chain(running(again, "agent"), running(again+1, "zsh"), running(again+2, "agent"), running(hook, "portal"))
	byHand := hooks.Registration{Command: stored}
	earlier := chain(running(agent, "agent"), running(hook, "portal")).by(t, stored)
	remade := began(again).Truncate(time.Second)
	for _, tt := range []struct {
		name    string
		now     *table
		held    hooks.Registration
		command string
		want    error
	}{
		{"by hand, by a lone program", alone, byHand, other, nil},
		{"by hand, by a program under another", under, byHand, other, hookowner.ErrUnproved},
		{"by hand, by a program under another handing over the same", under, byHand, stored, nil},
		{"of an earlier life, by a lone program", alone, earlier, other, nil},
		{"of an earlier life, by a program under another", under, earlier, other, hookowner.ErrUnproved},
		{"of an earlier life, by a program under another handing over the same", under, earlier, stored, nil},
		{"none stored, by a lone program", alone, hooks.Registration{}, other, nil},
		{"none stored, by a program under another", under, hooks.Registration{}, other, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.now.judge().Replace(tt.held, tt.now.by(t, tt.command), remade); !errors.Is(err, tt.want) {
				t.Errorf("Replace = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestLeft(t *testing.T) {
	under := func() *table {
		return chain(running(wrapper, "mise"), running(agent, "agent"), running(hook, "portal"))
	}
	for _, tt := range []struct {
		name  string
		then  func(tb *table)
		since time.Time
		want  bool
	}{
		{"while both run", func(*table) {}, created, false},
		{"once both have gone", func(tb *table) { tb.end(wrapper, agent) }, created, true},
		{"while the agent runs on without its wrapper", func(tb *table) { tb.end(wrapper) }, created, false},
		{"while the wrapper is yet to end", func(tb *table) { tb.end(agent) }, created, false},
		{"once their pids are other processes'", func(tb *table) {
			for _, pid := range []int{wrapper, agent} {
				tb.start(proctable.Process{PID: pid, PPID: shell, Command: "vim", Started: began(again)})
			}
		}, created, true},
		{"in a session made again since", func(tb *table) { tb.end(wrapper, agent) }, began(again).Truncate(time.Second), false},
		{"in a session reporting no creation", func(tb *table) { tb.end(wrapper, agent) }, time.Time{}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tb := under()
			owner := tb.lineage(t).Owner()
			tt.then(tb)

			if got, err := tb.judge().Left(owner, tt.since); err != nil || got != tt.want {
				t.Errorf("Left = %v, %v; want %v", got, err, tt.want)
			}
		})
	}

	t.Run("a command no program handed over is never left", func(t *testing.T) {
		if got, err := under().judge().Left(nil, created); err != nil || got {
			t.Errorf("Left = %v, %v; want false", got, err)
		}
	})

	t.Run("a process that can't be read is no proof", func(t *testing.T) {
		tb, refused := under(), errors.New("sysctl refused")
		owner := tb.lineage(t).Owner()
		tb.end(wrapper)
		tb.unread[agent] = refused

		if got, err := tb.judge().Left(owner, created); got || !errors.Is(err, refused) {
			t.Errorf("Left = %v, %v; want the failure to read", got, err)
		}
	})
}

func TestLeftInJudgesASessionByItsName(t *testing.T) {
	stage := func(t *testing.T, owned bool) (*table, *backendtest.Fake, func() (bool, error)) {
		tb := chain(running(agent, "agent"), running(hook, "portal"))
		store, _ := hookstest.StageStore(t, hookstest.Staging{})
		registration := hooks.Registration{Command: "agent --resume 1"}
		if owned {
			registration.Owner = tb.lineage(t).Owner()
		}
		if err := store.Set("api", hooks.EventOnResume, registration, hooks.ViaCLI); err != nil {
			t.Fatal(err)
		}
		fake := backendtest.New(backend.Session{Name: "api", PID: shell, Created: created})
		left := tb.judge().LeftIn(fake, store)
		return tb, fake, func() (bool, error) { return left(t.Context(), "api") }
	}

	t.Run("its program running, then gone", func(t *testing.T) {
		tb, _, left := stage(t, true)
		if got, err := left(); err != nil || got {
			t.Errorf("Left = %v, %v while it runs; want false", got, err)
		}
		tb.end(agent)
		if got, err := left(); err != nil || !got {
			t.Errorf("Left = %v, %v once it has gone; want true", got, err)
		}
	})

	t.Run("a command set by hand, or none", func(t *testing.T) {
		tb, fake, left := stage(t, false)
		tb.end(agent)
		if got, err := left(); err != nil || got {
			t.Errorf("Left = %v, %v; want false", got, err)
		}
		store, _ := hookstest.StageStore(t, hookstest.Staging{})
		if got, err := tb.judge().LeftIn(fake, store)(t.Context(), "api"); err != nil || got {
			t.Errorf("Left with no command = %v, %v; want false", got, err)
		}
	})

	t.Run("a session made again since is not left", func(t *testing.T) {
		tb, fake, left := stage(t, true)
		tb.end(agent)
		fake.Add(backend.Session{Name: "api", PID: shell, Created: began(again).Truncate(time.Second)})
		if got, err := left(); err != nil || got {
			t.Errorf("Left = %v, %v; want false", got, err)
		}
	})

	t.Run("a session that doesn't answer is an error", func(t *testing.T) {
		tb, fake, left := stage(t, true)
		tb.end(agent)
		fake.StopAnswering("api")
		if got, err := left(); got || !errors.Is(err, backend.ErrTimeout) {
			t.Errorf("Left = %v, %v; want ErrTimeout", got, err)
		}
	})
}

// A command is kept when its program went at once with others: left by nobody, and
// ended all the same.
func TestEndedInTellsOfAKeptCommandsProgram(t *testing.T) {
	stage := func(t *testing.T) (*table, *backendtest.Fake, *hooks.Store) {
		tb := chain(running(agent, "agent"), running(hook, "portal"))
		store, _ := hookstest.StageStore(t, hookstest.Staging{})
		registration := hooks.Registration{Command: "agent --resume 1", Owner: tb.lineage(t).Owner()}
		registration.Owner.Kept = true
		if err := store.Set("api", hooks.EventOnResume, registration, hooks.ViaCLI); err != nil {
			t.Fatal(err)
		}
		return tb, backendtest.New(backend.Session{Name: "api", PID: shell, Created: created}), store
	}

	t.Run("running, then gone", func(t *testing.T) {
		tb, fake, store := stage(t)
		if got, err := tb.judge().EndedIn(fake, store)(t.Context(), "api"); err != nil || got {
			t.Errorf("EndedIn = %v, %v while it runs; want false", got, err)
		}
		tb.end(agent)
		if got, err := tb.judge().EndedIn(fake, store)(t.Context(), "api"); err != nil || !got {
			t.Errorf("EndedIn = %v, %v once it has gone; want true", got, err)
		}
		if got, err := tb.judge().LeftIn(fake, store)(t.Context(), "api"); err != nil || got {
			t.Errorf("LeftIn = %v, %v once it has gone; want false, its command kept", got, err)
		}
	})

	t.Run("a session that doesn't answer is an error", func(t *testing.T) {
		tb, fake, store := stage(t)
		tb.end(agent)
		fake.StopAnswering("api")
		if got, err := tb.judge().EndedIn(fake, store)(t.Context(), "api"); got || !errors.Is(err, backend.ErrTimeout) {
			t.Errorf("EndedIn = %v, %v; want ErrTimeout", got, err)
		}
	})
}

func TestWorkDirInReadsTheProgramsOwnDirectory(t *testing.T) {
	const (
		terminal = "/srv/api"
		worktree = "/srv/api/worktree"
	)
	stage := func(t *testing.T, owned bool) (*table, *backendtest.Fake, func() (string, error)) {
		tb := chain(running(wrapper, "mise"), running(agent, "agent"), running(hook, "portal"))
		store, _ := hookstest.StageStore(t, hookstest.Staging{})
		registration := hooks.Registration{Command: "agent --resume 1"}
		if owned {
			registration.Owner = tb.lineage(t).Owner()
		}
		if err := store.Set("api", hooks.EventOnResume, registration, hooks.ViaCLI); err != nil {
			t.Fatal(err)
		}
		fake := backendtest.New(backend.Session{Name: "api", PID: shell, Created: created})
		fake.SetWorkDir("api", terminal)
		fake.SetProgramDir(agent, worktree)
		dir := tb.judge().WorkDirIn(fake, store)
		return tb, fake, func() (string, error) { return dir(t.Context(), "api") }
	}

	for _, tt := range []struct {
		name  string
		owned bool
		then  func(tb *table, fake *backendtest.Fake)
		want  string
	}{
		{"while it runs, whatever stands in the terminal's foreground", true, func(*table, *backendtest.Fake) {}, worktree},
		{"while it runs on without its wrapper", true, func(tb *table, _ *backendtest.Fake) { tb.end(wrapper) }, worktree},
		{"none of its own once it has gone, its wrapper running on", true, func(tb *table, _ *backendtest.Fake) { tb.end(agent) }, terminal},
		{"nor once its pid is another process's", true, func(tb *table, _ *backendtest.Fake) {
			tb.start(proctable.Process{PID: agent, PPID: wrapper, Command: "vim", Started: began(again)})
		}, terminal},
		{"nothing once it has been left, the command still stored", true, func(tb *table, _ *backendtest.Fake) { tb.end(wrapper, agent) }, ""},
		{"nothing while it can't be read", true, func(tb *table, fake *backendtest.Fake) {
			tb.unread[agent] = errors.New("sysctl refused")
			fake.SetProgramDir(agent, "")
		}, ""},
		{"none of a program of the session's last life", true, func(tb *table, fake *backendtest.Fake) {
			fake.Add(backend.Session{Name: "api", PID: shell, Created: began(again).Truncate(time.Second)})
		}, terminal},
		{"none for a command set by hand", false, func(*table, *backendtest.Fake) {}, terminal},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tb, fake, dir := stage(t, tt.owned)
			tt.then(tb, fake)

			if got, err := dir(); err != nil || got != tt.want {
				t.Errorf("WorkDirIn = %q, %v; want %q", got, err, tt.want)
			}
		})
	}

	t.Run("a session that doesn't answer is an error", func(t *testing.T) {
		_, fake, dir := stage(t, true)
		fake.StopAnswering("api")
		if got, err := dir(); got != "" || !errors.Is(err, backend.ErrTimeout) {
			t.Errorf("WorkDirIn = %q, %v; want ErrTimeout", got, err)
		}
	})
}

// A program's going takes its session's directory, and says nothing of what has
// the terminal.
func TestFindWorkOfAProgramLeft(t *testing.T) {
	for name, then := range map[string]func(tb *table){
		"gone, its command still stored": func(tb *table) { tb.end(agent) },
		"that can't be read":             func(tb *table) { tb.unread[agent] = errors.New("sysctl refused") },
	} {
		t.Run(name, func(t *testing.T) {
			tb := chain(running(agent, "agent"), running(hook, "portal"))
			held := hooks.Snapshot{"api": {hooks.EventOnResume.String(): {Command: "agent --resume", Owner: tb.lineage(t).Owner()}}}
			session := backend.Session{Name: "api", Answered: true, Dir: "/srv/api", PID: shell, Created: created}
			fake := backendtest.New(session)
			fake.SetHasTerminal("api", foreground.AtPrompt())
			then(tb)

			got, err := tb.judge().FindWork(t.Context(), fake, held, []backend.Session{session})

			if err != nil || len(got.Dirs) != 0 || !maps.Equal(got.Foregrounds, map[string]foreground.State{"api": foreground.AtPrompt()}) {
				t.Errorf("FindWork = %+v, %v; want no directory, and the shell at its prompt", got, err)
			}
		})
	}
}
