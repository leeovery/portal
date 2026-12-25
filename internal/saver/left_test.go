package saver_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/hookstest"
	"github.com/leeovery/portal/internal/sessionindex"
)

// programs is a world whose sessions each hold the resume command of a program
// running in them, until it ends.
type programs struct {
	*world
	store *hooks.Store
	path  string
	// ended is each program gone, by pid; unread is one that can't be read.
	ended, unread map[int]bool
	pids          map[string]int
}

func newPrograms(t *testing.T, names ...string) *programs {
	t.Helper()
	store, path := hookstest.StageStore(t, hookstest.Staging{})
	p := &programs{world: newWorld(t), store: store, path: path, ended: map[int]bool{}, unread: map[int]bool{}, pids: map[string]int{}}
	p.left = func(owner *hooks.Owner, _ time.Time) (bool, error) {
		if p.unread[owner.Outermost.PID] {
			return false, errors.New("sysctl refused")
		}
		return p.ended[owner.Outermost.PID], nil
	}
	p.withHooks(store)
	for i, name := range names {
		p.live(name, i)
		p.start(name, 100+i)
	}
	p.poll()
	return p
}

func commandOf(name string) string { return "agent --resume " + name }

// start has a program of pid register the command of the session name.
func (p *programs) start(name string, pid int) {
	p.t.Helper()
	process := hooks.Process{PID: pid, Started: p.clock.at}
	registration := hooks.Registration{Command: commandOf(name), Owner: &hooks.Owner{Nearest: process, Outermost: process, Depth: 1}}
	if err := p.store.Set(name, hooks.EventOnResume, registration, hooks.ViaCLI); err != nil {
		p.t.Fatal(err)
	}
	p.pids[name] = pid
}

// end ends the program of each of names.
func (p *programs) end(names ...string) {
	for _, name := range names {
		p.ended[p.pids[name]] = true
	}
}

func (p *programs) assertCommands(names ...string) {
	p.t.Helper()
	if got := hookKeys(p.t, p.store); !slices.Equal(got, names) {
		p.t.Errorf("sessions with a resume command = %v, want %v", got, names)
	}
}

func TestPoll_RemovesTheCommandOfAProgramLeft(t *testing.T) {
	t.Run("once it has been gone as long as a session is before its drop, its session running on", func(t *testing.T) {
		p := newPrograms(t, "api", "web")
		p.end("api")

		p.after(5 * time.Second)
		p.after(dropWait - time.Second)
		p.assertCommands("api", "web")

		p.after(time.Second)
		p.assertCommands("web")
		if got := p.names(); !slices.Equal(got, []string{"api", "web"}) {
			t.Errorf("entries = %v, want both sessions kept", got)
		}
	})

	t.Run("counting from its own end, not from the last one's in its session", func(t *testing.T) {
		p := newPrograms(t, "api", "web")
		p.end("api")
		p.after(5 * time.Second)
		p.after(dropWait - 10*time.Second)
		p.start("api", 200)
		p.end("api")

		p.after(10 * time.Second)
		p.assertCommands("api", "web")

		p.after(dropWait)
		p.assertCommands("web")
	})

	t.Run("two gone at once are two left", func(t *testing.T) {
		p := newPrograms(t, "api", "web")
		p.end("api", "web")
		p.after(5 * time.Second)
		p.after(dropWait)
		p.assertCommands()
	})

	t.Run("three gone at once are left where they are fewer than half", func(t *testing.T) {
		p := newPrograms(t, "a", "b", "c", "d", "e", "f", "g")
		p.end("a", "b", "c")
		p.after(5 * time.Second)
		p.after(dropWait)
		p.assertCommands("d", "e", "f", "g")
	})

	t.Run("three gone far apart are left", func(t *testing.T) {
		p := newPrograms(t, "api", "blog", "web")
		for _, name := range []string{"api", "blog", "web"} {
			p.end(name)
			p.pollFor(30 * time.Second)
		}
		p.pollFor(dropWait)
		p.assertCommands()
	})
}

func TestPoll_KeepsTheCommandOfAProgramNotLeft(t *testing.T) {
	past := func(p *programs) {
		p.after(5 * time.Second)
		p.after(dropWait)
		p.after(dropWait)
	}

	t.Run("one running", func(t *testing.T) {
		p := newPrograms(t, "api")
		past(p)
		p.assertCommands("api")
	})

	t.Run("one that can't be read", func(t *testing.T) {
		p := newPrograms(t, "api")
		p.unread[p.pids["api"]] = true
		past(p)
		p.assertCommands("api")
	})

	t.Run("one started again before the wait was out", func(t *testing.T) {
		p := newPrograms(t, "api")
		p.end("api")
		p.after(5 * time.Second)
		p.after(dropWait - 10*time.Second)
		p.start("api", 200)
		past(p)
		p.assertCommands("api")
	})

	t.Run("one of a session that no longer answers", func(t *testing.T) {
		p := newPrograms(t, "api")
		p.fake.StopAnswering("api")
		p.end("api")
		past(p)
		p.assertCommands("api")
	})

	t.Run("one of an asleep session, whose entry a restore is owed", func(t *testing.T) {
		p := newPrograms(t, "api", "web")
		p.update(func(idx *sessionindex.Index) { idx.Owe("api") })
		p.fake.Remove("api")
		p.end("api")
		past(p)
		p.assertCommands("api", "web")
	})

	t.Run("a command that belongs to none", func(t *testing.T) {
		p := newPrograms(t, "api")
		p.end("api")
		if err := p.store.Set("api", hooks.EventOnResume, hooks.Registration{Command: "npm start"}, hooks.ViaCLI); err != nil {
			t.Fatal(err)
		}
		past(p)
		p.assertCommands("api")
	})
}

func TestPoll_KeepsTheCommandsOfProgramsThatWentAtOnce(t *testing.T) {
	names := []string{"api", "blog", "docs", "web"}

	t.Run("three of four, for as long as the saver runs, and past a restart of it", func(t *testing.T) {
		p := newPrograms(t, names...)
		p.end("api", "blog", "web")

		p.after(5 * time.Second)
		p.after(dropWait)
		p.after(dropWait)
		p.assertCommands(names...)

		p.restart()
		p.after(5 * time.Second)
		p.after(dropWait)
		p.after(dropWait)
		p.assertCommands(names...)
	})

	t.Run("one of them alone, the others' next programs running, past a restart of the saver", func(t *testing.T) {
		p := newPrograms(t, names...)
		p.end("api", "blog", "web")
		p.after(5 * time.Second)
		p.start("blog", 201)
		p.start("web", 202)

		p.restart()
		p.after(5 * time.Second)
		p.after(dropWait)
		p.assertCommands(names...)
	})

	t.Run("one found gone a poll later went with them", func(t *testing.T) {
		p := newPrograms(t, names...)
		p.end("api", "blog", "web")
		p.after(5 * time.Second)
		p.end("docs")
		p.after(5 * time.Second)
		p.after(dropWait)
		p.assertCommands(names...)
	})

	t.Run("the next program in one of them is judged afresh", func(t *testing.T) {
		p := newPrograms(t, names...)
		p.end("api", "blog", "web")
		p.after(5 * time.Second)
		p.start("api", 200)
		p.after(time.Minute)
		p.end("api")
		p.after(5 * time.Second)
		p.after(dropWait)
		p.assertCommands("blog", "docs", "web")
	})
}

// A verdict that can't be written is judged again by the next poll.
func TestPoll_RemovesALeftCommandOnceItCan(t *testing.T) {
	p := newPrograms(t, "api")
	p.end("api")
	p.after(5 * time.Second)
	release := hookstest.HoldHooksSidecar(t, p.path)
	hooks.SetLockTimeoutForTest(t, 20*time.Millisecond)
	p.after(dropWait)
	p.assertCommands("api")

	release()
	p.after(5 * time.Second)
	p.assertCommands()
}

func TestPoll_RecordsWhereASessionWorks(t *testing.T) {
	cwd := func(p *programs, name string) string {
		p.t.Helper()
		e, _ := p.entry(name)
		return e.Cwd
	}

	t.Run("read from its processes in one listing for them all, though nothing told the session", func(t *testing.T) {
		p := newPrograms(t, "api", "web")
		p.fake.SetWorkDir("api", "/srv/api/worktree")
		mark := p.mark()

		p.after(5 * time.Second)

		if got := cwd(p, "api"); got != "/srv/api/worktree" {
			t.Errorf("api's directory = %q, want where its program moved to", got)
		}
		if got := cwd(p, "web"); got != "/srv/web" {
			t.Errorf("web's directory = %q, want its own", got)
		}
		if n := len(p.calls(backendtest.OpWorkDirs, mark)); n != 1 {
			t.Errorf("the processes were listed %d times in a poll, want once", n)
		}
	})

	t.Run("one that can't be read leaves the one recorded", func(t *testing.T) {
		p := newPrograms(t, "api")
		p.fake.SetWorkDir("api", "/srv/api/worktree")
		p.after(5 * time.Second)
		p.fake.Fail(backendtest.OpWorkDirs, errors.New("sysctl refused"))
		p.after(5 * time.Second)
		if got := cwd(p, "api"); got != "/srv/api/worktree" {
			t.Errorf("api's directory = %q, want the one recorded kept", got)
		}
	})

	// A shutdown ends the program first, leaving its session's shell in the
	// directory the program was started in.
	t.Run("a program gone leaves the directory its command runs in, until the command goes", func(t *testing.T) {
		p := newPrograms(t, "api")
		p.fake.SetWorkDir("api", "/srv/api/worktree")
		p.after(5 * time.Second)
		p.end("api")
		p.fake.SetWorkDir("api", "/srv/api")

		p.after(5 * time.Second)
		p.after(dropWait - time.Second)
		if got := cwd(p, "api"); got != "/srv/api/worktree" {
			t.Errorf("api's directory = %q, want where its program last worked", got)
		}

		p.after(time.Second)
		p.after(5 * time.Second)
		if got := cwd(p, "api"); got != "/srv/api" {
			t.Errorf("api's directory = %q once its command went, want its shell's", got)
		}
	})

	t.Run("programs that went at once leave theirs", func(t *testing.T) {
		p := newPrograms(t, "api", "blog", "web")
		p.fake.SetWorkDir("api", "/srv/api/worktree")
		p.after(5 * time.Second)
		p.end("api", "blog", "web")
		p.fake.SetWorkDir("api", "/srv/api")
		p.pollFor(2 * dropWait)
		if got := cwd(p, "api"); got != "/srv/api/worktree" {
			t.Errorf("api's directory = %q, want where its program last worked", got)
		}
	})
}

// The program ends between the poll's read of the directories and its look at
// the programs, so the directory read is already its shell's.
func TestPoll_RecordsNoDirectoryReadAsItsProgramEnded(t *testing.T) {
	p := newPrograms(t, "api")
	p.fake.SetWorkDir("api", "/srv/api/worktree")
	p.after(5 * time.Second)
	left := p.left
	p.left = func(owner *hooks.Owner, created time.Time) (bool, error) {
		p.end("api")
		return left(owner, created)
	}
	p.fake.SetWorkDir("api", "/srv/api")
	p.restart()

	p.after(5 * time.Second)

	if e, _ := p.entry("api"); e.Cwd != "/srv/api/worktree" {
		t.Errorf("api's directory = %q, want where its program last worked", e.Cwd)
	}
}
