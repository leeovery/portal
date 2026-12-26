package project

import (
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

var MountedUnder = mountedUnder

func SetLockTimeoutForTest(t *testing.T, d time.Duration) {
	t.Helper()
	was := lockTimeout
	lockTimeout = d
	t.Cleanup(func() { lockTimeout = was })
}

// StickResolvesForTest has each path stuck says never answer, until the test, which
// is in a synctest bubble, ends.
func StickResolvesForTest(t *testing.T, stuck func(path string) bool) {
	t.Helper()
	was, free := evalSymlinks, make(chan struct{})
	evalSymlinks = func(path string) (string, error) {
		if stuck(path) {
			<-free
		}
		return filepath.EvalSymlinks(path)
	}
	t.Cleanup(func() {
		close(free)
		synctest.Wait()
		evalSymlinks = was
	})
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
