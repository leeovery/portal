//go:build !integration

package saver

import "time"

// Every non-integration build drops after dropAfter: the drop wait sandbox is
// the integration build's alone.
func sandboxDropAfter(wait time.Duration) time.Duration { return wait }
