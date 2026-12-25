package resolver

import (
	"context"
	"os"
	"testing"
	"time"
)

func GitRunnerWithin(ctx context.Context, bound time.Duration) GitRunner {
	return GitRunner{ctx: ctx, bound: bound}
}

// StubStatForTest has the look for a directory answered by fn, within bound.
func StubStatForTest(t *testing.T, bound time.Duration, fn func(string) (os.FileInfo, error)) {
	t.Helper()
	wasStat, wasBound := stat, diskBound
	stat, diskBound = fn, bound
	t.Cleanup(func() { stat, diskBound = wasStat, wasBound })
}
