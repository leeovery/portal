package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/xdg"
)

// ambientHomeAtInit is the developer's own HOME, captured during package
// initialisation — which runs before TestMain replaces it with the per-run
// temp home, so it is the one reading of the real home the poison cannot hide.
var ambientHomeAtInit = os.Getenv("HOME")

// requirePoisonedHome refuses to hand back a home the package-wide poison did
// not replace, under which a default config path is the developer's own.
func requirePoisonedHome(t *testing.T) string {
	t.Helper()

	home := os.Getenv("HOME")
	if home == "" || home == ambientHomeAtInit {
		t.Fatalf("HOME = %q is not poisoned package-wide; a default config path is one of the developer's real config files", home)
	}

	info, err := os.Stat(home)
	if err != nil {
		t.Fatalf("poisoned HOME %q: %v", home, err)
	}
	if !info.IsDir() {
		t.Fatalf("poisoned HOME %q is not a directory", home)
	}

	return home
}

func TestPackageWideHomePoison(t *testing.T) {
	t.Run("it resolves a default config path under the package-wide poisoned HOME when a subtest pins none", func(t *testing.T) {
		home := requirePoisonedHome(t)

		got, err := xdg.ConfigFilePath(xdg.OSEnv, xdg.ConfigFileID{EnvVar: "TEST_HOME_POISON_UNSET", Filename: "projects.json"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := filepath.Join(home, ".config", "portal", "projects.json")
		if got != want {
			t.Errorf("ConfigFilePath() = %q, want %q", got, want)
		}
	})

	// The Go toolchain derives its caches from HOME, so without this a subprocess
	// `go build` would re-download every module into the temp home and leave a
	// read-only cache there that the run's own cleanup cannot remove.
	t.Run("it keeps the toolchain's caches outside the poisoned HOME", func(t *testing.T) {
		home := requirePoisonedHome(t)

		for _, name := range []string{"GOMODCACHE", "GOCACHE"} {
			value := os.Getenv(name)
			if value == "" {
				t.Errorf("%s is unset; a subprocess build would resolve it under the poisoned HOME", name)
				continue
			}
			if !filepath.IsAbs(value) {
				t.Errorf("%s = %q is not an absolute path", name, value)
				continue
			}
			if rel, err := filepath.Rel(home, value); err == nil && !strings.HasPrefix(rel, "..") {
				t.Errorf("%s = %q lies under the poisoned HOME %q", name, value, home)
			}
		}
	})

	t.Run("it still honours a subtest's own HOME pin over the package-wide poison", func(t *testing.T) {
		poisoned := requirePoisonedHome(t)
		homeDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		t.Setenv("XDG_CONFIG_HOME", "")

		got, err := xdg.ConfigFilePath(xdg.OSEnv, xdg.ConfigFileID{EnvVar: "TEST_HOME_POISON_PINNED", Filename: "projects.json"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := filepath.Join(homeDir, ".config", "portal", "projects.json")
		if got != want {
			t.Errorf("ConfigFilePath() = %q, want %q", got, want)
		}
		if got == filepath.Join(poisoned, ".config", "portal", "projects.json") {
			t.Errorf("ConfigFilePath() resolved under the poisoned home %q despite the subtest's own pin", poisoned)
		}
	})
}
