package cmd

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/saverhost"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/snooze"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

const takenSession = "api-x7Kd9a"

// takeAt is where the tests' takes say a session went, from the environment
// they pin.
const takeAt = "SSH from 192.0.2.20"

// aTerminal is a zmx attach on a terminal, as the process table shows one.
var aTerminal = []backend.ClientProcess{{PID: 4242, Env: []string{"ZMX_DIR=/tmp/zx-open-test"}}}

// aLeader is the tracked environment zmx answers for a client leading a
// session: a variable it tracks that the client's environment lacks, as a
// raw zmx attach on zmx's default list answers.
var aLeader = backend.ClientEnv{{Name: "SSH_CONNECTION", Unset: true}}

// terminalOn is a Fake holding name with a terminal attached. A detach leaves
// its process listed a moment, as zmx attach takes a moment to exit, though it
// is attached no more.
func terminalOn(name string) *backendtest.Fake {
	f := backendtest.New(backend.Session{Name: name})
	f.SetAttachClients(name, aTerminal)
	f.SetAttached(name, 1)
	return f
}

// terminalsOn is how many terminals are attached to the session.
func terminalsOn(t *testing.T, b backend.Backend, name string) int {
	t.Helper()
	attached, err := b.Attached()
	if err != nil {
		t.Fatalf("Attached = %v", err)
	}
	return attached[name].Seen
}

// reconnecting is a Fake whose terminal connects again after each of its
// first detaches, as one still on its way to the session when a take
// detached its clients does.
type reconnecting struct {
	*backendtest.Fake
	// again counts the detaches the terminal comes back after; forever, it
	// always comes back.
	again   int
	forever bool
}

func (b *reconnecting) Detach(ctx context.Context, name string) error {
	if err := b.Fake.Detach(ctx, name); err != nil {
		return err
	}
	if b.forever || b.again > 0 {
		b.again--
		b.SetAttached(name, 1)
	}
	return nil
}

// takingConnector is a connector whose take reads b and asks runners, waiting
// up to wait for the session to be alone.
func takingConnector(b backend.Backend, runners *runnersFake, wait time.Duration) attachConnector {
	return attachConnector{cmd: contextCommand(), backend: b, runners: runners, takeWait: wait}
}

// takeThenAttach has c take name, failing the test unless the attach goes
// ahead.
func takeThenAttach(t *testing.T, c attachConnector, name string) {
	t.Helper()
	if _, err := c.take(context.Background(), name); err != nil {
		t.Errorf("take = %v, want the attach going ahead", err)
	}
}

// pinWhere pins the environment a take reads where the session went from.
func pinWhere(t *testing.T) {
	t.Helper()
	t.Setenv("SSH_CONNECTION", "192.0.2.20 52144 192.0.2.5 22")
}

func detaches(f *backendtest.Fake) int { return len(f.CallsTo(backendtest.OpDetach)) }

func TestTake(t *testing.T) {
	t.Run("a runner on the session lets it go, and nothing is detached", func(t *testing.T) {
		pinWhere(t)
		fake := terminalOn(takenSession)
		runners := &runnersFake{onTake: func(session string) (int, error) {
			fake.SetAttached(session, 0)
			return 1, nil
		}}

		takeThenAttach(t, takingConnector(fake, runners, takeWait), takenSession)

		if want := []takeCall{{takenSession, takeAt}}; !slices.Equal(runners.takes, want) {
			t.Errorf("takes = %v, want %v", runners.takes, want)
		}
		if n := detaches(fake); n != 0 {
			t.Errorf("detached %d times, want none", n)
		}
	})

	// A signpost up in a terminal the session left says where it is from the record,
	// though nothing held the session as it was taken.
	t.Run("where the session goes is recorded under the lock, before anything is asked to let it go", func(t *testing.T) {
		pinWhere(t)
		fake := backendtest.New(backend.Session{Name: takenSession})
		runners := &runnersFake{}
		runners.onRecord = func() {
			if len(runners.locked) != 1 || len(runners.takes) != 0 || detaches(fake) != 0 {
				t.Errorf("recorded with the lock taken %d times, %d asked and %d detached; want it held, and neither yet", len(runners.locked), len(runners.takes), detaches(fake))
			}
		}

		takeThenAttach(t, takingConnector(fake, runners, takeWait), takenSession)

		if want := []takeCall{{takenSession, takeAt}}; !slices.Equal(runners.records, want) {
			t.Errorf("recorded %v, want %v", runners.records, want)
		}
	})

	for _, tc := range []struct {
		name   string
		onTake func(string) (int, error)
	}{
		{"a runner refusing leaves the session to the backend's detach", func(string) (int, error) {
			return 0, errors.New("no runner on api-x7Kd9a let it go")
		}},
		{"a raw zmx client, no runner to ask, is detached by the backend", nil},
		{"a runner that lets go while its client lingers is detached by the backend too", func(string) (int, error) { return 1, nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pinWhere(t)
			fake := terminalOn(takenSession)
			runners := &runnersFake{onTake: tc.onTake}

			takeThenAttach(t, takingConnector(fake, runners, takeWait), takenSession)

			if n := detaches(fake); n != 1 {
				t.Errorf("detached %d times, want once", n)
			}
		})
	}

	for _, tc := range []struct {
		name string
		fake func() *backendtest.Fake
	}{
		{"a session with nothing attached", func() *backendtest.Fake { return backendtest.New(backend.Session{Name: takenSession}) }},
		{"a session the daemon's listener alone is connected to", func() *backendtest.Fake {
			f := backendtest.New(backend.Session{Name: takenSession})
			if _, err := f.Listen(context.Background(), takenSession); err != nil {
				t.Fatalf("Listen = %v", err)
			}
			return f
		}},
		{"a session a zmx attach zmx switched elsewhere still names", func() *backendtest.Fake {
			f := backendtest.New(backend.Session{Name: takenSession})
			f.SetAttachClients(takenSession, aTerminal)
			return f
		}},
	} {
		t.Run(tc.name+" is not detached", func(t *testing.T) {
			fake := tc.fake()
			runners := &runnersFake{}

			takeThenAttach(t, takingConnector(fake, runners, takeWait), takenSession)

			if n := detaches(fake); n != 0 {
				t.Errorf("detached %d times, want none", n)
			}
		})
	}

	t.Run("a client zmx switched onto the session holds the one it leads, and not the one its process still names", func(t *testing.T) {
		pinWhere(t)
		const left = "blog-c3d4"
		fake := backendtest.New(backend.Session{Name: left}, backend.Session{Name: takenSession})
		fake.SetAttachClients(left, aTerminal)
		fake.SetLeaderEnv(takenSession, aLeader)
		runners := &runnersFake{}
		c := takingConnector(fake, runners, takeWait)

		takeThenAttach(t, c, left)
		if n := detaches(fake); n != 0 {
			t.Errorf("taking %s, the session it left: detached %d times, want none", left, n)
		}

		takeThenAttach(t, c, takenSession)
		if n := detaches(fake); n != 1 {
			t.Errorf("taking %s, which it leads: detached %d times, want once", takenSession, n)
		}
	})

	t.Run("a leader it can't read leaves the judgement to the process table", func(t *testing.T) {
		fake := terminalOn(takenSession)
		fake.Fail(backendtest.OpLeaderEnv, backend.ErrTimeout)

		takeThenAttach(t, takingConnector(fake, &runnersFake{}, takeWait), takenSession)

		if n := detaches(fake); n != 1 {
			t.Errorf("detached %d times, want once for the terminal the table shows", n)
		}
	})

	t.Run("a leader it can't read, and no terminal the table shows, detaches nothing, saying so", func(t *testing.T) {
		sink := logtest.Install(t)
		fake := backendtest.New(backend.Session{Name: takenSession})
		fake.Fail(backendtest.OpLeaderEnv, backend.ErrTimeout)

		takeThenAttach(t, takingConnector(fake, &runnersFake{}, takeWait), takenSession)

		if n := detaches(fake); n != 0 {
			t.Errorf("detached %d times, want nothing done on what it can't tell", n)
		}
		rec := sink.Records().Matching("attach", "take failed").AtExactLevel(slog.LevelWarn).Only(t, "the read's warning")
		if detail := rec.AttrString(t, "detail"); detail != "read" {
			t.Errorf("detail = %q, want read", detail)
		}
	})

	t.Run("Portal's own session is never taken", func(t *testing.T) {
		fake := terminalOn("_portal-saver")
		runners := &runnersFake{}

		takeThenAttach(t, takingConnector(fake, runners, takeWait), "_portal-saver")

		if len(runners.takes) != 0 || len(runners.locked) != 0 || len(fake.Calls()) != 0 {
			t.Errorf("takes %v, locked %v, backend calls %v; want the session untouched", runners.takes, runners.locked, fake.Calls())
		}
	})

	t.Run("a terminal that connects after the detach is detached again before the wait ends", func(t *testing.T) {
		b := &reconnecting{Fake: terminalOn(takenSession), again: 1}

		takeThenAttach(t, takingConnector(b, &runnersFake{}, takeWait), takenSession)

		if n := detaches(b.Fake); n != 2 {
			t.Errorf("detached %d times, want again for the terminal that came back", n)
		}
		if n := terminalsOn(t, b, takenSession); n != 0 {
			t.Errorf("the take returned with %d terminals still on the session", n)
		}
	})

	t.Run("past its bound it gives up, saying so", func(t *testing.T) {
		sink := logtest.Install(t)
		b := &reconnecting{Fake: terminalOn(takenSession), forever: true}
		const wait = 30 * time.Millisecond

		start := time.Now()
		takeThenAttach(t, takingConnector(b, &runnersFake{}, wait), takenSession)

		if took := time.Since(start); took < wait || took > time.Second {
			t.Errorf("the take took %s, want it giving up once %s had passed", took, wait)
		}
		rec := sink.Records().Matching("attach", "take failed").AtExactLevel(slog.LevelWarn).Only(t, "the wait's warning")
		if detail := rec.AttrString(t, "detail"); detail != "wait" {
			t.Errorf("detail = %q, want wait", detail)
		}
		if err := rec.ErrorAttr(t, "error"); !errors.Is(err, errNotAlone) {
			t.Errorf("error = %v, want a terminal still holding the session", err)
		}
	})

	for _, tc := range []struct {
		name, detail string
		fail         func(*backendtest.Fake, *runnersFake)
	}{
		{"terminals it can't read", "read", func(f *backendtest.Fake, _ *runnersFake) {
			f.Fail(backendtest.OpAttached, backend.ErrUnreadableClient)
		}},
		{"a record it can't write", "record", func(_ *backendtest.Fake, r *runnersFake) { r.recordErr = errors.New("disk full") }},
		{"a detach that fails", "detach", func(f *backendtest.Fake, _ *runnersFake) { f.Fail(backendtest.OpDetach, backend.ErrTimeout) }},
		{"a take lock it can't have", "lock", func(_ *backendtest.Fake, r *runnersFake) { r.lockErr = errors.New("lock held past the bound") }},
	} {
		t.Run(tc.name+" is logged", func(t *testing.T) {
			sink := logtest.Install(t)
			fake := terminalOn(takenSession)
			runners := &runnersFake{}
			tc.fail(fake, runners)

			takeThenAttach(t, takingConnector(fake, runners, 30*time.Millisecond), takenSession)

			got := sink.Records().Matching("attach", "take failed").AtExactLevel(slog.LevelWarn)
			if len(got) == 0 || got[0].AttrString(t, "detail") != tc.detail {
				t.Errorf("take warnings = %v, want the first saying %s", got, tc.detail)
			}
		})
	}

	t.Run("terminals it can't read detach nothing", func(t *testing.T) {
		fake := terminalOn(takenSession)
		fake.Fail(backendtest.OpAttached, backend.ErrUnreadableClient)
		runners := &runnersFake{}

		takeThenAttach(t, takingConnector(fake, runners, takeWait), takenSession)

		if n := detaches(fake); n != 0 {
			t.Errorf("detached %d times, want none of what it can't see", n)
		}
	})

	t.Run("a take that fails still attaches", func(t *testing.T) {
		fake, rec := stageAttach(t, takenSession)
		fake.Fail(backendtest.OpAttached, backend.ErrUnreadableClient)
		rec.runners.lockErr = errors.New("lock held past the bound")

		if err := openSession(contextCommand(), takenSession); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		rec.onlyRun(t)
	})
}

// zmx attach makes a session of a name it doesn't hold, so an attach must not
// follow a take that learns its session has ended.
func TestTake_ASessionGoneIsNotAttached(t *testing.T) {
	for _, tc := range []struct {
		name string
		// ends has the session end part-way through its take.
		ends func(*backendtest.Fake, *runnersFake)
	}{
		{"as the runners on it are asked", func(f *backendtest.Fake, r *runnersFake) {
			r.onTake = func(string) (int, error) { f.Remove(takenSession); return 0, nil }
		}},
		{"before its clients are detached", func(f *backendtest.Fake, r *runnersFake) {
			f.SetLeaderEnv(takenSession, aLeader)
			r.onRecord = func() { f.Remove(takenSession) }
		}},
		{"while the take waits to have it alone", func(f *backendtest.Fake, r *runnersFake) {
			f.SetLeaderEnv(takenSession, aLeader)
			f.Fail(backendtest.OpDetach, backend.ErrTimeout)
			r.onRecord = func() { f.Remove(takenSession) }
		}},
	} {
		t.Run("ended "+tc.name+", it ends the command that named it, saying so", func(t *testing.T) {
			fake, rec := stageAttach(t, takenSession)
			tc.ends(fake, &rec.runners)

			if err := openSession(contextCommand(), takenSession); err == nil || err.Error() != "No session found: "+takenSession {
				t.Errorf("openSession = %v, want the session gone, worded as kill words it", err)
			}
			rec.assertNone(t)
			if n := rec.runners.unlocks.Load(); len(rec.runners.locked) != 1 || n != 1 {
				t.Errorf("held %v, released %d; want the take lock let go", rec.runners.locked, n)
			}
		})
	}

	t.Run("ended before a pick is attached, it brings the picker back, saying so", func(t *testing.T) {
		const picked = "blog-c3d4"
		fake, rec := stageAttach(t, takenSession, picked)
		rec.answer(outcome(attachkeys.Detach))
		rec.runners.onTake = func(session string) (int, error) {
			if session == picked {
				fake.Remove(picked)
			}
			return 0, nil
		}
		picker := stagePicker(t, picked)

		if err := openSession(contextCommand(), takenSession); err != nil {
			t.Fatalf("openSession = %v, want the picker", err)
		}
		if want := []string{"", "No session found: " + picked}; !slices.Equal(picker.failed, want) {
			t.Errorf("the pickers open to tell %q, want %q", picker.failed, want)
		}
		if want := []string{takenSession}; !slices.Equal(ranSessions(rec), want) {
			t.Errorf("attached %q, want %q alone", ranSessions(rec), want)
		}
	})
}

func TestTake_BeforeEveryAttach(t *testing.T) {
	t.Run("the session is taken, and alone, before the attach begins", func(t *testing.T) {
		fake := terminalOn(takenSession)
		b := &reconnecting{Fake: fake, again: 1}
		withBootstrapDeps(t, BootstrapDeps{})
		withBackendDeps(t, BackendDeps{Backend: b})
		rec := &attachRecorder{}
		withOpenDeps(t, OpenDeps{Execer: rec, Runner: rec.Run, Runners: &rec.runners})
		rec.answer(runResult{ended: func() {
			if n := terminalsOn(t, fake, takenSession); len(rec.runners.takes) != 1 || detaches(fake) != 2 || n != 0 {
				t.Errorf("at the attach: takes %v, %d detaches, %d terminals; want the take done", rec.runners.takes, detaches(fake), n)
			}
		}})

		if err := openSession(contextCommand(), takenSession); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		rec.onlyRun(t)
	})

	t.Run("each attach of the loop takes its session", func(t *testing.T) {
		_, rec := stageAttach(t, takenSession, "blog-c3d4")
		rec.answer(runResult{out: runner.Outcome{Switch: "blog-c3d4"}})

		if err := openSession(contextCommand(), takenSession); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if got := rec.runners.takes; len(got) != 2 || got[0].session != takenSession || got[1].session != "blog-c3d4" {
			t.Errorf("takes = %v, want each attached session taken as it attached", got)
		}
	})
}

// Two takes at once must leave the later one's attach alone on the session,
// so each holds the take lock from its first ask until its attach leads.
func TestTake_Lock(t *testing.T) {
	t.Run("the session's own is taken before the take's first ask", func(t *testing.T) {
		_, rec := stageAttach(t, takenSession)
		var asked []string
		rec.runners.onTake = func(string) (int, error) { asked = slices.Clone(rec.runners.locked); return 0, nil }

		if err := openSession(contextCommand(), takenSession); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if want := []string{takenSession}; !slices.Equal(asked, want) {
			t.Errorf("the take asked with locks %v held, want %v's held first", asked, want)
		}
	})

	t.Run("it is held through the attach's start, and released once the attach leads", func(t *testing.T) {
		_, rec := stageAttach(t, takenSession)
		var leading atomic.Bool
		rec.runners.confirm = func(context.Context) error {
			if leading.Load() {
				return nil
			}
			return errors.New("another client leads")
		}
		rec.answer(runResult{ended: func() {
			time.Sleep(3 * takePoll)
			if n := rec.runners.unlocks.Load(); n != 0 {
				t.Errorf("released %d times before the attach led, want held", n)
			}
			leading.Store(true)
			if !harnesstest.PollUntil(t, time.Second, takePoll, func() bool { return rec.runners.unlocks.Load() == 1 }) {
				t.Error("the lock was held on once the attach led")
			}
		}})

		if err := openSession(contextCommand(), takenSession); err != nil {
			t.Fatalf("openSession: %v", err)
		}
	})

	t.Run("it is released as the attach ends, led or not", func(t *testing.T) {
		_, rec := stageAttach(t, takenSession)
		rec.runners.confirm = func(context.Context) error { return errors.New("another client leads") }

		if err := openSession(contextCommand(), takenSession); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if n := rec.runners.unlocks.Load(); len(rec.runners.locked) != 1 || n != 1 {
			t.Errorf("held %v, released %d; want once each", rec.runners.locked, n)
		}
	})

	t.Run("it is released before an exec takes the attach's place", func(t *testing.T) {
		_, rec := stageAttach(t, takenSession)
		rec.answer(runResult{err: runner.ErrNoTerminal})

		if err := openSession(contextCommand(), takenSession); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if len(rec.execs) != 1 || rec.releasedAtExec != 1 {
			t.Errorf("execs %d, with %d locks released as it ran; want the lock let go first, since an exec never returns to release it", len(rec.execs), rec.releasedAtExec)
		}
	})

	t.Run("its wait outlasts another take's longest hold", func(t *testing.T) {
		hold := runnerreg.AskBound() + saverhost.ReadCeiling + saverhost.DetachCeiling + 2*takeWait
		if got := takeLockWait(); got <= hold {
			t.Errorf("takeLockWait() = %s, want past the %s a take holds its lock for at most: its asks, its first read, its detach, and its two waits", got, hold)
		}
	})

	// An attach that went on while a snooze held the lock could reach the
	// session as it ended, and zmx would make a new one of its name.
	t.Run("its wait outlasts a snooze's longest hold", func(t *testing.T) {
		if got := takeLockWait(); got <= snooze.Hold() {
			t.Errorf("takeLockWait() = %s, want past the %s a snooze holds its lock for at most", got, snooze.Hold())
		}
	})

	t.Run("an attach that never leads releases it past the bound, saying so", func(t *testing.T) {
		sink := logtest.Install(t)
		release := func() {}
		released := make(chan struct{})
		c := takingConnector(backendtest.New(), &runnersFake{}, 30*time.Millisecond)

		go func() {
			defer close(released)
			c.awaitLead(context.Background(), takenSession, func(context.Context) error { return errors.New("another client leads") }, release)
		}()

		select {
		case <-released:
		case <-time.After(time.Second):
			t.Fatal("the lock was held past the bound")
		}
		rec := sink.Records().Matching("attach", "take failed").AtExactLevel(slog.LevelWarn).Only(t, "the lead's warning")
		if detail := rec.AttrString(t, "detail"); detail != "lead" {
			t.Errorf("detail = %q, want lead", detail)
		}
	})
}

func TestTake_Landing(t *testing.T) {
	t.Run("a take from elsewhere opens the picker on the taken screen, saying where", func(t *testing.T) {
		_, rec := stageAttach(t, takenSession)
		rec.answer(runResult{out: runner.Outcome{Taken: true, By: takeAt}})
		picker := stagePicker(t)

		if err := openSession(contextCommand(), takenSession); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if want := []tui.Signpost{{Session: takenSession, By: takeAt}}; !slices.Equal(picker.signposts, want) {
			t.Errorf("picker landings = %+v, want %+v", picker.signposts, want)
		}
	})

	t.Run("a drop with the session live is a take, where it went read from the record since the attach began", func(t *testing.T) {
		sink := logtest.Install(t)
		_, rec := stageAttach(t, takenSession)
		var taking, attaching time.Time
		rec.runners.onTake = func(string) (int, error) { taking = time.Now(); return 0, nil }
		rec.runners.takenBy = takeAt
		rec.answer(runResult{out: runner.Outcome{Dropped: true}, ended: func() { attaching = time.Now() }})
		picker := stagePicker(t)

		if err := openSession(contextCommand(), takenSession); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if want := []tui.Signpost{{Session: takenSession, By: takeAt}}; !slices.Equal(picker.signposts, want) {
			t.Errorf("picker landings = %+v, want %+v", picker.signposts, want)
		}
		if since := rec.runners.takenSince; len(since) != 1 || !since[0].After(taking) || since[0].After(attaching) {
			t.Errorf("read the record since %v, want after this attach's own take at %v and by the attach at %v", since, taking, attaching)
		}
		assertDropJudged(t, sink, "taken", dropRecorded)
	})

	for _, tc := range []struct {
		name string
		// after runs as the attach ends.
		after func(*backendtest.Fake)
	}{
		{"another terminal holds the session", func(f *backendtest.Fake) {
			f.SetAttached(takenSession, 1)
		}},
		{"a client zmx switched onto the session from another leads it", func(f *backendtest.Fake) {
			f.SetLeaderEnv(takenSession, aLeader)
		}},
	} {
		t.Run("a drop with no record lands on the screen, saying no more, while "+tc.name, func(t *testing.T) {
			sink := logtest.Install(t)
			fake, rec := stageAttach(t, takenSession)
			rec.answer(runResult{out: runner.Outcome{Dropped: true}, ended: func() { tc.after(fake) }})
			picker := stagePicker(t)

			if err := openSession(contextCommand(), takenSession); err != nil {
				t.Fatalf("openSession: %v", err)
			}
			if want := []tui.Signpost{{Session: takenSession}}; !slices.Equal(picker.signposts, want) {
				t.Errorf("picker landings = %+v, want %+v", picker.signposts, want)
			}
			assertDropJudged(t, sink, "taken", dropHeld)
		})
	}

	for _, tc := range []struct {
		name string
		why  dropWhy
		// after runs as the attach ends.
		after func(*backendtest.Fake)
	}{
		{"with no record and no other terminal on the session, as after a detach typed in it", dropUnheld, func(*backendtest.Fake) {}},
		{"with the session gone, its end", dropEnded, func(f *backendtest.Fake) { f.Remove(takenSession) }},
		{"the backend can't judge", dropUnjudged, func(f *backendtest.Fake) { f.Fail(backendtest.OpExists, backend.ErrTimeout) }},
		{"whose terminals can't be read", dropUnjudged, func(f *backendtest.Fake) {
			f.Fail(backendtest.OpAttached, backend.ErrUnreadableClient)
		}},
	} {
		t.Run("a drop "+tc.name+" exits 0 to the shell", func(t *testing.T) {
			sink := logtest.Install(t)
			fake, rec := stageAttach(t, takenSession)
			rec.answer(runResult{out: runner.Outcome{Dropped: true}, ended: func() { tc.after(fake) }})
			picker := stagePicker(t)

			if err := openSession(contextCommand(), takenSession); err != nil {
				t.Errorf("openSession = %v, want nil", err)
			}
			if len(picker.signposts) != 0 {
				t.Errorf("picker landings %+v, want no picker", picker.signposts)
			}
			assertDropJudged(t, sink, "shell", tc.why)
		})
	}
}

// Whoever asked for it, a snooze marks the entry before it ends the session, and a kill
// has moved it to the killed by the time it lets go of the session's lock.
func TestEndedElsewhere_Landing(t *testing.T) {
	created := time.Now().Add(-time.Hour)
	// asleep is the session's entry once by left it so.
	asleep := func(by sessionindex.AsleepBy, at time.Time) sessionindex.Entry {
		return sessionindex.Entry{
			Name: takenSession, Label: "api work", CreatedAt: created, PID: 4242, Owed: true,
			Asleep: sessionindex.Asleep{At: at, By: by},
		}
	}
	stage := func(t *testing.T) (*backendtest.Fake, *attachRecorder, *pickerScript, string) {
		t.Helper()
		fake, rec := stageAttach(t)
		fake.Add(backend.Session{Name: takenSession, Created: created, PID: 4242})
		return fake, rec, stagePicker(t), isolateStateDir(t)
	}

	for _, tc := range []struct {
		name string
		// entry is what the attach's end finds under the session's name.
		entry func() sessionindex.Entry
		// killed is when a kill then moved that to the killed, nil for never.
		killed func() time.Time
		result string
		why    dropWhy
	}{
		{"a snooze", func() sessionindex.Entry { return asleep(sessionindex.AsleepBySnooze, time.Now()) }, nil, "snoozed", dropSnoozed},
		{"a snooze before this attach began", func() sessionindex.Entry {
			return asleep(sessionindex.AsleepBySnooze, time.Now().Add(-time.Minute))
		}, nil, "shell", dropEnded},
		{"a snooze of an earlier session of the name", func() sessionindex.Entry {
			e := asleep(sessionindex.AsleepBySnooze, time.Now())
			e.CreatedAt, e.PID = created.Add(-time.Hour), 4100
			return e
		}, nil, "shell", dropEnded},
		{"a kill", func() sessionindex.Entry { return asleep(sessionindex.AsleepBySnooze, time.Now()) }, time.Now, "killed", dropKilled},
		{"a kill before this attach began", func() sessionindex.Entry {
			return asleep(sessionindex.AsleepBySnooze, time.Now().Add(-time.Minute))
		}, func() time.Time { return time.Now().Add(-time.Minute) }, "shell", dropEnded},
		{"a kill of an earlier session of the name", func() sessionindex.Entry {
			e := asleep(sessionindex.AsleepBySnooze, time.Now())
			e.CreatedAt, e.PID = created.Add(-time.Hour), 4100
			return e
		}, time.Now, "shell", dropEnded},
		{"a stop", func() sessionindex.Entry { return asleep(sessionindex.AsleepByStop, time.Now()) }, nil, "shell", dropEnded},
		{"its own exit", func() sessionindex.Entry {
			return sessionindex.Entry{Name: takenSession, CreatedAt: created, PID: 4242}
		}, nil, "shell", dropEnded},
	} {
		t.Run("an attach whose session ended by "+tc.name, func(t *testing.T) {
			sink := logtest.Install(t)
			fake, rec, picker, dir := stage(t)
			rec.answer(runResult{out: runner.Outcome{Dropped: true}, ended: func() {
				waitForCall(t, fake, backendtest.OpSession)
				saveIndex(t, dir, tc.entry())
				if tc.killed != nil {
					killEntryAt(t, takenSession, tc.killed())
				}
				fake.Remove(takenSession)
			}})

			began := time.Now()
			if err := openSession(contextCommand(), takenSession); err != nil {
				t.Fatalf("openSession: %v", err)
			}
			var want []tui.Signpost
			if where, lands := map[string]tui.Whereabouts{"snoozed": tui.Snoozed, "killed": tui.Killed}[tc.result]; lands {
				want = []tui.Signpost{{Session: takenSession, Where: where}}
				if len(picker.since) == 1 && picker.since[0].Before(began) {
					t.Errorf("shown since %v, want since the attach began", picker.since[0])
				}
			}
			if !slices.Equal(picker.signposts, want) {
				t.Errorf("picker landings = %+v, want %+v", picker.signposts, want)
			}
			assertDropJudged(t, sink, tc.result, tc.why)
		})
	}

	t.Run("a snooze held up past its flag, its mark put back only as it lets go of the session", func(t *testing.T) {
		sink := logtest.Install(t)
		fake, rec, picker, dir := stage(t)
		// Nothing but the attach's end lets go of its lock.
		rec.runners.confirm = func(context.Context) error { return errNotLeading }
		rec.answer(runResult{out: runner.Outcome{Dropped: true}, ended: func() {
			fake.Remove(takenSession)
			rec.runners.onLock = func(string) {
				if rec.runners.unlocks.Load() != 1 {
					t.Error("the attach holds its own lock still, so it would wait for itself")
				}
				saveIndex(t, dir, asleep(sessionindex.AsleepBySnooze, time.Now()))
			}
		}})

		if err := openSession(contextCommand(), takenSession); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if want := []tui.Signpost{{Session: takenSession, Where: tui.Snoozed}}; !slices.Equal(picker.signposts, want) {
			t.Errorf("picker landings = %+v, want %+v", picker.signposts, want)
		}
		assertDropJudged(t, sink, "snoozed", dropSnoozed)
	})

	t.Run("a kill yet to move it to the killed, which it does before it lets go of the session", func(t *testing.T) {
		sink := logtest.Install(t)
		fake, rec, picker, dir := stage(t)
		rec.runners.confirm = func(context.Context) error { return errNotLeading }
		rec.answer(runResult{out: runner.Outcome{Dropped: true}, ended: func() {
			saveIndex(t, dir, asleep(sessionindex.AsleepBySnooze, time.Now()))
			if err := state.Snoozing.Set(dir, takenSession); err != nil {
				t.Error(err)
			}
			fake.Remove(takenSession)
			rec.runners.onLock = func(string) { killEntry(t, takenSession) }
		}})

		if err := openSession(contextCommand(), takenSession); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if want := []tui.Signpost{{Session: takenSession, Where: tui.Killed}}; !slices.Equal(picker.signposts, want) {
			t.Errorf("picker landings = %+v, want %+v", picker.signposts, want)
		}
		assertDropJudged(t, sink, "killed", dropKilled)
	})

	for _, tc := range []struct {
		name   string
		killed bool
		where  tui.Whereabouts
		result string
		why    dropWhy
	}{
		{"snooze", false, tui.Snoozed, "snoozed", dropSnoozed},
		{"kill", true, tui.Killed, "killed", dropKilled},
	} {
		t.Run("a "+tc.name+" of a session that never said which it was is told by its time alone", func(t *testing.T) {
			sink := logtest.Install(t)
			fake, rec, picker, dir := stage(t)
			fake.Fail(backendtest.OpSession, backend.ErrTimeout)
			rec.answer(runResult{out: runner.Outcome{Dropped: true}, ended: func() {
				saveIndex(t, dir, asleep(sessionindex.AsleepBySnooze, time.Now()))
				if tc.killed {
					killEntry(t, takenSession)
				}
				fake.Remove(takenSession)
			}})

			if err := openSession(contextCommand(), takenSession); err != nil {
				t.Fatalf("openSession: %v", err)
			}
			if want := []tui.Signpost{{Session: takenSession, Where: tc.where}}; !slices.Equal(picker.signposts, want) {
				t.Errorf("picker landings = %+v, want %+v", picker.signposts, want)
			}
			assertDropJudged(t, sink, tc.result, tc.why)
		})
	}

	t.Run("an index that can't be read judges nothing", func(t *testing.T) {
		sink := logtest.Install(t)
		fake, rec, picker, dir := stage(t)
		rec.answer(runResult{out: runner.Outcome{Dropped: true}, ended: func() {
			writeSessionsJSON(t, dir, []byte("{"))
			fake.Remove(takenSession)
		}})

		if err := openSession(contextCommand(), takenSession); err != nil || len(picker.signposts) != 0 {
			t.Errorf("openSession = %v, landings %+v; want the shell", err, picker.signposts)
		}
		assertDropJudged(t, sink, "shell", dropUnjudged)
	})
}

// waitForCall waits for something beside the attach to have asked fake op.
func waitForCall(t *testing.T, fake *backendtest.Fake, op backendtest.Op) {
	t.Helper()
	if !harnesstest.PollUntil(t, time.Second, time.Millisecond, func() bool { return len(fake.CallsTo(op)) > 0 }) {
		t.Fatalf("nothing asked for %v", op)
	}
}

// assertDropJudged holds the log to one judgement of the drop of
// takenSession, with result and why.
func assertDropJudged(t *testing.T, sink *logtest.Sink, result string, why dropWhy) {
	t.Helper()
	rec := sink.Records().Matching("attach", "drop judged").AtExactLevel(slog.LevelInfo).Only(t, "the drop's judgement")
	if got := rec.AttrString(t, "session"); got != takenSession {
		t.Errorf("session = %q, want %q", got, takenSession)
	}
	if got := rec.AttrString(t, "result"); got != result {
		t.Errorf("result = %q, want %q", got, result)
	}
	if got := rec.AttrString(t, "detail"); got != string(why) {
		t.Errorf("detail = %q, want %q", got, why)
	}
}
