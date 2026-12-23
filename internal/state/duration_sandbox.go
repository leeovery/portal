//go:build integration

package state

import (
	"fmt"
	"os"
	"time"
)

// Duration sandbox, integration builds only — duration_sandbox_prod.go
// supplies the inert stub for every other build.

// SandboxDuration is d, a wait production takes, unless env names another, as
// time.ParseDuration reads it, so a test need not wait the real one out. One
// it can't parse panics: running at d instead, a test would only wait in vain.
func SandboxDuration(env string, d time.Duration) time.Duration {
	named := os.Getenv(env)
	if named == "" {
		return d
	}
	sandboxed, err := time.ParseDuration(named)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", env, err))
	}
	return sandboxed
}
