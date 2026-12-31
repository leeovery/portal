//go:build integration

package cmd_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/portaltest"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/zmxtest"
)

func TestPortalListAgainstZmx(t *testing.T) {
	env, stateDir := portaltest.IsolateStateForTest(t)
	portaltest.RegisterStateDirTeardownGuard(t, stateDir)
	b := zmxtest.New(t)
	binary := buildPortalBinary(t)

	workDir := realPath(t, t.TempDir())
	for _, name := range []string{"api-x7Kd9a", "web-Qm3pLz", "wedged-Lp4s"} {
		if _, err := b.Create(t.Context(), name, workDir, []string{"sleep", "1000"}); err != nil {
			t.Fatalf("Create(%s): %v", name, err)
		}
	}
	zmxtest.Attach(t, b, "web-Qm3pLz")
	if !harnesstest.PollUntil(t, 5*time.Second, 20*time.Millisecond, func() bool { return clients(t, b, "web-Qm3pLz") == 1 }) {
		t.Fatal("web-Qm3pLz never showed its client attached")
	}
	zmxtest.StopDaemon(t, b, "wedged-Lp4s")
	// A label shows only for the creation it was set on, so it is claimed for
	// the live session's, as rename claims it.
	web, err := b.Session(t.Context(), "web-Qm3pLz")
	if err != nil {
		t.Fatalf("read web-Qm3pLz: %v", err)
	}
	if _, err := sessionindex.Update(stateDir, "cli", func(idx *sessionindex.Index) error {
		if _, err := idx.Claim(web.Name, web.Dir, web.Created, web.PID, state.ClaimRule(stateDir, b.ValidateName)); err != nil {
			return err
		}
		return idx.SetLabel(web.Name, "web · checkout")
	}); err != nil {
		t.Fatalf("label web-Qm3pLz: %v", err)
	}

	env = append(env,
		"ZMX_DIR="+b.Dir(),
		"PATH="+filepath.Dir(zmxtest.Binary(t))+string(os.PathListSeparator)+os.Getenv("PATH"),
	)
	list := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(binary, append([]string{"list"}, args...)...)
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("portal list %v: %v\n%s", args, err, out)
		}
		return string(out)
	}

	t.Run("it prints the user's sessions by name, Portal's own hidden", func(t *testing.T) {
		if got, want := list("--short"), "api-x7Kd9a\nweb-Qm3pLz\nwedged-Lp4s\n"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
		if held, err := b.Exists(t.Context(), saver.SessionName); err != nil || !held {
			t.Errorf("Exists(%s) = %v, %v; want the saver its bootstrap started, hidden", saver.SessionName, held, err)
		}
	})

	t.Run("it adds a line's other columns with --long, and marks one that does not answer", func(t *testing.T) {
		api, err := b.Session(t.Context(), "api-x7Kd9a")
		if err != nil {
			t.Fatal(err)
		}
		// The saver looks once a session's login shell has had time to start.
		if !harnesstest.PollUntil(t, 30*time.Second, 50*time.Millisecond, func() bool {
			idx, err := sessionindex.Read(stateDir)
			api, _ := idx.Lookup("api-x7Kd9a")
			web, _ := idx.Lookup("web-Qm3pLz")
			return err == nil && api.Foreground.Program == "sleep" && web.Foreground.Program == "sleep"
		}) {
			t.Fatal("the saver never recorded the sleep each session runs")
		}
		since := time.Now().Truncate(time.Second)
		stamp := func(at time.Time) string { return at.UTC().Format(time.RFC3339) }

		got := list("--long")

		// The one with a terminal on it was last used as it was listed.
		lines := strings.Split(got, "\n")
		used := strings.Split(lines[1], "    ")[6]
		if at, err := time.Parse(time.RFC3339, used); err != nil || at.Before(since) || at.After(time.Now()) {
			t.Errorf("web-Qm3pLz was last used %q, want as it was listed", used)
		}
		want := "api-x7Kd9a    api-x7Kd9a    detached    " + workDir + "    running    " + stamp(api.Created) + "    -    sleep\n" +
			"web-Qm3pLz    web · checkout    attached    " + workDir + "    running    " + stamp(web.Created) + "    " + used + "    sleep\n" +
			"wedged-Lp4s    wedged-Lp4s    -    -    not answering    -    -    -\n"
		if got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})
}

// lastAsleep reports whether the last session of a long list is asleep.
func lastAsleep(listed string) bool {
	lines := strings.Split(strings.TrimSpace(listed), "\n")
	columns := strings.Split(lines[len(lines)-1], "    ")
	return len(columns) == 8 && columns[4] == "asleep"
}

func clients(t *testing.T, b *zmx.Backend, name string) int {
	t.Helper()
	attached, err := b.Attached()
	if err != nil {
		t.Fatalf("read the terminals attached in %s: %v", b.Dir(), err)
	}
	return attached[name].Seen
}

// realPath resolves dir as zmx reports a session's cwd: macOS's temp dirs sit
// behind the /var symlink.
func realPath(t *testing.T, dir string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real
}
