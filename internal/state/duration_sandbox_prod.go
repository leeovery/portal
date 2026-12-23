//go:build !integration

package state

import "time"

// SandboxDuration is d: naming another in the environment is the integration
// build's alone.
func SandboxDuration(_ string, d time.Duration) time.Duration { return d }
