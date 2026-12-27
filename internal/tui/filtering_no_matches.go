package tui

import (
	"fmt"

	"github.com/leeovery/portal/internal/theme"
)

const noMatchesGlyph = "∅"

const (
	noMatchesHint     = "⌫ to widen the search"
	noMatchesLeftHint = "/ to type again"
	noMatchesEscHint  = "esc to clear"
)

// Literal quote bytes, never %q, so the query renders byte-exact.
func formatNoMatchesMessage(query string) string {
	return fmt.Sprintf(`No sessions match "%s"`, query)
}

// The active non-empty query keeps this distinct from the empty-sessions state.
func (m Model) sessionListNoMatches() bool {
	return m.sessionList.searching() && len(m.sessionList.matches) == 0
}

// noMatchesWayOut is how to have matches again, as the keys are now.
func (m Model) noMatchesWayOut() string {
	finding := m.sessionList.SettingFilter()
	hint := noMatchesLeftHint
	if finding {
		hint = noMatchesHint
	}
	// Once the box has closed Esc may be for the pick, or for the preview.
	if (finding || !m.multiSelectMode) && !m.escClosesPreview() {
		hint += footerEntrySeparator + noMatchesEscHint
	}
	return hint
}

func renderNoMatchesBody(query, hint string, width, height int, th theme.Theme, colourless bool) string {
	return renderEmptyStateBody(noMatchesGlyph, formatNoMatchesMessage(query), hint, width, height, th, colourless)
}
