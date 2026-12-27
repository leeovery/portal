package tui

import (
	"fmt"

	"github.com/leeovery/portal/internal/theme"
)

const noMatchesGlyph = "∅"

const noMatchesHint = "⌫ to widen the search · esc to clear the filter"

// Literal quote bytes, never %q, so the query renders byte-exact.
func formatNoMatchesMessage(query string) string {
	return fmt.Sprintf(`No sessions match "%s"`, query)
}

// The active non-empty query keeps this distinct from the empty-sessions state.
func (m Model) sessionListNoMatches() bool {
	return m.sessionList.searching() && len(m.sessionList.matches) == 0
}

func renderNoMatchesBody(query string, width, height int, th theme.Theme, colourless bool) string {
	return renderEmptyStateBody(noMatchesGlyph, formatNoMatchesMessage(query), noMatchesHint, width, height, th, colourless)
}
