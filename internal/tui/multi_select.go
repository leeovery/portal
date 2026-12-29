package tui

import (
	"maps"

	tea "charm.land/bubbletea/v2"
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

// Entry or a toggle on a header row (or an empty list) marks nothing rather than
// being special-cased.
func (m Model) handleMultiSelectToggle() (tea.Model, tea.Cmd) {
	if !m.multiSelectMode {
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

// opensPicked reports whether Enter in a pick does what it is for: with two or more
// marked it needs windows, which Portal can't open in every terminal.
func (m Model) opensPicked() bool { return len(m.selectedSessions) < 2 || !m.DetectUnsupported() }

// exitMultiSelect ends the pick. A prompt over it that has closed uncovers the list as it
// was in the pick, since its end changes what the header names, and maybe the bands.
func (m Model) exitMultiSelect() Model {
	m.uncover()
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
