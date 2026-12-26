package portalbintest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// PinToolchainCaches re-exports the cache locations the Go toolchain would
// otherwise derive from HOME, so a subprocess `go build` keeps using the
// developer's caches once HOME is poisoned rather than re-downloading every
// module into the temp home and leaving a read-only cache there that the run's
// own cleanup cannot remove. The values come from the toolchain rather than
// being rebuilt from the pre-poison home, so an explicitly configured cache is
// honoured instead of overwritten with the default.
//
// A test binary a test re-executes inherits both, already pinned, along with
// a HOME some earlier re-execution's TestMain poisoned beneath the test's own
// temp dir. It runs no `go` then: the toolchain writes its telemetry under
// HOME, and a telemetry process outliving the command races that test's
// TempDir cleanup.
func PinToolchainCaches() error {
	names := []string{"GOMODCACHE", "GOCACHE"}
	if !slices.ContainsFunc(names, func(name string) bool { return !filepath.IsAbs(os.Getenv(name)) }) {
		return nil
	}

	out, err := exec.Command("go", append([]string{"env"}, names...)...).Output()
	if err != nil {
		return fmt.Errorf("go env %s: %w", strings.Join(names, " "), err)
	}

	values := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(values) != len(names) {
		return fmt.Errorf("go env %s: got %d values, want %d", strings.Join(names, " "), len(values), len(names))
	}

	for i, name := range names {
		value := strings.TrimSpace(values[i])
		if !filepath.IsAbs(value) {
			return fmt.Errorf("go env %s = %q is not an absolute path", name, value)
		}
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	return nil
}
