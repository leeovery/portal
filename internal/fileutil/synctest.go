package fileutil

import (
	"os"
	"testing"
)

// FailDirSyncForTest makes the directory sync after every rename answer err
// for the duration of the test, as a failing disk would once the file is
// replaced.
func FailDirSyncForTest(t testing.TB, err error) {
	t.Helper()
	prev := syncDir
	syncDir = func(string) error { return err }
	t.Cleanup(func() { syncDir = prev })
}

// AsTempSyncsForTest runs run, handed the temp file's path, as each write's
// new content is about to be synced, its rename still to come, for the duration
// of the test.
func AsTempSyncsForTest(t testing.TB, run func(temp string)) {
	t.Helper()
	prev := syncFile
	syncFile = func(f *os.File) error {
		run(f.Name())
		return prev(f)
	}
	t.Cleanup(func() { syncFile = prev })
}
