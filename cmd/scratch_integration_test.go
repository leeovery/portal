//go:build integration

package cmd_test

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/portaltest"
	"github.com/leeovery/portal/internal/xdg"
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
