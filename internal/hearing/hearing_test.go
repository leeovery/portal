package hearing_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/hearing"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/state"
)

const work = "api-x7Kd9a"

// world is a Fake heard by a Run, on the test's own clock, over processes the
// test runs.
type world struct {
	t    *testing.T
	dir  string
	fake *backendtest.Fake
	sink *logtest.Sink
	// backend is what the Run asks, fake unless a test puts another before it.
	backend hearing.Backend
	stop    func()

	// mu guards what the Run reads as a test changes it.
	mu sync.Mutex
	// entries are the names saved, and unread why they can't be told.
	entries []string
	unread  error
	running map[int]proctable.Process
	// holding are the programs with each session's terminal, stopped those
	// suspended, and on the session each process is of, its own among them.
	holding map[string][]backend.Process
	stopped map[int]bool
	// listings is how often every process has been listed.
	listings int
	on       map[int]string
}

// saved sets the names there are entries for, and why they can't be read.
func (w *world) saved(unread error, entries ...string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.entries, w.unread = entries, unread
}

// newWorld holds the session work, running pid 100 and created now, with nothing
// heard yet.
func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir(), fake: backendtest.New(), sink: &logtest.Sink{}, running: map[int]proctable.Process{}, holding: map[string][]backend.Process{}, stopped: map[int]bool{}, on: map[int]string{}, stop: func() {}}
	w.backend = w.fake
	w.add(work, 100)
	return w
}

// add holds a session created now, running pid.
func (w *world) add(name string, pid int) {
	w.mu.Lock()
	w.running[pid] = proctable.Process{PID: pid, Group: pid, Command: "zsh"}
	w.on[pid] = name
	w.mu.Unlock()
	w.fake.Add(backend.Session{Name: name, PID: pid, Created: time.Now().Truncate(time.Second)})
}

// hear begins a Run, which stop ends.
func (w *world) hear() {
	ctx, cancel := context.WithCancel(w.t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		hearing.Run(ctx, hearing.Config{
			Backend: w.backend, StateDir: w.dir, Logger: slog.New(w.sink),
			Entries: func() ([]string, error) {
				w.mu.Lock()
				defer w.mu.Unlock()
				return slices.Clone(w.entries), w.unread
			},
			Processes: w.processes(),
		})
	}()
	w.stop = func() { cancel(); <-done }
	synctest.Wait()
}

// process reads pid of the processes the test runs.
func (w *world) process(pid int) (proctable.Process, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	p, ok := w.running[pid]
	if !ok {
		return proctable.Process{}, proctable.ErrGone
	}
	p.Terminal, p.Stopped = true, w.stopped[pid]
	// With no job there the terminal is the shell's, whose group is no program's.
	p.ForegroundGroup = 100
	if holding := w.holding[w.on[pid]]; len(holding) > 0 {
		p.ForegroundGroup = w.running[holding[0].PID].Group
	}
	return p, nil
}

func (w *world) processes() agents.Processes {
	return agents.Processes{Read: w.process, List: func() ([]proctable.Process, error) {
		w.mu.Lock()
		w.listings++
		pids := slices.Collect(maps.Keys(w.running))
		w.mu.Unlock()
		var procs []proctable.Process
		for _, pid := range pids {
			if p, err := w.process(pid); err == nil {
				procs = append(procs, p)
			}
		}
		return procs, nil
	}}
}

func (w *world) listed() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.listings
}

// restarts has the next daemon hear, a minute after the last stopped.
func (w *world) restarts() {
	w.stop()
	time.Sleep(time.Minute)
	w.hear()
	settle()
}

// runs has the session run a program in its foreground, started now.
func (w *world) runs(name string, pid int) backend.Process { return w.runsTogether(name, pid)[0] }

// runsTogether has the session run several programs in its foreground, as one job
// started now.
func (w *world) runsTogether(name string, pids ...int) []backend.Process {
	var programs []backend.Process
	for _, pid := range pids {
		programs = append(programs, w.starts(pid, pids[0]))
	}
	w.foreground(name, programs...)
	time.Sleep(time.Millisecond)
	return programs
}

// starts begins a program now, in the process group given.
func (w *world) starts(pid, group int) backend.Process {
	w.mu.Lock()
	defer w.mu.Unlock()
	p := proctable.Process{PID: pid, Group: group, Started: time.Now(), Command: "agent"}
	w.running[pid] = p
	return backend.Process{PID: p.PID, Started: p.Started}
}

// joins begins programs now, in the process group given.
func (w *world) joins(group int, pids ...int) []backend.Process {
	var programs []backend.Process
	for _, pid := range pids {
		programs = append(programs, w.starts(pid, group))
	}
	time.Sleep(time.Millisecond)
	return programs
}

// program is the one running as pid.
func (w *world) program(pid int) backend.Process {
	w.mu.Lock()
	defer w.mu.Unlock()
	return backend.Process{PID: pid, Started: w.running[pid].Started}
}

// foreground gives the session's terminal to programs, or with none to its
// shell, suspending those that had it.
func (w *world) foreground(name string, programs ...backend.Process) {
	w.mu.Lock()
	for _, p := range w.holding[name] {
		w.stopped[p.PID] = true
	}
	for _, p := range programs {
		w.on[p.PID] = name
		delete(w.stopped, p.PID)
	}
	w.mu.Unlock()
	w.gives(name, programs)
}

// background has programs, suspended, run on without the terminal, as bg does.
func (w *world) background(programs ...backend.Process) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, p := range programs {
		delete(w.stopped, p.PID)
	}
}

func (w *world) gives(name string, programs []backend.Process) {
	w.mu.Lock()
	w.holding[name] = programs
	w.mu.Unlock()
	w.fake.SetForeground(name, programs...)
}

// exits ends the program of pid, leaving the session at its shell and what ran
// beside it running on in the background.
func (w *world) exits(name string, pid int) {
	w.mu.Lock()
	delete(w.running, pid)
	w.mu.Unlock()
	w.gives(name, nil)
}

// reports has the session print a report, and waits for it to be written.
func (w *world) reports(name, body string) {
	w.fake.Print(name, osc(body))
	settle()
}

func osc(body string) string { return "\x1b]7501;" + body + "\x1b\\" }

// settle waits past every wait there is before what was heard is written.
func settle() { time.Sleep(2 * time.Second); synctest.Wait() }

func (w *world) written() agents.Records {
	w.t.Helper()
	records, err := agents.Load(w.dir)
	if err != nil {
		w.t.Fatalf("Load = %v", err)
	}
	return records
}

// doing is what every reader judges the session to be doing.
func (w *world) doing(name string) agents.Doing {
	w.t.Helper()
	held, _ := w.fake.Held(name)
	return w.read().Doing(name, held.Created, held.PID)
}

// work is whether every reader judges anything in the session to be at work.
func (w *world) work(name string) agents.Work {
	w.t.Helper()
	held, _ := w.fake.Held(name)
	return w.read().Work(name, held.Created, held.PID, foreground.Jobs{})
}

func (w *world) read() agents.Sessions {
	w.t.Helper()
	judge := agents.In(w.dir)
	judge.Processes = w.processes()
	sessions, err := judge.Read()
	if err != nil {
		w.t.Fatalf("Read = %v", err)
	}
	return sessions
}

// assertMark holds the session to mark, as reported by program.
func (w *world) assertMark(name string, mark agents.Mark, program backend.Process) agents.Doing {
	w.t.Helper()
	held, _ := w.fake.Held(name)
	got := w.doing(name)
	if r, _ := w.written().Of(name, held.Created, held.PID); got.Mark != mark || !r.Program.Same(program) {
		w.t.Errorf("%s is %s, want %s by %+v; written = %+v", name, got.Mark, mark, program, r)
	}
	return got
}

// look has somebody look at the session now.
func (w *world) look(name string) {
	w.t.Helper()
	if err := state.Look(w.dir, name); err != nil {
		w.t.Fatal(err)
	}
	stem, err := state.SessionStem(name)
	if err != nil {
		w.t.Fatal(err)
	}
	// The file is made on the machine's clock, which isn't the test's.
	if err := os.Chtimes(filepath.Join(w.dir, "looked", stem), time.Now(), time.Now()); err != nil {
		w.t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
}

// hearingTest runs a test on a clock of its own.
func hearingTest(t *testing.T, name string, test func(t *testing.T, w *world)) {
	t.Run(name, func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			defer func() { w.stop() }()
			test(t, w)
		})
	})
}

func TestHearing(t *testing.T) {
	hearingTest(t, "what a session's program reports is written, by its creation, with the program and when it began", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, 4242)
		before := time.Now()
		w.reports(work, "state=working")

		r := w.assertMark(work, agents.Working, agent)
		if !r.Since.Equal(before) {
			t.Errorf("since %v, want %v, when it was reported", r.Since, before)
		}
		w.reports(work, "state=done")
		w.assertMark(work, agents.Waiting, agent)
		w.reports(work, "state=clear")
		w.assertMark(work, agents.Shell, agent)
	})

	hearingTest(t, "a state reported again keeps when it began, and one come back to begins again", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, 4242)
		w.reports(work, "state=working")
		first := w.assertMark(work, agents.Working, agent)

		w.reports(work, "state=working")
		if again := w.assertMark(work, agents.Working, agent); again != first {
			t.Errorf("reported again, it is %+v, want %+v as before", again, first)
		}
		w.fake.Print(work, osc("state=idle")+osc("state=working"))
		settle()
		if again := w.assertMark(work, agents.Working, agent); !again.Since.After(first.Since) {
			t.Errorf("at work after a rest, it has worked since %v, want later than %v", again.Since, first.Since)
		}
	})

	hearingTest(t, "Portal's own sessions have no listener, nor one asleep", func(t *testing.T, w *world) {
		w.add("_portal-saver", 9)
		w.saved(nil, work, "asleep")
		w.hear()
		settle()

		for _, c := range w.fake.CallsTo(backendtest.OpListen) {
			if c.Name != work {
				t.Errorf("it listened to %q, want %q alone", c.Name, work)
			}
		}
	})

	hearingTest(t, "a session made while it runs is heard within a second, one that doesn't answer included", func(t *testing.T, w *world) {
		w.hear()
		w.add("web-Qm3pLz", 200)
		w.fake.StopAnswering("web-Qm3pLz")
		time.Sleep(time.Second)
		synctest.Wait()

		if n := w.fake.Listeners("web-Qm3pLz"); n != 1 {
			t.Errorf("%d listeners a second after it was made, want 1", n)
		}
	})

	hearingTest(t, "a session's end ends its listening, as a snooze's does, and keeps its record while its entry stands", func(t *testing.T, w *world) {
		w.saved(nil, work)
		w.hear()
		agent := w.runs(work, 4242)
		w.reports(work, "state=done")
		w.assertMark(work, agents.Waiting, agent)
		want := w.written()[work]
		w.fake.Remove(work)
		time.Sleep(time.Minute)
		tries := len(w.fake.CallsTo(backendtest.OpListen))
		time.Sleep(time.Minute)

		if n := len(w.fake.CallsTo(backendtest.OpListen)); n != tries {
			t.Errorf("it tried %d times more to hear a session long gone, want none", n-tries)
		}
		if got := w.written()[work]; !reflect.DeepEqual(got, want) {
			t.Errorf("its record = %+v, want it kept, %+v", got, want)
		}

		w.saved(errors.New("permission denied"))
		settleFor(10 * time.Second)
		if _, ok := w.written()[work]; !ok {
			t.Error("its record went while the entries couldn't be read, want it kept")
		}
		w.saved(nil)
		settleFor(10 * time.Second)
		if got, ok := w.written()[work]; ok {
			t.Errorf("its record = %+v once its entry has gone, want it gone too", got)
		}
	})
}

func settleFor(d time.Duration) { time.Sleep(d); synctest.Wait() }

func TestHearingTracesEachReportToItsProgram(t *testing.T) {
	hearingTest(t, "a program that takes another's place takes none of its records", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4242)
		w.reports(work, "state=blocked:id=a")
		w.exits(work, 4242)
		second := w.runs(work, 4343)

		w.reports(work, "state=idle")

		w.assertMark(work, agents.Waiting, second)
	})

	hearingTest(t, "a program given an earlier one's pid is another", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4242)
		w.reports(work, "state=blocked:id=a")
		w.exits(work, 4242)
		second := w.runs(work, 4242)

		w.reports(work, "state=idle")

		w.assertMark(work, agents.Waiting, second)
	})

	hearingTest(t, "a report whose program has gone by the time it is traced is no later one's", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4242)
		w.reports(work, "state=idle")
		// The rest after one report leaves the next for the loop's next look.
		w.fake.Print(work, osc("state=idle"))
		synctest.Wait()
		w.fake.Print(work, osc("state=working"))
		synctest.Wait()
		time.Sleep(time.Millisecond)
		w.exits(work, 4242)
		w.runs(work, 4343)
		settle()

		w.assertMark(work, agents.Shell, backend.Process{})
	})

	hearingTest(t, "what a program says as it ends is not the next one's, though that speaks before either is traced", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4242)
		w.reports(work, "state=idle")
		// As above, a report's rest leaves what follows it for the next look.
		w.fake.Print(work, osc("state=idle"))
		synctest.Wait()
		w.fake.Print(work, osc("state=blocked:id=a"))
		synctest.Wait()
		time.Sleep(time.Millisecond)
		w.exits(work, 4242)
		second := w.runs(work, 4343)
		w.fake.Print(work, osc("state=idle"))
		settle()

		w.assertMark(work, agents.Waiting, second)
	})

	hearingTest(t, "nor is what one says while the next to speak is being found", func(t *testing.T, w *world) {
		during := &interrupted{Fake: w.fake}
		w.backend = during
		w.hear()
		suspended := w.runs(work, 4141)
		w.runs(work, 4242)
		during.next = func() {
			w.exits(work, 4242)
			w.foreground(work, suspended)
			time.Sleep(time.Millisecond)
			w.fake.Print(work, osc("state=working"))
			time.Sleep(time.Millisecond) // While it is heard.
		}
		w.reports(work, "state=blocked:id=a")

		w.assertMark(work, agents.Working, suspended)
	})

	hearingTest(t, "a report heard while its program runs on behind the shell is still its own", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, 4242)
		w.reports(work, "state=working")
		w.foreground(work)
		w.background(agent)

		w.reports(work, "state=idle")

		w.assertMark(work, agents.Waiting, agent)
	})

	hearingTest(t, "but suspended by the time it is traced it is nobody's, and what it said before stands", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4242)
		w.reports(work, "state=working")
		w.resting("state=working")
		w.fake.Print(work, osc("state=idle"))
		synctest.Wait()
		w.foreground(work)
		settle()

		w.assertShows(agents.Working, agents.AtWork)
	})

	hearingTest(t, "a report nothing can be found behind is nobody's", func(t *testing.T, w *world) {
		w.hear()
		w.reports(work, "state=done")
		w.assertMark(work, agents.Waiting, backend.Process{})
	})

	hearingTest(t, "the processes unread leave a report to be traced once they can be", func(t *testing.T, w *world) {
		w.fake.Fail(backendtest.OpForeground, errors.New("sysctl failed"))
		w.hear()
		agent := w.runs(work, 4242)
		reported := time.Now()
		w.reports(work, "state=working")
		w.assertMark(work, agents.Shell, backend.Process{})

		w.fake.Fail(backendtest.OpForeground, nil)
		settle()
		if got := w.assertMark(work, agents.Working, agent); !got.Since.Equal(reported) {
			t.Errorf("it has worked since %v, want %v, when it said so", got.Since, reported)
		}
		if held := w.written()[work]; !held.Untraced.IsZero() {
			t.Errorf("written = %+v, want nothing left untraced", held)
		}
	})
}

// talking is a Fake whose session work reports as it is asked for its programs,
// so there is always a report yet to be traced.
type talking struct {
	*backendtest.Fake
	says []string
	n    int
}

func (f *talking) Foreground(sessions []backend.Session) (map[string][]backend.Process, error) {
	found, err := f.Fake.Foreground(sessions)
	time.Sleep(time.Millisecond)
	f.Print(work, osc(f.says[f.n%len(f.says)]))
	f.n++
	time.Sleep(time.Millisecond) // While it is heard.
	return found, err
}

func TestHearingWritesOnceEachReportIsTraced(t *testing.T) {
	hearingTest(t, "one heard as another is traced showing at no time as nothing", func(t *testing.T, w *world) {
		during := &interrupted{Fake: w.fake}
		w.backend = during
		w.hear()
		agent := w.runs(work, 4242)
		w.reports(work, "state=idle")
		during.next = func() {
			time.Sleep(time.Millisecond)
			w.fake.Print(work, osc("state=blocked"))
			time.Sleep(time.Millisecond) // While it is heard.
		}
		w.fake.Print(work, osc("state=working"))
		for range 200 {
			settleFor(10 * time.Millisecond)
			if got := w.doing(work); got.Mark == agents.Shell {
				t.Fatalf("it shows as nothing; written = %+v", w.written()[work])
			}
		}
		w.assertMark(work, agents.Asking, agent)
	})

	hearingTest(t, "but not held up by one that reports without end", func(t *testing.T, w *world) {
		w.backend = &talking{Fake: w.fake, says: []string{"state=working", "state=blocked"}}
		w.add("quiet", 200)
		w.hear()
		w.runs(work, 4242)
		quiet := w.runs("quiet", 4343)
		w.reports(work, "state=idle")
		w.reports("quiet", "state=blocked")
		w.assertMark("quiet", agents.Asking, quiet)
	})

	hearingTest(t, "nor by one that can't be traced, which is written once", func(t *testing.T, w *world) {
		w.saved(nil, work, "quiet")
		w.add("quiet", 200)
		w.hear()
		w.fake.Fail(backendtest.OpSession, backend.ErrTimeout)
		if err := w.fake.Detach(t.Context(), work); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		w.runs(work, 4242)
		quiet := w.runs("quiet", 4343)
		w.reports(work, "state=blocked")
		first := w.stat()
		settleFor(10 * time.Second)
		if !os.SameFile(first, w.stat()) {
			t.Error("the file was written again with nothing changed")
		}

		w.fake.Print("quiet", osc("state=working"))
		settleFor(100 * time.Millisecond)
		w.assertMark("quiet", agents.Working, quiet)
	})
}

func TestHearingConnectsAgain(t *testing.T) {
	hearingTest(t, "at once when an open's take drops it, keeping what it heard", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, 4242)
		w.reports(work, "state=working")
		before := time.Now()

		if err := w.fake.Detach(t.Context(), work); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()

		if n, took := w.fake.Listeners(work), time.Since(before); n != 1 || took != 0 {
			t.Errorf("%d listeners %v after the drop, want 1 at once", n, took)
		}
		if held, err := backend.Held(t.Context(), w.fake, work); err != nil || held {
			t.Errorf("Held after the drop = %v, %v; want the take to find no terminal", held, err)
		}
		w.assertMark(work, agents.Working, agent)
		w.reports(work, "state=blocked")
		w.assertMark(work, agents.Asking, agent)
	})

	hearingTest(t, "waiting longer each time a session goes on dropping it, and at once again after one that lasts", func(t *testing.T, w *world) {
		w.backend = &dropping{Fake: w.fake}
		dropping := w.backend.(*dropping)
		dropping.drops.Store(true)
		w.hear()
		settleFor(20 * time.Second)
		tries := len(w.fake.CallsTo(backendtest.OpListen))
		if tries < 8 || tries > 20 {
			t.Errorf("%d tries in 20 seconds of drops, want several, ever further apart", tries)
		}
		settleFor(time.Minute)
		if more := len(w.fake.CallsTo(backendtest.OpListen)) - tries; more != 12 {
			t.Errorf("%d tries in the next minute, want one each 5 seconds", more)
		}

		dropping.drops.Store(false)
		settleFor(10 * time.Second)
		if err := w.fake.Detach(t.Context(), work); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if n := w.fake.Listeners(work); n != 1 {
			t.Errorf("%d listeners at once after a drop from one that lasted, want 1", n)
		}
	})

	hearingTest(t, "to another session made under the name, whose agent is its own", func(t *testing.T, w *world) {
		w.saved(nil, work)
		w.hear()
		w.runs(work, 4242)
		w.reports(work, "state=blocked:id=a")
		w.fake.Remove(work)
		w.exits(work, 4242)
		w.add(work, 101)
		settle()

		w.assertMark(work, agents.Shell, backend.Process{})
		agent := w.runs(work, 4343)
		w.reports(work, "state=idle")
		w.assertMark(work, agents.Waiting, agent)
	})
}

// late is a Fake that hands over its first listener only once it is released,
// however long before that it was asked for.
type late struct {
	*backendtest.Fake
	release chan struct{}
	asked   atomic.Bool
}

func (l *late) Listen(ctx context.Context, name string) (backend.Listening, error) {
	listening, err := l.Fake.Listen(ctx, name)
	if !l.asked.Swap(true) {
		<-l.release
	}
	return listening, err
}

func TestHearingAnEarStoppedAsItConnects(t *testing.T) {
	hearingTest(t, "takes nothing from the one that has its place", func(t *testing.T, w *world) {
		late := &late{Fake: w.fake, release: make(chan struct{})}
		w.backend = late
		w.hear()
		w.add(work, 101)
		settle()
		close(late.release)
		settle()

		agent := w.runs(work, 4242)
		w.reports(work, "state=working")
		w.assertMark(work, agents.Working, agent)
	})
}

func TestHearingASessionThatSaysWhichItIsLate(t *testing.T) {
	hearingTest(t, "what it heard till then is written once it does, and none of an earlier session's with it", func(t *testing.T, w *world) {
		w.saved(nil, work)
		w.hear()
		w.runs(work, 4242)
		w.reports(work, "state=blocked:id=a")
		w.exits(work, 4242)
		w.fake.Remove(work)
		time.Sleep(time.Second)
		w.add(work, 101)
		made, _ := w.fake.Held(work)
		w.fake.StopAnswering(work)
		settle()
		agent := w.runs(work, 4343)
		w.reports(work, "state=working")
		w.assertMark(work, agents.Shell, backend.Process{})

		w.fake.Add(made)
		settleFor(10 * time.Second)
		w.assertMark(work, agents.Working, agent)
	})
}

// interrupted is a Fake that runs next once, between finding the programs it is
// next asked for and saying what they are.
type interrupted struct {
	*backendtest.Fake
	next func()
}

func (i *interrupted) Foreground(sessions []backend.Session) (map[string][]backend.Process, error) {
	found, err := i.Fake.Foreground(sessions)
	if next := i.next; next != nil {
		i.next = nil
		next()
	}
	return found, err
}

// dropping is a Fake whose sessions, while drops is set, drop each listener as
// it begins to hear.
type dropping struct {
	*backendtest.Fake
	drops atomic.Bool
}

func (d *dropping) Listen(ctx context.Context, name string) (backend.Listening, error) {
	l, err := d.Fake.Listen(ctx, name)
	if d.drops.Load() {
		_ = d.Detach(ctx, name)
	}
	return l, err
}

func TestHearingWritesSparingly(t *testing.T) {
	hearingTest(t, "nothing while nothing changes", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4242)
		w.reports(work, "state=working")
		before := w.stat()
		for range 30 {
			w.reports(work, "state=working")
		}
		if after := w.stat(); !os.SameFile(before, after) {
			t.Error("the file was written again with nothing changed")
		}
	})

	hearingTest(t, "about once a second at most, the last of what was heard always", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, 4242)
		w.reports(work, "state=idle")
		writes, last := 0, w.stat()
		for i := range 1000 {
			w.fake.Print(work, osc([]string{"state=working", "state=blocked"}[i%2]))
			time.Sleep(10 * time.Millisecond)
			synctest.Wait()
			if info := w.stat(); !os.SameFile(last, info) {
				writes, last = writes+1, info
			}
		}
		if writes < 5 || writes > 11 {
			t.Errorf("%d writes in 10 seconds of changes, want about one a second", writes)
		}
		settle()
		w.assertMark(work, agents.Asking, agent)
	})

	hearingTest(t, "as it stops, whatever was heard since", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, 4242)
		w.reports(work, "state=working")
		w.fake.Print(work, osc("state=blocked"))
		synctest.Wait()
		w.fake.Print(work, osc("state=done"))
		synctest.Wait()

		w.stop()
		w.assertMark(work, agents.Waiting, agent)
	})

	hearingTest(t, "again once a write that failed can be made, warning once", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, 4242)
		if err := os.Chmod(w.dir, 0o500); err != nil {
			t.Fatal(err)
		}
		w.fake.Print(work, osc("state=working"))
		settleFor(10 * time.Second)
		w.sink.Records().WithMessage("what the agents are doing can't be written").Only(t, "one warning")

		if err := os.Chmod(w.dir, 0o700); err != nil {
			t.Fatal(err)
		}
		settle()
		w.assertMark(work, agents.Working, agent)
	})
}

func (w *world) stat() os.FileInfo {
	w.t.Helper()
	info, err := os.Stat(agents.Path(w.dir))
	if err != nil {
		w.t.Fatal(err)
	}
	return info
}

func TestHearingTakesUpWhatTheLastDaemonHeard(t *testing.T) {
	hearingTest(t, "of the same creation, as it was", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, 4242)
		w.reports(work, "state=working")
		w.reports(work, "state=blocked:id=a")
		want := w.assertMark(work, agents.Asking, agent)

		w.restarts()
		if got := w.assertMark(work, agents.Asking, agent); got != want {
			t.Errorf("after a restart it is %+v, want %+v as before", got, want)
		}
	})

	// What a program goes on to report counts as it would have with no restart.
	for _, tt := range []struct {
		name          string
		before, after []string
		want          agents.Mark
	}{
		{"a part that asked goes on", []string{"state=working", "state=blocked:id=a"}, []string{"state=working:id=a"}, agents.Working},
		{"a part that asked is done with", []string{"state=working", "state=blocked:id=a"}, []string{"state=working:id=a", "state=clear:id=a"}, agents.Working},
		{"a part that asked, of a program that says nothing for itself, goes on", []string{"state=blocked:id=a"}, []string{"state=working:id=a"}, agents.Working},
		{"it is done with", []string{"state=blocked:id=a", "state=idle:id=b"}, []string{"state=clear:id=a"}, agents.Waiting},
		{"what stands above it is done with", []string{"state=working", "state=blocked:id=a/b"}, []string{"state=clear:id=a"}, agents.Working},
		{"the program goes on as a part of it asks", []string{"state=working", "state=blocked:id=a"}, []string{"state=working"}, agents.Asking},
		{"a part is done as the program goes on", []string{"state=working"}, []string{"state=done:id=a"}, agents.Working},
		{"a part asks", []string{"state=working"}, []string{"state=blocked:id=a"}, agents.Asking},
	} {
		hearingTest(t, "from where it was: "+tt.name, func(t *testing.T, w *world) {
			for _, restart := range []bool{false, true} {
				w.hear()
				agent := w.runs(work, 4242)
				w.reports(work, "state=clear")
				for _, body := range tt.before {
					w.reports(work, body)
				}
				if restart {
					w.restarts()
				}
				for _, body := range tt.after {
					w.reports(work, body)
				}
				w.assertMark(work, tt.want, agent)
				w.stop()
			}
		})
	}

	hearingTest(t, "until another program speaks, whichever part of it does", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4242)
		w.reports(work, "state=blocked")
		w.restarts()
		w.exits(work, 4242)
		second := w.runs(work, 4343)
		w.reports(work, "state=working:id=a")

		w.assertMark(work, agents.Working, second)
	})

	hearingTest(t, "from when it began, though the program says it again", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, 4242)
		w.reports(work, "state=working")
		was := w.assertMark(work, agents.Working, agent)
		w.restarts()
		w.reports(work, "state=working")

		if got := w.assertMark(work, agents.Working, agent); got != was {
			t.Errorf("said again after a restart it is %+v, want %+v as before", got, was)
		}
	})

	// What isn't traced as a daemon ends is written beside the program before it,
	// which it may be no report of.
	for name, tt := range map[string]struct{ hinder, help func(w *world) }{
		"with the processes unread": {
			func(w *world) { w.fake.Fail(backendtest.OpForeground, errors.New("sysctl failed")) },
			func(w *world) { w.fake.Fail(backendtest.OpForeground, nil) },
		},
		"with the session yet to say which creation it is": {
			func(w *world) {
				w.fake.Fail(backendtest.OpSession, backend.ErrTimeout)
				if err := w.fake.Detach(w.t.Context(), work); err != nil {
					w.t.Fatal(err)
				}
				synctest.Wait()
			},
			func(w *world) { w.fake.Fail(backendtest.OpSession, nil) },
		},
	} {
		for _, before := range []string{"state=working", "state=blocked"} {
			hearingTest(t, "with a report it couldn't trace, "+name+", from one that said "+before, func(t *testing.T, w *world) {
				w.hear()
				first := w.runs(work, 4242)
				w.reports(work, before)
				w.exits(work, 4242)
				second := w.runs(work, 4343)
				tt.hinder(w)
				w.reports(work, "state=blocked")
				w.assertMark(work, agents.Shell, first)
				w.stop()

				tt.help(w)
				time.Sleep(time.Minute)
				w.hear()
				settle()
				w.assertMark(work, agents.Asking, second)
			})
		}
	}

	hearingTest(t, "with a report it couldn't trace, as the same program's when it is", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, 4242)
		w.reports(work, "state=idle")
		w.fake.Fail(backendtest.OpForeground, errors.New("sysctl failed"))
		w.reports(work, "state=blocked")
		w.assertMark(work, agents.Shell, agent)
		w.stop()
		w.fake.Fail(backendtest.OpForeground, nil)
		w.restarts()

		w.assertMark(work, agents.Asking, agent)
	})

	hearingTest(t, "with none, as the program's that made them, whichever is there now", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, 4242)
		another := w.runs(work, 4343)
		w.foreground(work, agent)
		w.reports(work, "state=working")
		w.foreground(work, another)
		w.restarts()

		w.assertMark(work, agents.Working, agent)
	})

	hearingTest(t, "with reports of two programs it couldn't trace, as the later one's", func(t *testing.T, w *world) {
		w.hear()
		w.fake.Fail(backendtest.OpForeground, errors.New("sysctl failed"))
		w.runs(work, 4242)
		w.reports(work, "state=working:id=a")
		w.exits(work, 4242)
		second := w.runs(work, 4343)
		w.reports(work, "state=idle")
		w.stop()
		w.fake.Fail(backendtest.OpForeground, nil)
		w.restarts()

		w.assertMark(work, agents.Waiting, second)
		if said := w.written()[work].Said; len(said) != 1 {
			t.Errorf("written = %+v, want nothing of the program that has gone", said)
		}
	})

	hearingTest(t, "of another creation, not at all", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4242)
		w.reports(work, "state=done")
		w.stop()
		w.fake.Remove(work)
		time.Sleep(time.Minute)
		w.add(work, 100)
		w.hear()
		settle()

		if got := w.written(); len(got) != 0 {
			t.Errorf("written = %+v, want nothing of the session that has gone", got)
		}
	})

	hearingTest(t, "from a file it can't read, nothing, saying so and writing it afresh", func(t *testing.T, w *world) {
		if err := os.WriteFile(agents.Path(w.dir), []byte(`{"version":9}`), 0o600); err != nil {
			t.Fatal(err)
		}
		w.hear()
		w.sink.Records().WithMessage("what the agents were doing is lost").Only(t, "a warning")
		settle()
		if held, err := agents.Load(w.dir); err != nil || len(held) != 0 {
			t.Errorf("Load = %+v, %v with nothing yet reported; want a file that reads, of nothing", held, err)
		}
		agent := w.runs(work, 4242)
		w.reports(work, "state=idle")
		w.assertMark(work, agents.Waiting, agent)
	})

	hearingTest(t, "with nothing heard ever, it makes no file", func(t *testing.T, w *world) {
		w.hear()
		w.fake.Remove(work)
		settleFor(10 * time.Second)
		w.stop()
		if _, err := os.Stat(agents.Path(w.dir)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stat = %v, want no file", err)
		}
	})
}

func TestHearingForgetsALookWithItsSession(t *testing.T) {
	hearingTest(t, "of one with no entry that doesn't run, and no other", func(t *testing.T, w *world) {
		w.saved(nil, "asleep")
		for _, name := range []string{work, "asleep", "gone"} {
			if err := state.Look(w.dir, name); err != nil {
				t.Fatal(err)
			}
		}
		w.hear()
		settleFor(10 * time.Second)

		for name, kept := range map[string]bool{work: true, "asleep": true, "gone": false} {
			if at, err := state.LookedAt(w.dir, name); err != nil || at.IsZero() == kept {
				t.Errorf("LookedAt(%s) = %v, %v; want it kept %v", name, at, err, kept)
			}
		}
	})
}

// secret is what no file and no line of the log may hold of a report.
const secret = "deploy-the-thing"

func TestHearingKeepsNoWordOfAReport(t *testing.T) {
	hearingTest(t, "in the file or the log, however it is sent", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4242)
		encoded := base64.StdEncoding.EncodeToString([]byte(secret))
		for _, body := range []string{
			"state=working:app=" + secret + ":title=" + encoded + ":msg=" + encoded + ":id=" + secret,
			"state=" + secret, "state=blocked:id=" + secret + "/" + secret, "state=done:msg=" + secret + "!", secret,
		} {
			w.reports(work, body)
		}
		w.stop()

		data, err := os.ReadFile(agents.Path(w.dir))
		if err != nil {
			t.Fatal(err)
		}
		kept := string(data)
		for _, r := range w.sink.Records() {
			kept += "\n" + fmt.Sprint(r)
		}
		for _, word := range []string{secret, encoded} {
			if strings.Contains(kept, word) {
				t.Errorf("what is kept holds %q: %s", word, kept)
			}
		}
	})
}

// Forty sessions, one of them printing without end, are each heard and written
// as they would be alone.
func TestHearingManySessions(t *testing.T) {
	hearingTest(t, "each is heard, one printing without end among them", func(t *testing.T, w *world) {
		want := map[string]agents.Mark{}
		for i := range 40 {
			name := fmt.Sprint("s", i)
			w.add(name, 1000+i)
			want[name] = []agents.Mark{agents.Waiting, agents.Working, agents.Waiting, agents.Asking}[i%4]
		}
		w.hear()
		for i := range 40 {
			w.runs(fmt.Sprint("s", i), 5000+i)
		}
		flood := strings.Repeat("output "+osc("state=working:id=x")+osc("state=napping"), 1000)
		for i := range 40 {
			w.fake.Print(work, flood)
			w.fake.Print(fmt.Sprint("s", i), osc([]string{"state=idle", "state=working", "state=done", "state=error"}[i%4]))
		}
		settle()

		got := map[string]agents.Mark{}
		for name := range want {
			got[name] = w.doing(name).Mark
		}
		if !maps.Equal(got, want) {
			t.Errorf("written = %v, want %v", got, want)
		}
	})
}

// A daemon that died leaves its socket, which nothing tells from a live one's
// but a call on it, and each call costs a read of every process.
func TestHearingListensAtASocketFileOnce(t *testing.T) {
	tries := func(w *world, name string) int {
		calls := w.fake.CallsTo(backendtest.OpListen)
		return len(slices.DeleteFunc(calls, func(c backendtest.Call) bool { return c.Name != name }))
	}

	hearingTest(t, "with no session behind it, until another is made under the name, which is heard at once", func(t *testing.T, w *world) {
		w.add("stale", 300)
		w.fake.Crash("stale")
		w.hear()
		settleFor(time.Minute)
		if n := tries(w, "stale"); n != 1 {
			t.Errorf("it tried %d times in a minute to hear at a socket with no session behind it, want once", n)
		}

		w.add("stale", 301)
		settleFor(300 * time.Millisecond)
		if n := w.fake.Listeners("stale"); n != 1 {
			t.Errorf("%d listeners a look after a session was made over the socket, want 1", n)
		}
	})

	hearingTest(t, "once its daemon has died", func(t *testing.T, w *world) {
		w.hear()
		w.fake.Crash(work)
		settleFor(time.Minute)

		if n := tries(w, work); n != 2 {
			t.Errorf("it listened %d times, want once while the session ran and once more to find it gone", n)
		}
	})

	hearingTest(t, "which holds no record once its entry has gone", func(t *testing.T, w *world) {
		w.saved(nil, work)
		w.hear()
		w.reports(work, "state=done")
		w.fake.Crash(work)
		settleFor(10 * time.Second)
		if _, ok := w.written()[work]; !ok {
			t.Error("its record went with its entry there, want it kept")
		}
		w.saved(nil)
		settleFor(10 * time.Second)

		if got, ok := w.written()[work]; ok {
			t.Errorf("its record = %+v with its socket all that is left of it, want it gone", got)
		}
	})

	hearingTest(t, "and at the one that takes its place while its daemon lives on", func(t *testing.T, w *world) {
		w.hear()
		w.add(work, 101)
		settleFor(300 * time.Millisecond)
		agent := w.runs(work, 4242)
		w.reports(work, "state=working")
		w.assertMark(work, agents.Working, agent)

		w.add(work, 102)
		w.foreground(work)
		settle()
		w.reports(work, "state=done")
		w.assertMark(work, agents.Waiting, backend.Process{})
	})

	hearingTest(t, "but again and again at one that turns it away, whose session may yet hear", func(t *testing.T, w *world) {
		held, _ := w.fake.Held(work)
		w.fake.TurnAway(work)
		w.hear()
		settleFor(time.Minute)
		w.fake.Add(held)
		settleFor(6 * time.Second)

		if n := w.fake.Listeners(work); n != 1 {
			t.Errorf("%d listeners once the session took connections again, want 1", n)
		}
	})
}

// A finish that somebody looked at must not hide the next, whoever's it is.
func TestHearingTellsOneFinishFromTheNext(t *testing.T) {
	// assertLater holds the session to have finished again since first.
	assertLater := func(w *world, first agents.Doing, program backend.Process) {
		w.t.Helper()
		if again := w.assertMark(work, agents.Waiting, program); !again.Since.After(first.Since) {
			w.t.Errorf("it finished at %v, want later than the %v of the finish before", again.Since, first.Since)
		}
	}

	hearingTest(t, "by another program", func(t *testing.T, w *world) {
		w.hear()
		first := w.runs(work, 4242)
		w.reports(work, "state=done")
		finished := w.assertMark(work, agents.Waiting, first)
		w.exits(work, 4242)
		second := w.runs(work, 4343)
		w.reports(work, "state=done")

		assertLater(w, finished, second)
	})

	hearingTest(t, "by another program, neither of them there by the time it was looked for", func(t *testing.T, w *world) {
		w.hear()
		w.reports(work, "state=done")
		finished := w.assertMark(work, agents.Waiting, backend.Process{})
		w.reports(work, "state=done")

		assertLater(w, finished, backend.Process{})
	})

	hearingTest(t, "by another part of a program that reports no more than its parts", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, 4242)
		w.reports(work, "state=idle:id=b")
		w.reports(work, "state=done:id=a")
		finished := w.assertMark(work, agents.Waiting, agent)
		w.reports(work, "state=done:id=b")

		assertLater(w, finished, agent)
	})

	for name, meanwhile := range map[string]func(w *world){
		"by the same program, with nothing heard between": func(*world) {},
		"by the same program, across a restart":           (*world).restarts,
	} {
		hearingTest(t, name, func(t *testing.T, w *world) {
			w.hear()
			agent := w.runs(work, 4242)
			w.reports(work, "state=done")
			finished := w.assertMark(work, agents.Waiting, agent)
			w.look(work)
			settleFor(time.Hour)
			meanwhile(w)
			if got := w.assertMark(work, agents.Waiting, agent); got != finished {
				t.Errorf("looked at, it is %+v, want %+v as before", got, finished)
			}
			w.reports(work, "state=done")

			assertLater(w, finished, agent)
		})
	}

	hearingTest(t, "but not from itself, once a part that asked meanwhile has its answer", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, 4242)
		w.reports(work, "state=done")
		finished := w.assertMark(work, agents.Waiting, agent)
		w.reports(work, "state=blocked:id=a")
		w.assertMark(work, agents.Asking, agent)
		w.reports(work, "state=clear:id=a")

		if again := w.assertMark(work, agents.Waiting, agent); again != finished {
			t.Errorf("it is %+v, want %+v as before", again, finished)
		}
	})
}

func TestHearingKeepsAFinishOfOneGoneUntilItIsLookedAt(t *testing.T) {
	for _, body := range []string{"state=clear:id=helper", "state=idle:id=helper", "state=working:id=helper"} {
		hearingTest(t, "though its program says "+body+" as it exits", func(t *testing.T, w *world) {
			w.hear()
			agent := w.runs(work, 4242)
			w.reports(work, "state=done")
			finished := w.assertMark(work, agents.Waiting, agent)
			// A report's rest leaves the next for the loop's next look, when the
			// program has gone.
			w.fake.Print(work, osc("state=idle:id=another"))
			synctest.Wait()
			w.fake.Print(work, osc(body))
			synctest.Wait()
			w.exits(work, 4242)
			settle()

			if got := w.assertMark(work, agents.Waiting, backend.Process{}); got != finished {
				t.Errorf("it is %+v, want %+v as before", got, finished)
			}
			w.look(work)
			w.assertMark(work, agents.Shell, backend.Process{})
		})
	}

	hearingTest(t, "outlasting what a later program says of its parts, but not of itself", func(t *testing.T, w *world) {
		w.hear()
		first := w.runs(work, 4242)
		w.reports(work, "state=done")
		finished := w.assertMark(work, agents.Waiting, first)
		w.exits(work, 4242)
		second := w.runs(work, 4343)
		w.reports(work, "state=idle:id=x")
		w.assertMark(work, agents.Waiting, second)
		w.exits(work, 4343)
		if got := w.assertMark(work, agents.Waiting, second); got != finished {
			t.Errorf("it is %+v, want %+v as before", got, finished)
		}

		third := w.runs(work, 4444)
		w.reports(work, "state=idle")
		w.assertMark(work, agents.Waiting, third)
		w.exits(work, 4444)
		w.assertMark(work, agents.Shell, third)
	})

	hearingTest(t, "after which a later program's parts speak for it", func(t *testing.T, w *world) {
		w.hear()
		// The one that runs on was there first, and hears nothing of the other.
		suspended := w.runs(work, 4242)
		w.reports(work, "state=working:id=a")
		w.runs(work, 4343)
		w.reports(work, "state=done")
		w.look(work)
		w.exits(work, 4343)
		w.foreground(work, suspended)
		w.reports(work, "state=working:id=a")

		w.assertMark(work, agents.Working, suspended)
	})
}

func TestHearingKeepsAnErrorUntilItIsLookedAt(t *testing.T) {
	// errs has the session's agent report an error, and holds it to asking.
	errs := func(w *world, pid int) (backend.Process, agents.Doing) {
		w.t.Helper()
		agent := w.runs(work, pid)
		w.reports(work, "state=error")
		return agent, w.assertMark(work, agents.Asking, agent)
	}

	for name, meanwhile := range map[string]func(w *world){
		"after its program has gone":                         func(*world) {},
		"after its program has gone, and a daemon's restart": (*world).restarts,
	} {
		hearingTest(t, name, func(t *testing.T, w *world) {
			w.hear()
			agent, erred := errs(w, 4242)
			w.exits(work, 4242)
			settle()
			meanwhile(w)

			if got := w.assertMark(work, agents.Asking, agent); got != erred {
				t.Errorf("it is %+v, want %+v as before", got, erred)
			}
			w.look(work)
			w.assertMark(work, agents.Shell, agent)
		})
	}

	hearingTest(t, "but goes on asking while its program runs", func(t *testing.T, w *world) {
		w.hear()
		agent, erred := errs(w, 4242)
		w.look(work)
		if got := w.assertMark(work, agents.Asking, agent); got != erred {
			t.Errorf("looked at, it is %+v, want %+v as before", got, erred)
		}
		w.exits(work, 4242)
		w.assertMark(work, agents.Shell, agent)
	})

	hearingTest(t, "met again since by a program still running, as it goes", func(t *testing.T, w *world) {
		w.hear()
		agent, erred := errs(w, 4242)
		w.look(work)
		settleFor(time.Hour)
		w.reports(work, "state=error")
		w.exits(work, 4242)
		w.restarts()

		if again := w.assertMark(work, agents.Asking, agent); !again.Since.After(erred.Since) {
			t.Errorf("it asks since %v, want later than the %v of the error looked at", again.Since, erred.Since)
		}
	})

	hearingTest(t, "whichever program nobody can name meets it", func(t *testing.T, w *world) {
		w.hear()
		w.reports(work, "state=error")
		seen := w.assertMark(work, agents.Asking, backend.Process{})
		w.look(work)
		w.assertMark(work, agents.Shell, backend.Process{})
		w.reports(work, "state=error")

		if again := w.assertMark(work, agents.Asking, backend.Process{}); !again.Since.After(seen.Since) {
			t.Errorf("it asks since %v, want later than the %v of the error looked at", again.Since, seen.Since)
		}
	})

	// As in a script that runs one agent after another, with nobody there.
	hearingTest(t, "or a later program speaks for itself", func(t *testing.T, w *world) {
		w.hear()
		_, erred := errs(w, 4242)
		w.exits(work, 4242)
		second := w.runs(work, 4343)
		w.reports(work, "state=working:id=a")
		if got := w.assertMark(work, agents.Asking, second); got != erred {
			t.Errorf("beside a part of the next, it is %+v, want %+v as before", got, erred)
		}

		w.reports(work, "state=working")
		w.assertMark(work, agents.Working, second)
		w.reports(work, "state=done")
		w.exits(work, 4343)
		w.assertMark(work, agents.Waiting, second)
	})
}

func TestHearingCountsWhatEachProgramHasBeenDoingFromItsOwnReport(t *testing.T) {
	hearingTest(t, "though the one before was doing the same", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4242)
		w.reports(work, "state=working")
		w.exits(work, 4242)
		second := w.runs(work, 4343)
		before := time.Now()
		w.reports(work, "state=working")

		if r := w.assertMark(work, agents.Working, second); !r.Since.Equal(before) {
			t.Errorf("it has worked since %v, want %v, when it said so", r.Since, before)
		}
	})

	hearingTest(t, "and from the first, though it says so twice before it is looked for", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4242)
		w.reports(work, "state=working")
		// The rest after one report leaves the next for the loop's next look.
		w.fake.Print(work, osc("state=idle:id=a"))
		synctest.Wait()
		w.exits(work, 4242)
		second := w.runs(work, 4343)
		before := time.Now()
		for range 2 {
			w.fake.Print(work, osc("state=working"))
			time.Sleep(10 * time.Millisecond)
		}
		settle()

		if r := w.assertMark(work, agents.Working, second); !r.Since.Equal(before) {
			t.Errorf("it has worked since %v, want %v, when it first said so", r.Since, before)
		}
	})
}

func TestHearingCountsNothingOfAProgramThatHasGone(t *testing.T) {
	hearingTest(t, "against the finish of one since, itself gone before it was looked for", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4242)
		w.reports(work, "state=blocked:id=a")
		w.exits(work, 4242)
		w.reports(work, "state=done")

		w.assertMark(work, agents.Waiting, backend.Process{})
		if said := w.written()[work].Said; len(said) != 1 {
			t.Errorf("written = %+v, want nothing of the program killed", said)
		}
	})

	hearingTest(t, "against one that ran before it, and speaks again", func(t *testing.T, w *world) {
		w.hear()
		suspended := w.runs(work, 4242)
		w.reports(work, "state=idle")
		w.runs(work, 4343)
		w.reports(work, "state=blocked:id=a")
		w.exits(work, 4343)
		w.foreground(work, suspended)
		w.reports(work, "state=working")

		w.assertMark(work, agents.Working, suspended)
	})
}
