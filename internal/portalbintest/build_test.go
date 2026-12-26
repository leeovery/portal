//go:build integration

// This file builds the portal CLI, so it lives in the integration lane: the
// unit lane compiles no portal binary.

package portalbintest_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/portalbintest"
	"github.com/leeovery/portal/internal/portaltest"
)

func TestBuild(t *testing.T) {
	first, second := portalbintest.Build(t), portalbintest.Build(t)

	if first == second || filepath.Base(first) != "portal" || !filepath.IsAbs(first) {
		t.Errorf("Build = %q, then %q; want a portal in a directory of each call's own", first, second)
	}
	a, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.Stat(second)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(a, b) {
		t.Error("the second Build compiled a binary of its own, want the first's linked")
	}
	version := exec.Command(second, "version")
	version.Env, _ = portaltest.IsolateStateForTest(t)
	if out, err := version.CombinedOutput(); err != nil {
		t.Errorf("portal version = %v\n%s", err, out)
	}
}
