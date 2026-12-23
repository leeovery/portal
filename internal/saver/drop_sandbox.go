//go:build integration

package saver

import (
	"fmt"
	"os"
	"time"
)

// Drop wait sandbox, integration builds only — drop_sandbox_prod.go supplies
// the inert stub for every other build.

// sandboxDropAfter is wait, unless DropAfterEnv names another. One it can't
// parse panics: judged by wait instead, a test would only wait in vain.
func sandboxDropAfter(wait time.Duration) time.Duration {
	named := os.Getenv(DropAfterEnv)
	if named == "" {
		return wait
	}
	d, err := time.ParseDuration(named)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", DropAfterEnv, err))
	}
	return d
}
