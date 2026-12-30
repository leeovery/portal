package saver_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/hookowner"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/hookstest"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/sessionindex"
)

// programs is a world whose sessions each hold the resume command of a program
// running in them, until it ends.
type programs struct {
	*world
	store *hooks.Store
	path  string
	// procs is each program running, by pid; unread is one that can't be read.
	procs  map[int]proctable.Process
	unread map[int]bool
	pids   map[string]int
	// reading, when set, is called ahead of each read of a process, whose pid
	// asked then holds.
	reading func()
	asked   []int
}

func newPrograms(t *testing.T, names ...string) *programs {
	t.Helper()
	store, path := hookstest.StageStore(t, hookstest.Staging{})
	p := &programs{world: newWorld(t), store: store, path: path, procs: map[int]proctable.Process{}, unread: map[int]bool{}, pids: map[string]int{}}
	p.judge = hookowner.Judge{Read: p.read}
	p.withHooks(store)
	for i, name := range names {
		p.live(name, i)
		p.start(name, 100+i)
	}
	p.poll()
	return p
}

func (p *programs) read(pid int) (proctable.Process, error) {
	if p.reading != nil {
		p.reading()
	}
	p.asked = append(p.asked, pid)
	if p.unread[pid] {
		return proctable.Process{}, errors.New("sysctl refused")
	}
	running, ok := p.procs[pid]
	if !ok {
		return proctable.Process{}, proctable.ErrGone
	}
	return running, nil
}

func commandOf(name string) string { return "agent --resume " + name }

// start has a program of pid register the command of the session name.
func (p *programs) start(name string, pid int) {
	p.t.Helper()
	p.procs[pid] = proctable.Process{PID: pid, Command: "agent", Started: p.clock.at}
	p.fake.SetProgramDir(pid, p.held(name).Dir)
	process := hooks.Process{PID: pid, Started: p.clock.at}
	registration := hooks.Registration{Command: commandOf(name), Owner: &hooks.Owner{Nearest: process, Outermost: process}}
	if err := p.store.Set(name, hooks.EventOnResume, registration, hooks.ViaCLI); err != nil {
		p.t.Fatal(err)
	}
	p.pids[name] = pid
}

// end ends the program of each of names.
func (p *programs) end(names ...string) {
	for _, name := range names {
		delete(p.procs, p.pids[name])
	}
}

// snooze has a snooze end the session of each of names, its program with it.
func (p *programs) snooze(names ...string) {
	p.t.Helper()
	for _, name := range names {
		p.marked(p.held(name))
		p.fake.Remove(name)
	}
	p.end(names...)
}

// kill has a kill end the session of each of names, its program with it.
func (p *programs) kill(names ...string) {
	p.t.Helper()
	for _, name := range names {
		p.killed(p.held(name))
		p.fake.Remove(name)
	}
	p.end(names...)
}

// reopen has each of names, asleep, opened again, its session not answering yet.
func (p *programs) reopen(names ...string) {
	p.t.Helper()
	for _, name := range names {
		e, _ := p.entry(name)
		s := backend.Session{Name: name, Answered: true, Dir: e.Cwd, PID: e.PID + 1000, Created: p.clock.now()}
		p.fake.Add(s)
		p.fake.StopAnswering(name)
		p.update(func(idx *sessionindex.Index) {
			idx.Restored(e, s.Created, s.PID)
			idx.Hydrated(name, s.Created, s.PID)
		})
	}
}

// move has the program of the session name work in dir, telling nobody. Its
// session's shell stays where it is.
func (p *programs) move(name, dir string) { p.fake.SetProgramDir(p.pids[name], dir) }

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
		p.update(func(idx *sessionindex.Index) { idx.Owe("api", p.clock.now()) })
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

	t.Run("two of four whose sessions run on, the others' gone with them", func(t *testing.T) {
		p := newPrograms(t, names...)
		p.end(names...)
		p.fake.Remove("docs")
		p.fake.Remove("web")

		p.after(5 * time.Second)
		p.after(dropWait)
		p.after(dropWait)

		p.assertCommands("api", "blog")
	})

	t.Run("two, and a third whose session doesn't answer", func(t *testing.T) {
		p := newPrograms(t, names...)
		p.end("api", "blog", "web")
		p.fake.StopAnswering("web")

		p.after(5 * time.Second)
		p.after(dropWait)
		p.after(dropWait)

		p.assertCommands(names...)
	})

	t.Run("but not two left while others sleep, ended before the saver began", func(t *testing.T) {
		p := newPrograms(t, names...)
		p.end("docs", "web")
		for _, name := range []string{"docs", "web"} {
			p.update(func(idx *sessionindex.Index) { idx.Owe(name, p.clock.now()) })
			p.fake.Remove(name)
		}
		p.restart()
		p.after(5 * time.Second)

		p.end("api", "blog")
		p.after(5 * time.Second)
		p.after(dropWait)

		p.assertCommands("docs", "web")
	})

	t.Run("but not one left as two sessions are snoozed", func(t *testing.T) {
		p := newPrograms(t, names...)
		p.end("api")
		p.after(5 * time.Second)
		p.snooze("blog", "web")

		p.after(5 * time.Second)
		p.after(dropWait)

		p.assertCommands("blog", "docs", "web")
	})

	t.Run("nor one left as two sessions are killed", func(t *testing.T) {
		p := newPrograms(t, names...)
		p.end("api")
		p.after(5 * time.Second)
		p.kill("blog", "web")

		p.after(5 * time.Second)
		p.after(dropWait)

		p.assertCommands("blog", "docs", "web")
	})

	t.Run("nor one left as two are killed between the poll's listing and its look at their programs", func(t *testing.T) {
		p := newPrograms(t, names...)
		reads := 0
		p.reading = func() {
			if reads++; reads == 2*len(names)+1 {
				p.end("api")
				p.kill("blog", "web")
			}
		}

		p.after(5 * time.Second)
		p.after(dropWait)

		p.assertCommands("blog", "docs", "web")
	})

	t.Run("nor one left as two are snoozed between the poll's listing and its look at their programs", func(t *testing.T) {
		p := newPrograms(t, names...)
		// Finding the directories reads each program twice ahead of the look.
		reads := 0
		p.reading = func() {
			if reads++; reads == 2*len(names)+1 {
				p.end("api")
				p.snooze("blog", "web")
			}
		}

		p.after(5 * time.Second)
		p.after(dropWait)

		p.assertCommands("blog", "docs", "web")
	})

	// Nothing has seen their programs run since the day they were snoozed.
	t.Run("nor one left just before two snoozed long since are opened, and miss an answer", func(t *testing.T) {
		p := newPrograms(t, names...)
		p.snooze("blog", "web")
		p.after(5 * time.Second)
		p.after(8 * time.Hour)
		p.end("api")
		p.after(5 * time.Second)
		p.after(time.Minute)

		p.reopen("blog", "web")
		p.after(5 * time.Second)
		p.after(dropWait)

		p.assertCommands("blog", "docs", "web")
	})

	t.Run("and three a crash ended as another is snoozed", func(t *testing.T) {
		p := newPrograms(t, append([]string{"agent"}, names...)...)
		p.snooze("agent")
		p.end("api", "blog", "web")

		p.after(5 * time.Second)
		p.after(dropWait)
		p.after(dropWait)

		p.assertCommands(append([]string{"agent"}, names...)...)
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

func TestPoll_AsksNothingOfTheProgramOfASnoozedSessionAsItSleeps(t *testing.T) {
	p := newPrograms(t, "api", "web")
	p.snooze("web")
	p.after(5 * time.Second)
	p.asked = nil
	reads := 0
	saver.OnEndedForPrograms(p.saver, func() { reads++ })

	p.pollFor(time.Minute)

	if slices.Contains(p.asked, p.pids["web"]) || reads != 0 {
		t.Errorf("processes %v read, web's %d among them = %v, and the index %d times for them; want neither", p.asked, p.pids["web"], slices.Contains(p.asked, p.pids["web"]), reads)
	}
	p.end("api")
	p.after(5 * time.Second)
	if reads != 1 {
		t.Errorf("the index read %d times once api's program had gone, want once", reads)
	}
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

// The marks of a mass vanish and the removals are two writes, and the second
// can fail alone. One found gone a poll later went with the vanish all the same.
func TestPoll_AMassVanishStandsWhenTheRemovalBesideItFails(t *testing.T) {
	kept := []string{"api", "blog", "docs", "web"}
	p := newPrograms(t, append([]string{"left"}, kept...)...)
	dir := filepath.Dir(p.path)
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	p.end("left")
	p.after(5 * time.Second)
	p.after(dropWait - 5*time.Second)

	p.end("api", "blog", "docs")
	logtest.Install(t).OnEach("keep", sync.OnceFunc(func() { _ = os.Chmod(dir, 0o500) }))
	p.after(5 * time.Second)
	p.assertCommands("api", "blog", "docs", "left", "web")

	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p.end("web")
	p.after(5 * time.Second)
	p.after(dropWait)
	p.assertCommands(kept...)
}

func (p *programs) assertCwd(name, want string) {
	p.t.Helper()
	if e, _ := p.entry(name); e.Cwd != want {
		p.t.Errorf("%s's directory = %q, want %q", name, e.Cwd, want)
	}
}

const worktree = "/srv/api/worktree"

func TestPoll_RecordsWhereASessionWorks(t *testing.T) {
	t.Run("read from the programs themselves, in one listing for them all, though nothing told the session", func(t *testing.T) {
		p := newPrograms(t, "api", "web")
		p.move("api", worktree)
		p.fake.SetWorkDir("api", "/srv/shell")
		mark := p.mark()

		p.after(5 * time.Second)

		p.assertCwd("api", worktree)
		p.assertCwd("web", "/srv/web")
		if n := len(p.calls(backendtest.OpFindWork, mark)); n != 1 {
			t.Errorf("the processes were listed %d times in a poll, want once", n)
		}
	})

	t.Run("read from the terminal where the command belongs to no program", func(t *testing.T) {
		p := newPrograms(t, "api")
		if err := p.store.Set("api", hooks.EventOnResume, hooks.Registration{Command: "npm start"}, hooks.ViaCLI); err != nil {
			t.Fatal(err)
		}
		p.fake.SetWorkDir("api", worktree)
		p.after(5 * time.Second)
		p.assertCwd("api", worktree)
	})

	t.Run("a session just made is where it was started, until its login shell has had time to start", func(t *testing.T) {
		w := newWorld(t)
		s, err := w.fake.Create(t.Context(), "api", "/srv/api", nil)
		if err != nil {
			t.Fatal(err)
		}
		w.fake.SetWorkDir("api", "/private/etc/paths.d")
		p := &programs{world: w}

		w.poll()
		p.assertCwd("api", s.Dir)

		w.fake.SetWorkDir("api", worktree)
		w.after(5 * time.Second)
		p.assertCwd("api", worktree)
	})

	t.Run("one that can't be read leaves the one recorded", func(t *testing.T) {
		p := newPrograms(t, "api")
		p.move("api", worktree)
		p.after(5 * time.Second)
		p.fake.Fail(backendtest.OpFindWork, errors.New("sysctl refused"))
		p.after(5 * time.Second)
		p.assertCwd("api", worktree)
	})

	t.Run("resume commands that can't be read leave the one recorded", func(t *testing.T) {
		p := newPrograms(t, "api")
		p.move("api", worktree)
		p.after(5 * time.Second)
		if err := os.Chmod(p.path, 0); err != nil {
			t.Fatal(err)
		}
		p.fake.SetWorkDir("api", "/srv/shell")
		p.after(5 * time.Second)
		p.assertCwd("api", worktree)
	})

	// A shutdown ends the program first, leaving its session's shell in the
	// directory the program was started in.
	t.Run("a program gone leaves the directory its command runs in, until the command goes", func(t *testing.T) {
		p := newPrograms(t, "api")
		p.move("api", worktree)
		p.after(5 * time.Second)
		p.end("api")

		p.after(5 * time.Second)
		p.after(dropWait - time.Second)
		p.assertCwd("api", worktree)

		p.after(time.Second)
		p.after(5 * time.Second)
		p.assertCwd("api", "/srv/api")
	})

	t.Run("programs that went at once leave theirs", func(t *testing.T) {
		p := newPrograms(t, "api", "blog", "web")
		p.move("api", worktree)
		p.after(5 * time.Second)
		p.end("api", "blog", "web")
		p.pollFor(2 * dropWait)
		p.assertCwd("api", worktree)
	})
}

// The program ends between the poll's read of the directories and its look at
// the programs, so the directory read is already its shell's.
func TestPoll_RecordsNoDirectoryReadAsItsProgramEnded(t *testing.T) {
	p := newPrograms(t, "api")
	p.move("api", worktree)
	p.after(5 * time.Second)
	p.move("api", "/srv/api")
	reads := 0
	p.reading = func() {
		if reads++; reads == 2 {
			p.end("api")
		}
	}

	p.after(5 * time.Second)

	p.assertCwd("api", worktree)
}
