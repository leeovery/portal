package project

import (
	"testing"
	"time"
)

func SetLockTimeoutForTest(t *testing.T, d time.Duration) {
	t.Helper()
	was := lockTimeout
	lockTimeout = d
	t.Cleanup(func() { lockTimeout = was })
}
