package cmd

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/programstatus"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/sessionindex"
)

func reported(body string) string { return "\x1b]7501;" + body + "\x1b\\" }

// Whatever hearing the sessions, recording their projects and following the folders
// that move cost, the daemon's own work goes on at its own pace, its flush included.
// Only then is the hearing waited for, a moment, for the last of what it heard. A
// project left unrecorded or a folder left behind is found the next time, so nothing
// waits for either.
func TestDaemonNeverWaitsOnWhatRunsBesideItsLoop(t *testing.T) {
	for _, tc := range []struct {
		name string
		// beside is each job, until it ends.
		beside func(ctx context.Context, release <-chan struct{})
		ends   time.Duration
	}{
		{"none ever ending", func(_ context.Context, release <-chan struct{}) { <-release }, lastHearing},
		{"all ending with it", func(ctx context.Context, _ <-chan struct{}) { <-ctx.Done() }, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { runBeside(t, tc.beside, tc.ends) })
		})
	}
}

// runBeside runs a daemon whose hearing, whose recording of projects and whose
// following of folders are each beside, and holds it to its pace and to ending within
// ends of its signal.
func runBeside(t *testing.T, beside func(context.Context, <-chan struct{}), ends time.Duration) {
	flushed := time.Time{}
	s := &fakeSaver{onFlush: func(context.Context) (saver.Result, error) {
		flushed = time.Now()
		return saver.Result{}, nil
	}}
	deps, fake := newTestDaemon(t, s)
	// The test ends with the goroutines, which a real daemon's exit ends.
	release := make(chan struct{})
	defer close(release)
	var began atomic.Int32
	job := func(ctx context.Context) { began.Add(1); beside(ctx, release) }
	deps.Hear, deps.RecordProjects, deps.FollowFolders = job, job, job
	ticks, signals := make(chan time.Time), make(chan os.Signal, 1)
	deps.Ticks, deps.Signals = ticks, signals
	loop := startLoop(t, deps)

	for n := range 11 {
		ticks <- second(n)
	}
	synctest.Wait()
	if n := began.Load(); n != 3 {
		t.Errorf("%d jobs began beside the loop, want all three", n)
	}
	if polls, _ := s.counts(); polls != 3 {
		t.Errorf("%d polls in 11 ticks, want 3", polls)
	}
	if checks := len(fake.CallsTo(backendtest.OpSession)); checks != 11 {
		t.Errorf("%d self-checks in 11 ticks, want 11", checks)
	}

	signalled := time.Now()
	signals <- syscall.SIGTERM
	if err := loop.awaitReturn(t, time.Minute); err != nil {
		t.Errorf("runLoop = %v, want nil", err)
	}
	if !flushed.Equal(signalled) {
		t.Errorf("the flush began %s after the signal, want at once", flushed.Sub(signalled))
	}
	if took := time.Since(signalled); took != ends {
		t.Errorf("the daemon ended %s after its signal, want %s", took, ends)
	}
}

func TestDaemonHearsItsSessions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		deps, fake := newTestDaemon(t, &fakeSaver{})
		deps.Hear = hearSessions(deps.Dir, fake)
		signals := make(chan os.Signal, 1)
		deps.Signals = signals
		self, err := proctable.Read(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		// Seen from the test's clock this process is yet to start, so the
		// report's program is one from before it.
		agent := backend.Process{PID: self.PID, Started: time.Now().Add(-time.Minute)}
		made := userSession("api-x7Kd9a", 41)
		fake.Add(made)
		fake.Add(userSession("kept", 42))
		fake.SetForeground(made.Name, agent)
		saveIndex(t, deps.Dir, sessionindex.Entry{Name: "kept", CreatedAt: made.Created})
		loop := startLoop(t, deps)
		synctest.Wait()

		if n := fake.Listeners(saver.SessionName); n != 0 {
			t.Errorf("%d listeners on Portal's own session, want none", n)
		}
		fake.Print(made.Name, reported("state=working"))
		fake.Print("kept", reported("state=done"))
		synctest.Wait()
		signals <- syscall.SIGTERM
		if err := loop.awaitReturn(t, time.Minute); err != nil {
			t.Fatalf("runLoop = %v", err)
		}

		// The last of what was heard is written by the time the daemon ends.
		records, err := agents.Load(deps.Dir)
		if err != nil {
			t.Fatal(err)
		}
		if r, ok := records.Of(made.Name, made.Created, made.PID); !ok || len(r.Said) != 1 || r.Said[0].State != programstatus.Working || !r.Program.Same(agent) {
			t.Errorf("%s = %+v, %v; want it working, by %+v", made.Name, r, ok, agent)
		}
		if r := records["kept"]; len(r.Said) != 1 || r.Said[0].State != programstatus.Done {
			t.Errorf("kept = %+v, want it done", r)
		}
	})
}

// A session's record goes with its entry in the index.
func TestDaemonForgetsWhatASessionGoneWasDoing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		deps, fake := newTestDaemon(t, &fakeSaver{})
		signals := make(chan os.Signal, 1)
		deps.Signals, deps.Hear = signals, hearSessions(deps.Dir, fake)
		for _, name := range []string{"asleep", "killed"} {
			made := userSession(name, 41)
			fake.Add(made)
			saveIndexed(t, deps.Dir, made)
		}
		loop := startLoop(t, deps)
		synctest.Wait()
		fake.Print("asleep", reported("state=done"))
		fake.Print("killed", reported("state=done"))
		time.Sleep(2 * time.Second)

		fake.Remove("asleep")
		fake.Remove("killed")
		if _, err := sessionindex.Update(deps.Dir, "cli", func(idx *sessionindex.Index) error {
			idx.Remove("killed")
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Second)
		signals <- syscall.SIGTERM
		_ = loop.awaitReturn(t, time.Minute)

		data, err := os.ReadFile(agents.Path(deps.Dir))
		if err != nil {
			t.Fatal(err)
		}
		if kept := string(data); !strings.Contains(kept, `"asleep"`) || strings.Contains(kept, `"killed"`) {
			t.Errorf("the states file = %s, want asleep's record kept and killed's gone", kept)
		}
	})
}

// saveIndexed claims an entry for s in the index of dir.
func saveIndexed(t *testing.T, dir string, s backend.Session) {
	t.Helper()
	if _, err := sessionindex.Update(dir, "cli", func(idx *sessionindex.Index) error {
		_, err := idx.Claim(s.Name, s.Dir, s.Created, s.PID, claimRule(dir, acceptName))
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
