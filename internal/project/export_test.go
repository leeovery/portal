package project

import (
	"path/filepath"
	"testing"
	"time"
)

var MountedUnder = mountedUnder

func SetLockTimeoutForTest(t *testing.T, d time.Duration) {
	t.Helper()
	was := lockTimeout
	lockTimeout = d
	t.Cleanup(func() { lockTimeout = was })
}

// WatchResolvesForTest calls watch before each path resolved on disk.
func WatchResolvesForTest(t *testing.T, watch func(path string)) {
	t.Helper()
	was := evalSymlinks
	evalSymlinks = func(path string) (string, error) {
		watch(path)
		return filepath.EvalSymlinks(path)
	}
	t.Cleanup(func() { evalSymlinks = was })
}
