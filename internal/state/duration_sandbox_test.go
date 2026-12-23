//go:build integration

package state

import (
	"testing"
	"time"
)

func TestSandboxDuration(t *testing.T) {
	const env = "PORTAL_TEST_SOME_WAIT"

	t.Run("it is production's while a test names none", func(t *testing.T) {
		t.Setenv(env, "")
		if got := SandboxDuration(env, time.Minute); got != time.Minute {
			t.Errorf("SandboxDuration = %s, want %s", got, time.Minute)
		}
	})

	t.Run("it is the one a test names", func(t *testing.T) {
		t.Setenv(env, "250ms")
		if got := SandboxDuration(env, time.Minute); got != 250*time.Millisecond {
			t.Errorf("SandboxDuration = %s, want the 250ms named", got)
		}
	})

	t.Run("one it can't parse panics, never production's", func(t *testing.T) {
		t.Setenv(env, "soon")
		defer func() {
			if recover() == nil {
				t.Error("SandboxDuration took a duration it can't parse, want a panic")
			}
		}()
		SandboxDuration(env, time.Minute)
	})
}
