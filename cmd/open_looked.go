package cmd

import (
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/state"
)

// look records that the session was looked at just now: this terminal has
// opened it, or is leaving it. An agent that finished there since the last look
// is then no news. A preview, a listing or a read of a session is no look, so
// nothing but an attach may record one.
func look(name string) {
	if backend.IsPortalOwned(name) {
		return
	}
	dir, err := state.Dir()
	if err == nil {
		err = state.Look(dir, name)
	}
	if err != nil {
		attachLogger.Debug("look unrecorded", "session", name, "error", err)
	}
}
