package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/commitlock"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/snooze"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

// made is the session name as its backend reports it, with a creation of its own
// for a kill to tell it by.
func made(name string) backend.Session {
	return backend.Session{Name: name, Dir: "/work/" + name, Created: joinCreated, PID: 4242}
}

// stageKill stages fake as the backend in a state directory of the test's own
// whose index labels each of names, owing no bootstrap, and returns the
// directory.
func stageKill(t *testing.T, fake *backendtest.Fake, names ...string) string {
	t.Helper()
	withBootstrapDeps(t, BootstrapDeps{})
	withBackendDeps(t, BackendDeps{Backend: fake})
	dir := isolateStateDir(t)
	for _, name := range names {
		storedLabel(t, dir, name, name+" · work")
	}
	return dir
}

func readIndex(t *testing.T, dir string) sessionindex.Index {
	t.Helper()
	idx, err := sessionindex.Read(dir)
	if err != nil {
		t.Fatalf("read sessions.json: %v", err)
	}
	return idx
}

func assertIndexed(t *testing.T, dir, name string, want bool) {
	t.Helper()
	idx := readIndex(t, dir)
	if _, got := idx.Lookup(name); got != want {
		t.Errorf("index entry for %s present = %v, want %v: %+v", name, got, want, idx.Entries())
	}
}

// assertKeptKilled holds the session name kept with the killed, and no entry of it.
func assertKeptKilled(t *testing.T, dir, name string) sessionindex.Entry {
	t.Helper()
	assertIndexed(t, dir, name, false)
	idx := readIndex(t, dir)
	k, ok := idx.LookupKilled(name)
	if !ok {
		t.Errorf("%s isn't kept with the killed: %+v", name, idx.Killed())
	}
	return k.Entry
}

func assertNotKilled(t *testing.T, dir, name string) {
	t.Helper()
	if k, ok := func() (sessionindex.Killed, bool) { idx := readIndex(t, dir); return idx.LookupKilled(name) }(); ok {
		t.Errorf("%s is kept with the killed: %+v", name, k)
	}
}

func killedLine(called string) string {
	return "Killed " + called + ". It's under Killed in the picker for 30 days.\n"
}

func TestKillCommand(t *testing.T) {
	t.Run("it kills the session, and says where it can be opened again", func(t *testing.T) {
		fake, dir, _ := stageSnoozable(t)
		withBootstrapDeps(t, BootstrapDeps{})
		withBackendDeps(t, BackendDeps{Backend: fake})
		storedLabel(t, dir, "blog-c3d4", "blog")

		stdout, stderr, err := runRootCmd(t, "kill", "api-x7Kd9a")

		if err != nil || stdout.String() != killedLine("api work") {
			t.Fatalf("kill = %q, %v; want %q\nstderr: %s", stdout, err, killedLine("api work"), stderr)
		}
		if _, held := fake.Held("api-x7Kd9a"); held {
			t.Error("the backend still holds the killed session")
		}
		e := assertKeptKilled(t, dir, "api-x7Kd9a")
		if e.Label != "api work" || e.Cwd != "/work/api/worktree" {
			t.Errorf("kept as %+v, want its label, and the folder its work ran in", e)
		}
		if saved, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(e.ScrollbackFile))); err != nil || string(saved) != snoozedScreen {
			t.Errorf("its scrollback = %q, %v; want the last it showed", saved, err)
		}
		store, err := loadHookStore()
		if err != nil {
			t.Fatal(err)
		}
		if hook, err := store.LookupOnResume("api-x7Kd9a", hooks.ViaInternal); err != nil || hook.Command != "claude --resume 41" {
			t.Errorf("its resume command = %+v, %v; want it kept", hook, err)
		}
		assertIndexed(t, dir, "blog-c3d4", true)
	})

	t.Run("it never asks, whatever the session runs", func(t *testing.T) {
		fake := backendtest.New(made("api-x7Kd9a"))
		fake.SetJobs("api-x7Kd9a", foreground.Jobs{There: []foreground.Job{{Name: "npm", PID: 4300}}})
		dir := stageKill(t, fake, "api-x7Kd9a")
		if _, _, err := runRootCmd(t, "kill", "api-x7Kd9a"); err != nil {
			t.Fatalf("kill: %v", err)
		}
		assertKeptKilled(t, dir, "api-x7Kd9a")
	})

	t.Run("a session with no index entry is kept all the same", func(t *testing.T) {
		fake := backendtest.New(made("api-x7Kd9a"))
		dir := stageKill(t, fake)

		stdout, _, err := runRootCmd(t, "kill", "api-x7Kd9a")

		if err != nil || stdout.String() != killedLine("api-x7Kd9a") {
			t.Errorf("kill = %q, %v; want %q", stdout, err, killedLine("api-x7Kd9a"))
		}
		if e := assertKeptKilled(t, dir, "api-x7Kd9a"); e.Cwd != "/work/api-x7Kd9a" {
			t.Errorf("kept as %+v, want it to come back where it was", e)
		}
	})

	t.Run("an asleep session is killed as any is", func(t *testing.T) {
		dir := stageKill(t, backendtest.New(made("web-Qm3pLz")), "api-x7Kd9a", "web-Qm3pLz")

		stdout, _, err := runRootCmd(t, "kill", "api-x7Kd9a")

		if want := killedLine("api-x7Kd9a · work"); err != nil || stdout.String() != want {
			t.Errorf("kill = %q, %v; want %q", stdout, err, want)
		}
		assertKeptKilled(t, dir, "api-x7Kd9a")
		assertIndexed(t, dir, "web-Qm3pLz", true)
	})

	for name, typed := range map[string]string{
		"a part of a session's name": "my-session",
		"a name no session can have": "work/my-session",
		"no name":                    "",
	} {
		t.Run(name+" is no session found", func(t *testing.T) {
			fake := backendtest.New(made("my-session-abc123"))
			dir := stageKill(t, fake, "my-session-abc123")

			_, _, err := runRootCmd(t, "kill", typed)

			if want := "No session found: " + typed; err == nil || err.Error() != want {
				t.Errorf("error = %v, want %q", err, want)
			}
			if _, held := fake.Held("my-session-abc123"); !held {
				t.Error("it ended my-session-abc123")
			}
			assertIndexed(t, dir, "my-session-abc123", true)
		})
	}

	t.Run("a session killed already is no session found", func(t *testing.T) {
		sink := logtest.Install(t)
		dir := stageKill(t, backendtest.New(), "api-x7Kd9a")
		if _, _, err := runRootCmd(t, "kill", "api-x7Kd9a"); err != nil {
			t.Fatal(err)
		}

		stdout, _, err := runRootCmd(t, "kill", "api-x7Kd9a")

		if want := "No session found: api-x7Kd9a"; err == nil || err.Error() != want || stdout.Len() != 0 {
			t.Errorf("kill = %q, %v; want %q", stdout, err, want)
		}
		assertKeptKilled(t, dir, "api-x7Kd9a")
		if warnings := sink.Records().Matching("sessions", "kill failed"); len(warnings) != 0 {
			t.Errorf("logged %v, want no failure: the name named nothing", warnings)
		}
	})

	t.Run("it refuses Portal's own sessions as no session found, asking the backend nothing", func(t *testing.T) {
		fake := backendtest.New(made("_portal-saver"), made("_portal-other"))
		dir := stageKill(t, fake, "_portal-other")
		stageBootstrapHold(t, "", nil)

		for _, name := range []string{"_portal-saver", "_portal-other"} {
			_, _, err := runRootCmd(t, "kill", name)

			if want := "No session found: " + name; err == nil || err.Error() != want {
				t.Errorf("kill %s: error = %v, want %q", name, err, want)
			}
			if _, held := fake.Held(name); !held {
				t.Errorf("kill ended %s", name)
			}
			assertNotKilled(t, dir, name)
		}
		if calls := fake.Calls(); len(calls) != 0 {
			t.Errorf("backend calls = %+v, want none", calls)
		}
	})

	t.Run("it names the spelling a session is held under, and keeps the entry of its own", func(t *testing.T) {
		fake := backendtest.New(made("Foo"))
		dir := stageKill(t, fake, "foo", "Foo")
		stageKept(t, dir, "foo")

		stdout, _, err := runRootCmd(t, "kill", "foo")

		if want := "No session found: foo; did you mean Foo?"; err == nil || err.Error() != want || stdout.Len() != 0 {
			t.Errorf("kill = %q, %v; want %q", stdout, err, want)
		}
		if _, held := fake.Held("Foo"); !held {
			t.Error("a kill under another spelling ended Foo")
		}
		assertIndexed(t, dir, "foo", true)
		assertIndexed(t, dir, "Foo", true)
		if raised, err := state.Hydrating.Exists(dir, "foo"); err != nil || !raised {
			t.Errorf("foo's hydrating flag = %v, %v; want it kept", raised, err)
		}
	})

	t.Run("it says a session that does not answer may still be killed, and doesn't call it killed", func(t *testing.T) {
		fake := backendtest.New(made("wedged-Lp4s"))
		fake.StopAnswering("wedged-Lp4s")
		dir := stageKill(t, fake, "wedged-Lp4s")

		stdout, _, err := runRootCmd(t, "kill", "wedged-Lp4s")

		want := "wedged-Lp4s isn't answering, so it hasn't ended yet, and may still. It'll be asleep if it does."
		if err == nil || err.Error() != want || stdout.Len() != 0 {
			t.Errorf("kill = %q, %v; want %q", stdout, err, want)
		}
		if calls := fake.CallsTo(backendtest.OpKill); len(calls) != 1 {
			t.Errorf("Kill calls = %+v, want it sent once", calls)
		}
		assertIndexed(t, dir, "wedged-Lp4s", true)
		assertNotKilled(t, dir, "wedged-Lp4s")
	})

	t.Run("it says a session whose daemon has crashed will not be killed, and how to clear it", func(t *testing.T) {
		fake := backendtest.New(made("crashed-Lp4s"))
		refusing := fmt.Errorf("crashed-Lp4s: %w", zmx.ErrRefusing)
		fake.Fail(backendtest.OpSession, refusing)
		fake.Fail(backendtest.OpKill, fmt.Errorf("%w: %w", backend.ErrKillUnsent, refusing))
		dir := stageKill(t, fake, "crashed-Lp4s")

		_, _, err := runRootCmd(t, "kill", "crashed-Lp4s")

		if want := "session crashed-Lp4s refuses connections: " + stillHeld; err == nil || err.Error() != want {
			t.Errorf("error = %v, want %q", err, want)
		}
		assertIndexed(t, dir, "crashed-Lp4s", true)
		assertNotKilled(t, dir, "crashed-Lp4s")
	})

	// A kill promises a way back.
	t.Run("a session nothing can be kept of is left running, and why is said", func(t *testing.T) {
		for name, tc := range map[string]struct {
			stage func(t *testing.T, dir string)
			want  string
		}{
			"the index can't be written": {
				stage: func(t *testing.T, dir string) {
					commitlock.HoldForTest(t, dir)
					commitlock.SetTimeoutForTest(t, 30*time.Millisecond)
				},
				want: "It's still running.",
			},
			"there is no state directory": {
				stage: func(t *testing.T, _ string) { blockStateDir(t) }, want: "It was left as it is.",
			},
		} {
			t.Run(name, func(t *testing.T) {
				sink := logtest.Install(t)
				fake := backendtest.New(made("api-x7Kd9a"))
				dir := stageKill(t, fake, "api-x7Kd9a")
				tc.stage(t, dir)

				stdout, _, err := runRootCmd(t, "kill", "api-x7Kd9a")

				if err == nil || !hasEnds(err.Error(), "Couldn't kill api-x7Kd9a: ", tc.want) || stdout.Len() != 0 {
					t.Errorf("kill = %q, %v; want why, and %q", stdout, err, tc.want)
				}
				if _, held := fake.Held("api-x7Kd9a"); !held {
					t.Error("it was ended, with nothing kept of it")
				}
				assertIndexed(t, dir, "api-x7Kd9a", true)
				if failed := sink.Records().Matching("sessions", "kill failed"); name == "the index can't be written" {
					failed.AtExactLevel(slog.LevelWarn).Only(t, "the failure")
				}
			})
		}
	})

	t.Run("one Portal could never restore runs on, and how to end it is said", func(t *testing.T) {
		unnamed, unmade := made("api-*"), made("api-x7Kd9a")
		unmade.Created = time.Time{}
		for _, tc := range []struct {
			s    backend.Session
			want string
		}{
			{unnamed, "Couldn't kill api-*: Portal could never restore this session: "},
			{unmade, "Couldn't kill api-x7Kd9a: it doesn't say when it was made, so Portal could never restore it."},
		} {
			fake := backendtest.New(tc.s)
			dir := stageKill(t, fake)

			_, _, err := runRootCmd(t, "kill", tc.s.Name)

			if err == nil || !hasEnds(err.Error(), tc.want, " It's still running. Type exit in it to end it.") {
				t.Errorf("kill %s = %v, want it to start %q and say how to end it", tc.s.Name, err, tc.want)
			}
			if _, held := fake.Held(tc.s.Name); !held {
				t.Errorf("%s was ended, with nothing to keep it by", tc.s.Name)
			}
			assertIndexed(t, dir, tc.s.Name, false)
		}
	})

	t.Run("it asks for exactly one name", func(t *testing.T) {
		fake := backendtest.New()
		stageKill(t, fake)

		for _, args := range [][]string{{"kill"}, {"kill", "a", "b"}} {
			if _, _, err := runRootCmd(t, args...); err == nil {
				t.Errorf("%v ran", args)
			}
		}
		if calls := fake.Calls(); len(calls) != 0 {
			t.Errorf("backend calls = %+v, want none", calls)
		}
	})
}

func hasEnds(s, first, last string) bool {
	return len(s) >= len(first)+len(last) && s[:len(first)] == first && s[len(s)-len(last):] == last
}

// bootstrapHold is bootstrap.lock's hold, staged: under runs once it is
// taken, standing in for what x <name> did while the kill waited, and
// keptAtRelease is whether the index held the session's entry as it was let
// go.
type bootstrapHold struct {
	taken         int
	dir           string
	keptAtRelease bool
}

func stageBootstrapHold(t *testing.T, name string, under func()) *bootstrapHold {
	t.Helper()
	h := &bootstrapHold{}
	withFuncSeam(t, &holdBootstrapLock, func(_ context.Context, dir string) (func(), error) {
		h.taken++
		h.dir = dir
		if under != nil {
			under()
		}
		return func() {
			idx := readIndex(t, dir)
			_, h.keptAtRelease = idx.Lookup(name)
		}, nil
	})
	return h
}

// x <name> brings a kept session back under bootstrap.lock, so a kill that
// finds the session not running judges it again under that lock, held until it
// is with the killed.
func TestKillCommand_JudgesASessionNotRunningAgainUnderBootstrapLock(t *testing.T) {
	const name = "api-x7Kd9a"

	t.Run("a session brought back while it waited is killed as a live one", func(t *testing.T) {
		fake := backendtest.New()
		dir := stageKill(t, fake, name)
		hold := stageBootstrapHold(t, name, func() { fake.Add(made(name)) })

		stdout, _, err := runRootCmd(t, "kill", name)

		if want := killedLine(name + " · work"); err != nil || stdout.String() != want {
			t.Errorf("kill = %q, %v; want %q", stdout, err, want)
		}
		if _, held := fake.Held(name); held {
			t.Error("the backend still holds the session brought back")
		}
		if hold.taken != 1 || hold.dir != dir {
			t.Errorf("hold = %+v, want the state dir's lock taken once", hold)
		}
		if e := assertKeptKilled(t, dir, name); !e.CreatedAt.Equal(joinCreated) {
			t.Errorf("kept as %+v, want the creation it ended", e)
		}
	})

	t.Run("an entry gone while it waited is no session found", func(t *testing.T) {
		dir := stageKill(t, backendtest.New(), name)
		hold := stageBootstrapHold(t, name, func() {
			if _, err := sessionindex.Update(dir, "cli", func(idx *sessionindex.Index) error {
				idx.Remove(name)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})

		stdout, _, err := runRootCmd(t, "kill", name)

		if want := "No session found: " + name; err == nil || err.Error() != want {
			t.Errorf("error = %v, want %q", err, want)
		}
		if stdout.Len() != 0 || hold.taken != 1 {
			t.Errorf("stdout = %q, hold = %+v; want nothing killed, judged under the lock", stdout, hold)
		}
		assertNotKilled(t, dir, name)
	})

	t.Run("a session still asleep is moved under it", func(t *testing.T) {
		dir := stageKill(t, backendtest.New(), name)
		hold := stageBootstrapHold(t, name, nil)

		if _, _, err := runRootCmd(t, "kill", name); err != nil {
			t.Errorf("kill: %v", err)
		}
		if hold.taken != 1 || hold.keptAtRelease {
			t.Errorf("hold = %+v, want its entry moved under the lock", hold)
		}
		assertKeptKilled(t, dir, name)
	})

	t.Run("a lock it can't take is the failure, and it is left asleep", func(t *testing.T) {
		dir := stageKill(t, backendtest.New(), name)
		held := errors.New("bootstrap.lock is held by another process")
		withFuncSeam(t, &holdBootstrapLock, func(context.Context, string) (func(), error) { return nil, held })

		stdout, _, err := runRootCmd(t, "kill", name)

		want := "Couldn't kill " + name + ": bootstrap.lock is held by another process. It was left as it is."
		if !errors.Is(err, held) || err.Error() != want || stdout.Len() != 0 {
			t.Errorf("kill = %q, %v; want %q", stdout, err, want)
		}
		assertIndexed(t, dir, name, true)
	})

	t.Run("a live session is killed without it", func(t *testing.T) {
		stageKill(t, backendtest.New(made(name)), name)
		hold := stageBootstrapHold(t, name, nil)

		if _, _, err := runRootCmd(t, "kill", name); err != nil {
			t.Fatalf("kill: %v", err)
		}
		if hold.taken != 0 {
			t.Errorf("bootstrap.lock taken %d times, want none for a live session", hold.taken)
		}
	})
}

// endsOnceRead is the Fake, whose session name ends once it has been read running.
type endsOnceRead struct {
	*backendtest.Fake
	name string
}

func (b endsOnceRead) Session(ctx context.Context, name string) (backend.Session, error) {
	s, err := b.Fake.Session(ctx, name)
	if err == nil {
		b.Remove(b.name)
	}
	return s, err
}

func pickersKiller(t *testing.T, b backend.Backend) pickerKiller {
	return pickerKiller{ctx: t.Context(), b: b}
}

func TestPickerKiller(t *testing.T) {
	shown := func(name string) tui.Session { return tui.Session{Name: name, Label: name + " · work"} }

	t.Run("it kills as portal kill does, via the tui", func(t *testing.T) {
		sink := logtest.Install(t)
		fake := backendtest.New(made("api-x7Kd9a"), made("web-Qm3pLz"))
		dir := stageKill(t, fake, "api-x7Kd9a", "web-Qm3pLz")

		if err := pickersKiller(t, fake).KillSession(shown("api-x7Kd9a"), false); err != nil {
			t.Fatalf("KillSession: %v", err)
		}

		if _, held := fake.Held("api-x7Kd9a"); held {
			t.Error("the backend still holds the killed session")
		}
		assertKeptKilled(t, dir, "api-x7Kd9a")
		assertIndexed(t, dir, "web-Qm3pLz", true)
		r := sink.Records().Matching("sessions", "set-killed").Only(t, "the move's record")
		if got := r.AttrString(t, "via"); got != "tui" {
			t.Errorf("via = %q, want tui", got)
		}
	})

	// Its user was told nothing was at work, by a look at the row.
	t.Run("one that has begun something since it was looked at is left running, unless its user was asked", func(t *testing.T) {
		stage := func(t *testing.T) (*backendtest.Fake, string) {
			fake := backendtest.New(made("api-x7Kd9a"))
			fake.SetJobs("api-x7Kd9a", foreground.Jobs{There: []foreground.Job{{Name: "npm", PID: 4300}}})
			return fake, stageKill(t, fake, "api-x7Kd9a")
		}

		fake, dir := stage(t)
		err := pickersKiller(t, fake).KillSession(shown("api-x7Kd9a"), false)
		if want := "api-x7Kd9a · work was left running: npm is running in it."; err == nil || err.Error() != want {
			t.Errorf("KillSession unasked = %v, want %q", err, want)
		}
		if calls := fake.CallsTo(backendtest.OpKill); len(calls) != 0 {
			t.Errorf("Kill calls = %+v, want none", calls)
		}
		assertNotKilled(t, dir, "api-x7Kd9a")

		if err := pickersKiller(t, fake).KillSession(shown("api-x7Kd9a"), true); err != nil {
			t.Errorf("KillSession asked = %v", err)
		}
		assertKeptKilled(t, dir, "api-x7Kd9a")
	})

	t.Run("one that doesn't answer is told to end only once its user was asked", func(t *testing.T) {
		fake := backendtest.New(made("wedged-Lp4s"))
		fake.StopAnswering("wedged-Lp4s")
		dir := stageKill(t, fake, "wedged-Lp4s")

		err := pickersKiller(t, fake).KillSession(shown("wedged-Lp4s"), false)
		if want := "wedged-Lp4s · work was left running: it isn't answering."; err == nil || err.Error() != want || len(fake.CallsTo(backendtest.OpKill)) != 0 {
			t.Errorf("KillSession unasked = %v, want %q, and no kill sent", err, want)
		}

		err = pickersKiller(t, fake).KillSession(shown("wedged-Lp4s"), true)
		if want := "wedged-Lp4s · work isn't answering, so it hasn't ended yet, and may still. It'll be asleep if it does."; err == nil || err.Error() != want {
			t.Errorf("KillSession asked = %v, want %q", err, want)
		}
		assertIndexed(t, dir, "wedged-Lp4s", true)
		assertNotKilled(t, dir, "wedged-Lp4s")
	})

	t.Run("one that ended since it was listed is kept as any, and one killed elsewhere is no failure", func(t *testing.T) {
		dir := stageKill(t, backendtest.New(), "api-x7Kd9a")
		for range 2 {
			if err := pickersKiller(t, backendtest.New()).KillSession(shown("api-x7Kd9a"), false); err != nil {
				t.Errorf("KillSession = %v, want nil: it is under Killed", err)
			}
			assertKeptKilled(t, dir, "api-x7Kd9a")
		}
	})

	t.Run("one gone since, running or asleep, with nothing saved of it, is said to have ended, never to be kept", func(t *testing.T) {
		stageKill(t, backendtest.New())
		for _, asleep := range []bool{false, true} {
			err := pickersKiller(t, backendtest.New()).KillSession(tui.Session{Name: "api-x7Kd9a", Label: "api work", Asleep: asleep}, true)
			if want := "api work had already ended, and nothing was saved of it."; err == nil || err.Error() != want {
				t.Errorf("KillSession of one seen asleep = %v: %v, want %q", asleep, err, want)
			}
		}
	})

	t.Run("one held under another spelling isn't", func(t *testing.T) {
		fake := backendtest.New(made("API-x7Kd9a"))
		stageKill(t, fake)
		err := pickersKiller(t, fake).KillSession(tui.Session{Name: "api-x7Kd9a"}, true)
		if want := "No session found: api-x7Kd9a; did you mean API-x7Kd9a?"; err == nil || err.Error() != want {
			t.Errorf("KillSession = %v, want %q", err, want)
		}
	})

	t.Run("one that ends as it is killed for the second time is kept, never called done", func(t *testing.T) {
		fake := backendtest.New()
		dir := stageKill(t, fake, "api-x7Kd9a")
		locked := 0
		stageBootstrapHold(t, "api-x7Kd9a", func() {
			// Brought back as the lock was waited for, and ended again as it was let go.
			if locked++; locked == 1 {
				fake.Add(made("api-x7Kd9a"))
			}
		})
		b := endsOnceRead{Fake: fake, name: "api-x7Kd9a"}
		if err := pickersKiller(t, b).KillSession(shown("api-x7Kd9a"), true); err != nil || locked != 2 {
			t.Errorf("KillSession = %v, bootstrap.lock taken %d times; want it judged under the lock again", err, locked)
		}
		assertKeptKilled(t, dir, "api-x7Kd9a")
	})
}

// One its user saw asleep, and was asked nothing of what it runs, is judged under
// bootstrap.lock, where none is being brought back, before anything is done.
func TestPickerKiller_LeavesASessionWokenSinceItWasSeenAsleep(t *testing.T) {
	const name = "api-x7Kd9a"
	asleep := tui.Session{Name: name, Label: "api work", Asleep: true}
	for when, tt := range map[string]struct {
		before func(fake *backendtest.Fake) // the kill
		during func(fake *backendtest.Fake) // its wait for the lock
		want   string
	}{
		"before the kill": {
			before: func(fake *backendtest.Fake) { fake.Add(made(name)) },
			want:   "didn't kill api work: it has woken up",
		},
		"while the kill waited": {
			during: func(fake *backendtest.Fake) { fake.Add(made(name)) },
			want:   "didn't kill api work: it has woken up",
		},
		"and not answering": {
			before: func(fake *backendtest.Fake) { fake.Add(made(name)); fake.StopAnswering(name) },
			want:   "session api work is not answering; it was left as it is",
		},
		"for all that can be told": {
			before: func(fake *backendtest.Fake) { fake.Fail(backendtest.OpSession, errors.New("no reply")) },
			want:   "Couldn't kill api work: no reply. It was left as it is.",
		},
	} {
		t.Run(when, func(t *testing.T) {
			fake := backendtest.New()
			dir := stageKill(t, fake, name)
			if tt.before != nil {
				tt.before(fake)
			}
			hold := stageBootstrapHold(t, name, func() {
				if tt.during != nil {
					tt.during(fake)
				}
			})

			err := pickersKiller(t, fake).KillSession(asleep, true)

			if err == nil || err.Error() != tt.want {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
			if calls := fake.CallsTo(backendtest.OpKill); len(calls) != 0 || hold.taken != 1 {
				t.Errorf("Kill calls = %+v, bootstrap.lock taken %d times; want none, judged under the lock", calls, hold.taken)
			}
			assertIndexed(t, dir, name, true)
			assertNotKilled(t, dir, name)
		})
	}

	t.Run("one still asleep is killed under the lock", func(t *testing.T) {
		fake := backendtest.New()
		dir := stageKill(t, fake, name)
		hold := stageBootstrapHold(t, name, nil)
		if err := pickersKiller(t, fake).KillSession(asleep, false); err != nil || hold.taken != 1 || hold.keptAtRelease {
			t.Errorf("KillSession = %v, hold = %+v; want it moved under the lock", err, hold)
		}
		assertKeptKilled(t, dir, name)
	})
}

func TestPickerKiller_DeletesAKilledSession(t *testing.T) {
	const name = "api-x7Kd9a"
	stage := func(t *testing.T) (dir string, store *hooks.Store, row tui.Session) {
		t.Helper()
		dir = stageKill(t, backendtest.New(), name, "web-Qm3pLz")
		stageKept(t, dir, name, "web-Qm3pLz")
		store, _ = stageHooks(t, name, "web-Qm3pLz")
		if err := pickersKiller(t, backendtest.New()).KillSession(tui.Session{Name: name}, false); err != nil {
			t.Fatal(err)
		}
		assertKept(t, dir, store, name, []string{"scrollback", "screen", "hook"})
		shown, err := readShownIndex()
		if err != nil {
			t.Fatal(err)
		}
		rows := shown.killed(time.Now(), nil)
		if len(rows) != 1 {
			t.Fatalf("killed rows = %+v, want one", rows)
		}
		return dir, store, rows[0]
	}

	t.Run("with everything it owned, and nothing of another's", func(t *testing.T) {
		dir, store, row := stage(t)
		if err := pickersKiller(t, backendtest.New()).DeleteKilled(row); err != nil {
			t.Fatalf("DeleteKilled: %v", err)
		}
		assertNotKilled(t, dir, name)
		assertKept(t, dir, store, name, nil)
		assertKept(t, dir, store, "web-Qm3pLz", everythingKept)
	})

	t.Run("one opened since is left, no failure", func(t *testing.T) {
		dir, store, row := stage(t)
		if _, err := sessionindex.Update(dir, "cli", func(idx *sessionindex.Index) error {
			k, _ := idx.LookupKilled(name)
			idx.Reopen(k)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := pickersKiller(t, backendtest.New()).DeleteKilled(row); err != nil {
			t.Errorf("DeleteKilled = %v, want nil", err)
		}
		assertIndexed(t, dir, name, true)
		assertKept(t, dir, store, name, []string{"scrollback", "screen", "hook"})
	})

	t.Run("one that can't be deleted is there still, and says so", func(t *testing.T) {
		dir, store, row := stage(t)
		commitlock.HoldForTest(t, dir)
		commitlock.SetTimeoutForTest(t, 30*time.Millisecond)
		err := pickersKiller(t, backendtest.New()).DeleteKilled(row)
		if err == nil || !hasEnds(err.Error(), "Couldn't delete "+name+" · work: ", "It's still under Killed.") {
			t.Errorf("DeleteKilled = %v, want why, and where it is", err)
		}
		assertKept(t, dir, store, name, []string{"scrollback", "screen", "hook"})
	})
}

func TestNotKilled_Words(t *testing.T) {
	const running = " It's still running."
	row := tui.Session{Name: "api-x7Kd9a", Label: "api work"}
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"a kill never confirmed, the session silent": {fmt.Errorf("%w: %w", snooze.ErrUnconfirmed, backend.ErrTimeout), "api work isn't answering, so it hasn't ended yet, and may still. It'll be asleep if it does."},
		"a kill never confirmed":                     {fmt.Errorf("%w: hung up", snooze.ErrUnconfirmed), "api work hasn't ended yet, and may still. It'll be asleep if it does."},
		"a kill never confirmed, with nothing saved": {fmt.Errorf("%w: %w: %w", snooze.ErrUnconfirmed, snooze.ErrNothingSaved, backend.ErrTimeout), "api work isn't answering, so it hasn't ended yet, and may still. Nothing was saved of it, so it can't be opened again if it does."},
		"a kill never sent, the session silent":      {fmt.Errorf("%w: %w", backend.ErrKillUnsent, backend.ErrTimeout), "Couldn't kill api work: it isn't answering." + running},
		"a kill turned away":                         {fmt.Errorf("%w: %w", backend.ErrKillUnsent, zmx.ErrRefusing), "session api work refuses connections: " + stillHeld},
		"a silent session that may have ended":       {fmt.Errorf("%w: %w: %w", snooze.ErrUntold, backend.ErrKillUnsent, backend.ErrTimeout), "Couldn't kill api work: it isn't answering. Portal couldn't tell whether it's still running."},
		"a session that may have ended":              {fmt.Errorf("%w: refused", snooze.ErrUntold), "Couldn't kill api work: nothing says whether it is still running: refused. Portal couldn't tell whether it's still running."},
		"one that ended and couldn't be moved":       {fmt.Errorf("%w: disk full", snooze.ErrUnkept), "api work isn't running, but Portal couldn't put it under Killed: disk full. It's asleep."},
		"one opened again as it ended":               {snooze.ErrReopened, "api work was opened again as it was killed, and is running."},
		"one nothing was saved of":                   {snooze.ErrNothingSaved, "Killed api work, but nothing was saved of it, so it can't be opened again."},
		"one being opened":                           {fmt.Errorf("%w: timed out", errBeingOpened), "Couldn't kill api work: another terminal is opening it." + running},
		"one being snoozed or killed already":        {fmt.Errorf("%w: timed out", errBeingEnded), "api work is being snoozed or killed already."},
		"one no restore could make":                  {fmt.Errorf("%w: ends with '*'", sessionindex.ErrNameRefused), "Couldn't kill api work: " + sessionindex.ErrNameRefused.Error() + ": ends with '*'." + running + " Type exit in it to end it."},
		"one with no creation":                       {fmt.Errorf("session api-x7Kd9a: %w", sessionindex.ErrNoCreation), "Couldn't kill api work: it doesn't say when it was made, so Portal could never restore it." + running + " Type exit in it to end it."},
		"one that keeps waking":                      {errWoken, "didn't kill api work: it has woken up"},
		"anything else":                              {errors.New("disk full"), "Couldn't kill api work: disk full." + running},
		"one gone before it began":                   {backend.ErrNoSuchSession, "No session found: api work"},
		"one killed already":                         {snooze.ErrKilled, "No session found: api work"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := notKilled(row, tc.err).Error(); got != tc.want {
				t.Errorf("shown as %q, want %q", got, tc.want)
			}
		})
	}
}
