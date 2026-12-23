//go:build !integration

package state

import (
	"testing"
	"time"
)

func TestSandboxDuration_ProductionBuildIgnoresIt(t *testing.T) {
	const env = "PORTAL_TEST_SOME_WAIT"
	t.Setenv(env, "1s")
	if got := SandboxDuration(env, time.Minute); got != time.Minute {
		t.Errorf("SandboxDuration = %s, want %s: a production build read the one a test named", got, time.Minute)
	}
}
