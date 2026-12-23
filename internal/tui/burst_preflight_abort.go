package tui

import (
	"github.com/leeovery/portal/internal/spawn"
)

// handlePreflightAbort says why nothing opened and stays in multi-select mode.
// A session gone loses its mark, so a second Enter proceeds without it; one not
// answering keeps its own, so a second Enter asks it again.
func (m Model) handlePreflightAbort(msg spawnAbortMsg) Model {
	m.emitPreflightAbort(msg.Refused)
	for _, name := range msg.Refused.Gone {
		delete(m.selectedSessions, name)
	}
	(&m).resetBurstState()
	(&m).raiseAbortBanner(msg.Refused)
	return m
}

func WithInitialGoneFlagged(names []string) Option {
	return func(m *Model) {
		if len(names) == 0 {
			return
		}
		m.raiseAbortBanner(spawn.PreflightResult{Gone: names})
	}
}

func (m *Model) raiseAbortBanner(refused spawn.PreflightResult) {
	m.abortBannerText = refused.Message()
	m.goneFlagged = make(map[string]struct{}, len(refused.Gone))
	for _, name := range refused.Gone {
		m.goneFlagged[name] = struct{}{}
	}
	m.refreshSessionDelegate()
}

func (m *Model) clearAbortBanner() {
	m.abortBannerText = ""
	m.goneFlagged = nil
	m.refreshSessionDelegate()
}
