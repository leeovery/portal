//go:build integration

package cmd_test

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/portalbintest"
	"github.com/leeovery/portal/internal/portaltest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/xdg"
	"github.com/leeovery/portal/internal/zmxtest"
)

// pathVariables is every variable that names a path Portal uses.
func pathVariables() []string { return append(xdg.Variables(), "ZMX_DIR") }

// without is env with none of names in it.
func without(env []string, names ...string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, name)
	})
}

// runRefused runs cmd, a portal, and returns its refusal, failing t unless it
// is refused: one line on stderr, exit code 2. Every environment a test gives
// it would lead a portal that ran after all to the test's own directories, or
// to paths nobody has.
func runRefused(t *testing.T, cmd *exec.Cmd) string {
	t.Helper()
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 2 {
		t.Errorf("%q = %v, want exit code 2\nstdout: %s\nstderr: %s", cmd.Args, err, &stdout, &stderr)
	}
	if got := stderr.String(); stdout.Len() != 0 || strings.Count(got, "\n") != 1 || !strings.Contains(got, "scripts/scratch-portal") {
		t.Errorf("%q printed %q and %q on stderr, want one line there saying how to run it", cmd.Args, stdout.String(), got)
	}
	return stderr.String()
}

func TestPortalBinaryRefusesAPathThatIsNotScratch(t *testing.T) {
	binary := buildPortalBinary(t)
	for _, name := range pathVariables() {
		for state, set := range map[string][]string{"unset": nil, "elsewhere": {name + "=/nonexistent/portal"}} {
			t.Run(name+" "+state, func(t *testing.T) {
				env, stateDir := portaltest.IsolateStateForTest(t)
				cmd := exec.Command(binary, "version")
				cmd.Env = append(without(env, name), set...)

				if got := runRefused(t, cmd); !strings.HasPrefix(got, "portal: "+name+" is ") {
					t.Errorf("the refusal = %q, want it to name %s", got, name)
				}
				if made, err := os.ReadDir(stateDir); err != nil || len(made) != 0 {
					t.Errorf("the state dir holds %v, %v; want nothing, no log among it", made, err)
				}
			})
		}
	}
}

// The package's TestMain points every path nowhere, so a test that hands a
// portal its own environment has it refused.
func TestPortalBinaryRefusesATestsOwnEnvironment(t *testing.T) {
	runRefused(t, exec.Command(buildPortalBinary(t), "version"))
}

// aliases would move the old config file, make the new one's directory and
// open the log, each in the home directory.
func TestPortalBinaryRefusedLeavesTheHomeDirectoryAsItWas(t *testing.T) {
	binary := buildPortalBinary(t)
	env, _ := portaltest.IsolateStateForTest(t)
	home := t.TempDir()
	for path, data := range map[string]string{
		"Library/Application Support/portal/aliases": "api=/srv/api\n",
		".config/portal/prefs.json":                  "{}\n",
	} {
		path = filepath.Join(home, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before, err := portaltest.SnapshotStateDir(home)
	if err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(binary, "alias", "list")
	cmd.Env = append(without(env, pathVariables()...), "HOME="+home)
	runRefused(t, cmd)

	after, err := portaltest.SnapshotStateDir(home)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(before, after) {
		t.Errorf("the home directory held %v, and holds %v", before, after)
	}
}

// scratchPortal is scripts/scratch-portal running argv, from an environment
// that stands in for a person's: every path in it is the test's own, so a
// script that passed one on would reach nothing real.
func scratchPortal(t *testing.T, argv ...string) *exec.Cmd {
	t.Helper()
	root, err := portalbintest.ProjectRoot()
	if err != nil {
		t.Fatal(err)
	}
	env, _ := portaltest.IsolateStateForTest(t)
	cmd := exec.Command(filepath.Join(root, "scripts", "scratch-portal"), argv...)
	cmd.Dir = t.TempDir()
	cmd.Env = append(env,
		zmxtest.BinaryEnv+"="+zmxtest.Binary(t),
		"ZMX_SESSION=a-persons-session",
		"ZMX_SESSION_PREFIX=dev-",
		"TMUX=/nonexistent/tmux,1,0",
		"TMUX_PANE=%0",
		"PORTAL_LOG_LEVEL=debug",
	)
	return cmd
}

// ownDir is the directory a scratch-portal ran in, given its zmx directory,
// which must be one the script makes. It is ended and removed as the test
// ends, should the script have left it.
func ownDir(t *testing.T, zmxDir string) string {
	t.Helper()
	dir := filepath.Dir(zmxDir)
	if made, err := filepath.Match("/tmp/scratch-portal.*", dir); err != nil || !made {
		t.Fatalf("ZMX_DIR = %q, want it in a directory of the script's own", zmxDir)
	}
	t.Cleanup(func() {
		if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
			return
		}
		kill := exec.Command(zmxtest.Binary(t), "kill", "*")
		kill.Env = []string{"ZMX_DIR=" + zmxDir, "HOME=" + t.TempDir(), "PATH=/usr/bin:/bin"}
		out, err := kill.CombinedOutput()
		t.Logf("end what the script left in %s: %v\n%s", dir, err, out)
		_ = os.RemoveAll(dir)
	})
	return dir
}

// assertScratchGone fails t if dir, a scratch-portal's, or a process of its zmx
// directory is still there.
func assertScratchGone(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stat %s once the script ended = %v, want it removed", dir, err)
	}
	procs, err := proctable.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range procs {
		if args, err := proctable.ReadArgs(p.PID); err == nil && slices.Contains(args.Env, "ZMX_DIR="+filepath.Join(dir, "zmx")) {
			t.Errorf("process %d of %s outlived the script: %q", p.PID, dir, args.Argv)
		}
	}
}

func TestScratchPortalGivesARunOneDirectoryForEverythingAgainstZmx(t *testing.T) {
	cmd := scratchPortal(t, "/bin/sh", "-c", "env; exit 7")

	out, err := cmd.Output()

	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 7 {
		t.Fatalf("scratch-portal = %v, want the command's exit code, 7", err)
	}
	env := strings.Split(string(out), "\n")
	value := xdg.EnvSlice(env)
	dir := ownDir(t, value("ZMX_DIR"))
	for _, name := range append(pathVariables(), "HOME", "ZDOTDIR") {
		if !strings.HasPrefix(value(name), dir+"/") {
			t.Errorf("%s = %q, want it in %s", name, value(name), dir)
		}
	}
	for _, name := range []string{"ZMX_SESSION", "ZMX_SESSION_PREFIX", "TMUX", "TMUX_PANE", "PORTAL_LOG_LEVEL"} {
		if slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, name+"=") }) {
			t.Errorf("%s = %q passes to the run, want it gone", name, value(name))
		}
	}
	if want := filepath.Join(dir, "bin") + ":" + filepath.Dir(zmxtest.Binary(t)) + ":"; !strings.HasPrefix(value("PATH"), want) {
		t.Errorf("PATH = %q, want the build and its zmx first: %s", value("PATH"), want)
	}
	assertScratchGone(t, dir)
}

func TestScratchPortalRunsTheBuildAndEndsItsSessionsAgainstZmx(t *testing.T) {
	cmd := scratchPortal(t, "/bin/sh", "-c", strings.Join([]string{
		"set -e",
		`echo "$ZMX_DIR"`,
		`mkdir "$HOME/myproj"`,
		`portal open -p "$HOME/myproj" >&2`,
		"portal list --short",
		"zmx list --short",
		"/bin/sh -lc 'command -v portal'",
	}, "\n"))
	var stderr strings.Builder
	cmd.Stderr = &stderr

	out, err := cmd.Output()

	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	dir := ownDir(t, lines[0])
	if err != nil || len(lines) != 5 {
		t.Fatalf("scratch-portal = %v, printing %q, want 5 lines\n%s", err, lines, &stderr)
	}
	if !strings.HasPrefix(lines[1], "myproj-") {
		t.Errorf("portal list = %q, want the session portal open made", lines[1])
	}
	if running := lines[2:4]; !slices.Contains(running, "_portal-saver") || !slices.Contains(running, lines[1]) {
		t.Errorf("zmx list = %q, want the session and Portal's saver", running)
	}
	if want := filepath.Join(dir, "bin", "portal"); lines[4] != want {
		t.Errorf("a login shell's portal = %q, want the build, %s", lines[4], want)
	}
	assertScratchGone(t, dir)
}
