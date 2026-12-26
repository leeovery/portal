package tui

import (
	"maps"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/spawn"
)

// pruneSelectionToLiveSessions unmarks each session no longer listed.
func (m *Model) pruneSelectionToLiveSessions() {
	if len(m.selectedSessions) == 0 {
		return
	}
	live := make(map[string]struct{}, len(m.sessions))
	for i := range m.sessions {
		live[m.sessions[i].Name] = struct{}{}
	}
	for name := range m.selectedSessions {
		if _, ok := live[name]; !ok {
			delete(m.selectedSessions, name)
		}
	}
}

// No ⚠ glyph (the band prepends it) and no "nothing opened" suffix — a pre-emptive
// block attempts nothing. It names neither the identity nor "see docs": on a named
// terminal it co-renders with the banner, which supplies both.
const (
	multiSelectBlockedUnsureFlash = "multi-select isn't available: " + spawn.UnsureTerminal
	multiSelectBlockedRemoteFlash = "multi-select isn't available over a remote connection"
	multiSelectBlockedNamedFlash  = "multi-select isn't available on this terminal"
)

func multiSelectBlockedFlashText(id spawn.Identity) string {
	switch {
	case id.Unsure:
		return multiSelectBlockedUnsureFlash
	case id.IsNull():
		return multiSelectBlockedRemoteFlash
	}
	return multiSelectBlockedNamedFlash
}

// Entry or a toggle on a header row (or an empty list) marks nothing rather than
// being special-cased, but for a filter that has lost its last match, where there is
// nothing to pick.
func (m Model) handleMultiSelectToggle() (tea.Model, tea.Cmd) {
	if m.sessionListNoMatches() {
		return m, nil
	}
	if !m.multiSelectMode {
		// Proactive block: on a resolved-unsupported terminal `m` must not open a
		// walkable dead-end mode whose Enter can never fire a burst. Detection
		// unwired reports false here, so `m` still enters the mode.
		if m.DetectUnsupported() {
			cmd := m.setFlash(multiSelectBlockedFlashText(m.detectIdentity))
			return m, cmd
		}
		m.multiSelectMode = true
		m.selectedSessions = map[string]struct{}{}
		if si, ok := m.chosenSession(); ok {
			m.selectedSessions[si.Session.Name] = struct{}{}
		}
		return m, nil
	}
	si, ok := m.chosenSession()
	if !ok {
		return m, nil
	}
	// A copy, since the model before this key, which tells what the key changed, has
	// the same map.
	marked := maps.Clone(m.selectedSessions)
	if marked == nil {
		marked = map[string]struct{}{}
	}
	name := si.Session.Name
	if _, was := marked[name]; was {
		delete(marked, name)
	} else {
		marked[name] = struct{}{}
	}
	m.selectedSessions = marked
	return m, nil
}

func (m Model) exitMultiSelect() Model {
	m.multiSelectMode = false
	m.selectedSessions = nil
	return m
}

// Commits the marked set; the cursor is irrelevant. N=0 exits the mode without
// opening anything — it is not a quit.
func (m Model) handleMultiSelectEnter() (tea.Model, tea.Cmd) {
	switch len(m.selectedSessions) {
	case 0:
		m = m.exitMultiSelect()
		return m, nil
	case 1:
		var name string
		// len == 1, so this ranges once, binding the sole key.
		for name = range m.selectedSessions {
		}
		return m.openSession(name)
	default:
		marked := m.orderedMarkedSessions()
		for _, name := range marked {
			if a := m.ending(name, openKeyGlyph); a != nil {
				return m.sayEnding(a)
			}
		}
		return m.beginBurst(marked)
	}
}
