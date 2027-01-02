package tui

import (
	"maps"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/theme"
)

// pruneSelectionToLiveSessions unmarks each session no longer listed, or killed.
func (m *Model) pruneSelectionToLiveSessions() {
	if len(m.selectedSessions) == 0 {
		return
	}
	for name := range m.selectedSessions {
		if _, listed := m.sessionNamed(name); !listed {
			delete(m.selectedSessions, name)
		}
	}
}

// Entry or a toggle on a header row (or an empty list) marks nothing rather than
// being special-cased. A killed session can't be picked, nor a pick begun on one.
func (m Model) handleMultiSelectToggle() (tea.Model, tea.Cmd) {
	if s, on := m.chosenSession(); on && !s.Session.takes(pickKey) {
		return m, nil
	}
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

// ruleColour is the colour of the page's two rules, the one under its header and the one over
// its footer: that of the marks while sessions are picked.
func (m Model) ruleColour() theme.Token {
	if m.multiSelectMode {
		return m.themeState.active.AccentPrimary
	}
	return m.themeState.active.Border
}

// exitMultiSelect ends the pick. A prompt over it that has closed uncovers the list as it
// was in the pick, since its end changes what the header names, and maybe the bands. With
// no pick there is none to keep, and a signpost may be about to cover it again.
func (m Model) exitMultiSelect() Model {
	if m.multiSelectMode {
		m.uncover()
	}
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
