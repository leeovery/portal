package cmd

import (
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/state"
)

// openedSince records that a session has been opened since the sessions last
// stopped, which is all the telling of it anybody needs. Portal's own are none.
func openedSince(name string) {
	if backend.IsPortalOwned(name) {
		return
	}
	dir, err := state.Dir()
	if err == nil {
		err = tellStop(dir, "internal")
	}
	if err != nil {
		attachLogger.Debug("stop untold", "session", name, "error", err)
	}
}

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
