package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/programstatus"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// listedAt is when a staged list is run.
var listedAt = time.Date(2026, 11, 2, 18, 30, 0, 0, time.UTC)

// The long form's last columns for a session made at joinCreated that has said
// nothing: never opened, and with a terminal on it as it's listed.
const (
	neverOpened = "    shell    2026-10-30T09:15:00Z    -    -\n"
	openNow     = "    shell    2026-10-30T09:15:00Z    2026-11-02T18:30:00Z    -\n"
)

// stageList stages fake as the backend and tty as whether stdout is a
// terminal, in a state directory of the test's own, owing no bootstrap.
func stageList(t *testing.T, fake *backendtest.Fake, tty bool) string {
	t.Helper()
	withBootstrapDeps(t, BootstrapDeps{})
	withBackendDeps(t, BackendDeps{Backend: fake})
	withListDeps(t, ListDeps{IsTTY: func() bool { return tty }})
	withFuncSeam(t, &listNow, func() time.Time { return listedAt })
	return isolateStateDir(t)
}

// runList executes list with args and returns its stdout, failing on an error.
func runList(t *testing.T, args ...string) string {
	t.Helper()
	stdout, stderr, err := runRootCmd(t, append([]string{"list"}, args...)...)
	if err != nil {
		t.Fatalf("list %v: %v\nstderr: %s", args, err, stderr)
	}
	return stdout.String()
}

func assertListed(t *testing.T, fake *backendtest.Fake) {
	t.Helper()
	if got := len(fake.CallsTo(backendtest.OpList)); got != 1 {
		t.Errorf("backend List calls = %d, want 1: %+v", got, fake.Calls())
	}
}

func TestListCommand(t *testing.T) {
	twoSessionsRunning := func(pid int) *backendtest.Fake {
		f := backendtest.New(
			backend.Session{Name: "claude-lab", Dir: "/work/lab", Created: joinCreated, PID: pid},
			backend.Session{Name: "flint-dev", Dir: "/work/flint", Created: joinCreated, PID: pid},
		)
		f.SetAttached("flint-dev", 2)
		return f
	}
	twoSessions := func() *backendtest.Fake { return twoSessionsRunning(0) }

	t.Run("it prints names only when piped", func(t *testing.T) {
		fake := twoSessions()
		stageList(t, fake, false)

		if got, want := runList(t), "claude-lab\nflint-dev\n"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
		assertListed(t, fake)
	})

	t.Run("it prints label, attached state and dir on a terminal", func(t *testing.T) {
		fake := twoSessions()
		stateDir := stageList(t, fake, true)
		flint, _ := fake.Held("flint-dev")
		labelSession(t, stateDir, flint, "flint · api work")

		want := "claude-lab    claude-lab    detached    /work/lab" + neverOpened +
			"flint-dev    flint · api work    attached    /work/flint" + openNow
		if got := runList(t); got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("it prints names only with --short on a terminal", func(t *testing.T) {
		stageList(t, twoSessions(), true)

		if got, want := runList(t, "--short"), "claude-lab\nflint-dev\n"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("it prints the long form with --long when piped", func(t *testing.T) {
		stageList(t, twoSessions(), false)

		want := "claude-lab    claude-lab    detached    /work/lab" + neverOpened +
			"flint-dev    flint-dev    attached    /work/flint" + openNow
		if got := runList(t, "--long"); got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("it hides Portal's own sessions", func(t *testing.T) {
		fake := backendtest.New(
			backend.Session{Name: "_portal-saver", Dir: "/"},
			backend.Session{Name: "dotfiles-PpaTER", Dir: "/work/dotfiles"},
		)
		stageList(t, fake, false)

		if got, want := runList(t), "dotfiles-PpaTER\n"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
		assertListed(t, fake)
	})

	t.Run("it keeps every column of a session that does not answer in its place, marked not answering in its state", func(t *testing.T) {
		fake := twoSessions()
		lab, _ := fake.Held("claude-lab")
		fake.StopAnswering("claude-lab")
		stateDir := stageList(t, fake, false)
		labelSession(t, stateDir, lab, "lab")

		if got, want := runList(t, "--short"), "claude-lab\nflint-dev\n"; got != want {
			t.Errorf("--short output = %q, want %q", got, want)
		}
		want := "claude-lab    lab    -    -    not answering    -    -    -\nflint-dev    flint-dev    attached    /work/flint" + openNow
		if got := runList(t, "--long"); got != want {
			t.Errorf("--long output = %q, want %q", got, want)
		}
	})

	t.Run("it drops only what the state dir holds on a terminal when the index cannot be read", func(t *testing.T) {
		stageList(t, twoSessions(), true)
		blockStateDir(t)

		want := "claude-lab    claude-lab    detached    /work/lab    -    2026-10-30T09:15:00Z    -    -\n" +
			"flint-dev    flint-dev    attached    /work/flint    -    2026-10-30T09:15:00Z    2026-11-02T18:30:00Z    -\n"
		if got := runList(t); got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("it fails --long when the index cannot be read", func(t *testing.T) {
		stageList(t, twoSessions(), true)
		blockStateDir(t)

		if _, _, err := runRootCmd(t, "list", "--long"); err == nil || !strings.Contains(err.Error(), "sessions.json") {
			t.Errorf("error = %v, want the index read failure", err)
		}
	})

	t.Run("it marks a folder and times it doesn't know, each column keeping its place", func(t *testing.T) {
		stageList(t, backendtest.New(backend.Session{Name: "remote-x1"}), false)

		if got, want := runList(t, "--long"), "remote-x1    remote-x1    detached    -    shell    -    -    -\n"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("it says what each session is doing, and when it was started and last used", func(t *testing.T) {
		looked := time.Date(2026, 11, 1, 23, 59, 58, 0, time.FixedZone("CET", 3600))
		fake := twoSessions()
		stateDir := stageList(t, fake, false)
		if err := state.Look(stateDir, "claude-lab"); err != nil {
			t.Fatal(err)
		}
		stamped, err := filepath.Glob(filepath.Join(stateDir, "looked", "*"))
		if err != nil || len(stamped) != 1 {
			t.Fatalf("looks = %q, %v; want claude-lab's", stamped, err)
		}
		if err := os.Chtimes(stamped[0], looked, looked); err != nil {
			t.Fatal(err)
		}
		lab, _ := fake.Held("claude-lab")
		heard := heardRecord(programstatus.Blocked, joinCreated, thisProcess(t))
		heard.Created, heard.PID = lab.Created, lab.PID
		stageAgents(t, stateDir, agents.Records{"claude-lab": heard})

		want := "claude-lab    claude-lab    detached    /work/lab    asking    2026-10-30T09:15:00Z    2026-11-01T22:59:58Z    -\n" +
			"flint-dev    flint-dev    attached    /work/flint" + openNow
		if got := runList(t, "--long"); got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("an agent that has done nothing since it started is waiting", func(t *testing.T) {
		fake := twoSessionsRunning(endedProgram(t).PID)
		stateDir := stageList(t, fake, false)
		lab, _ := fake.Held("claude-lab")
		heard := heardRecord(programstatus.Idle, joinCreated, thisProcess(t))
		heard.Created, heard.PID = lab.Created, lab.PID
		stageAgents(t, stateDir, agents.Records{"claude-lab": heard})

		if got, want := runList(t, "--long"), "claude-lab    claude-lab    detached    /work/lab    waiting    "; !strings.HasPrefix(got, want) {
			t.Errorf("output = %q, want it to begin %q", got, want)
		}
	})

	t.Run("it names the program with a session's terminal, running where no agent is heard, and nothing of one asleep", func(t *testing.T) {
		// A process that has gone, never whatever runs here.
		fake := twoSessionsRunning(endedProgram(t).PID)
		stateDir := stageList(t, fake, false)
		lab, _ := fake.Held("claude-lab")
		flint, _ := fake.Held("flint-dev")
		npm := npmAs(thisProcess(t))
		saveIndex(t, stateDir,
			sessionindex.Entry{Name: "claude-lab", CreatedAt: lab.Created, PID: lab.PID}.Having(npm),
			sessionindex.Entry{Name: "flint-dev", CreatedAt: flint.Created, PID: flint.PID}.Having(npm),
			sessionindex.Entry{Name: "old", Dir: "/work/old", CreatedAt: joinCreated, PID: 7, Owed: true}.Having(npm))
		heard := heardRecord(programstatus.Working, joinCreated, thisProcess(t))
		heard.Created, heard.PID = flint.Created, flint.PID
		stageAgents(t, stateDir, agents.Records{"flint-dev": heard})

		want := "claude-lab    claude-lab    detached    /work/lab    running    2026-10-30T09:15:00Z    -    npm\n" +
			"flint-dev    flint-dev    attached    /work/flint    working    2026-10-30T09:15:00Z    2026-11-02T18:30:00Z    npm\n" +
			"old    old    detached    /work/old    asleep    2026-10-30T09:15:00Z    -    -\n"
		if got := runList(t, "--long"); got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("it names no program that has gone, heard or not, though the last look found it", func(t *testing.T) {
		ended := endedProgram(t)
		fake := twoSessionsRunning(ended.PID)
		stateDir := stageList(t, fake, false)
		lab, _ := fake.Held("claude-lab")
		flint, _ := fake.Held("flint-dev")
		gone := npmAs(ended)
		saveIndex(t, stateDir,
			sessionindex.Entry{Name: "claude-lab", CreatedAt: lab.Created, PID: lab.PID}.Having(gone),
			sessionindex.Entry{Name: "flint-dev", CreatedAt: flint.Created, PID: flint.PID}.Having(gone))
		heard := heardRecord(programstatus.Working, joinCreated, backend.Process{PID: gone.PID, Started: gone.Started})
		heard.Created, heard.PID = flint.Created, flint.PID
		stageAgents(t, stateDir, agents.Records{"flint-dev": heard})

		want := "claude-lab    claude-lab    detached    /work/lab" + neverOpened +
			"flint-dev    flint-dev    attached    /work/flint" + openNow
		if got := runList(t, "--long"); got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("it says no state when none can be read, rather than call each a shell", func(t *testing.T) {
		stateDir := stageList(t, backendtest.New(backend.Session{Name: "api", Dir: "/work/api", Created: joinCreated}), false)
		if err := os.WriteFile(agents.Path(stateDir), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, want := runList(t, "--long"), "api    api    detached    /work/api    -    2026-10-30T09:15:00Z    -    -\n"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("no label or folder shifts the columns after it", func(t *testing.T) {
		fake := backendtest.New(backend.Session{Name: "api", Dir: "/work/a     b\nc\td", Created: joinCreated})
		stateDir := stageList(t, fake, false)
		api, _ := fake.Held("api")
		labelSession(t, stateDir, api, "api         work")
		if got := strings.Split(strings.TrimSpace(runList(t, "--long")), "    "); len(got) != 8 || got[3] != "/work/a  b c d" {
			t.Errorf("columns = %q, want 8, the folder fourth", got)
		}
	})

	t.Run("nor does anything in one act on the terminal", func(t *testing.T) {
		fake := backendtest.New(backend.Session{Name: "api", Dir: "/work/\x1b[2Ja\u009bb\u202ec\u2028d", Created: joinCreated})
		stageList(t, fake, false)
		if got := strings.Split(strings.TrimSpace(runList(t, "--long")), "    "); len(got) != 8 || got[3] != "/work/ [2Ja b c d" {
			t.Errorf("columns = %q, want 8, the folder fourth, with nothing in it but what shows", got)
		}
	})

	t.Run("it surfaces a listing error rather than printing an empty list", func(t *testing.T) {
		fake := twoSessions()
		sentinel := errors.New("zmx dir unreadable")
		fake.Fail(backendtest.OpList, sentinel)
		stageList(t, fake, false)

		stdout, _, err := runRootCmd(t, "list")
		if !errors.Is(err, sentinel) {
			t.Errorf("error = %v, want %v", err, sentinel)
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout = %q, want nothing", stdout.String())
		}
	})

	t.Run("it prints nothing and succeeds with no sessions", func(t *testing.T) {
		fake := backendtest.New()
		stageList(t, fake, true)

		if got := runList(t); got != "" {
			t.Errorf("output = %q, want empty", got)
		}
		assertListed(t, fake)
	})

	t.Run("it refuses --short with --long", func(t *testing.T) {
		fake := twoSessions()
		stageList(t, fake, true)

		_, _, err := runRootCmd(t, "list", "--short", "--long")
		if _, ok := errors.AsType[*UsageError](err); !ok {
			t.Fatalf("error = %T (%v), want a *UsageError", err, err)
		}
		if calls := fake.Calls(); len(calls) != 0 {
			t.Errorf("backend calls = %+v, want none", calls)
		}
	})
}

// The bootstrap's first step needs the binary; once it is owed none, list
// itself reads zmx's sockets alone.
func TestListCommand_DoesNotNeedTheZmxBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ZMX_DIR", t.TempDir())
	withBootstrapDeps(t, BootstrapDeps{})
	withListDeps(t, ListDeps{IsTTY: func() bool { return false }})

	stdout, _, err := runRootCmd(t, "list")
	if err != nil {
		t.Fatalf("list with no zmx on PATH: %v", err)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want nothing from the empty zmx dir", stdout.String())
	}
}
