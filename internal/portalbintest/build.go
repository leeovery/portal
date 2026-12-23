// Package portalbintest builds the portal CLI for a test to run, once per test
// process, and finds the project's root. It depends on nothing beyond stdlib
// and testing, so any test package can import it. Production code must not.
package portalbintest

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

// ProjectRoot returns the nearest ancestor of the working directory containing
// go.mod, so a `go build` can be anchored regardless of which package's test
// binary is running.
func ProjectRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("getwd: %w", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found above %s", dir)
		}
		dir = parent
	}
}

// run is a package's run of its tests, and the directory of the binary its
// first Build compiles, empty until then: a test binary run again as a helper,
// which a test may kill before it can tidy, builds nothing and so makes none.
type run struct{ dir string }

// current is the run under way, nil outside Run.
var current *run

// Run runs a package's tests, m.Run, keeping the binary its first Build
// compiles for the rest and removing it once they end, and returns their exit
// code. The TestMain of a package whose tests call Build calls it.
func Run(tests func() int) int {
	outside := current
	current = &run{}
	defer func() {
		if err := os.RemoveAll(current.dir); err != nil {
			fmt.Fprintf(os.Stderr, "portalbintest: remove the built binary: %v\n", err)
		}
		current = outside
	}()
	return tests()
}

// makeDir makes the directory the run under way keeps its binary in.
func makeDir() (string, error) {
	if current == nil {
		return "", errors.New("the package's TestMain must run its tests through portalbintest.Run")
	}
	// Under GOTMPDIR when it is set, as t.TempDir is: a hard link can't cross
	// from one volume to another.
	dir, err := os.MkdirTemp(os.Getenv("GOTMPDIR"), "portal-test-binary")
	if err != nil {
		return "", err
	}
	current.dir = dir
	return dir, nil
}

// built is the binary every Build of this process links, compiled by the first.
var built = sync.OnceValues(func() (string, error) {
	dir, err := makeDir()
	if err != nil {
		return "", err
	}
	return compile(dir)
})

// Build returns the absolute path of the portal CLI, named portal in a fresh
// t.TempDir, failing the test if it can't be built. It is compiled once per
// test process and hard-linked into each test's directory, so every Build is
// one build of Portal, its dev version the same.
func Build(t *testing.T) string {
	t.Helper()
	binary, err := built()
	if err != nil {
		t.Fatalf("build portal: %v", err)
	}
	link := filepath.Join(t.TempDir(), "portal")
	if err := os.Link(binary, link); err != nil {
		t.Fatalf("link portal: %v", err)
	}
	return link
}

// compile builds the portal CLI into dir and returns its path. -tags
// integration is load-bearing: it compiles in the daemon-pgrep sandbox, so a
// subprocess bootstrap's orphan sweep honours the cross-process ownership
// registry and can never SIGKILL the developer's live daemon. The shipped
// release binary is built without the tag.
func compile(dir string) (string, error) {
	root, err := ProjectRoot()
	if err != nil {
		return "", fmt.Errorf("locate project root: %w", err)
	}
	binary := filepath.Join(dir, "portal")
	cmd := exec.Command("go", "build", "-tags", "integration", "-o", binary, ".")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go build: %w\n%s", err, out)
	}
	return binary, nil
}
