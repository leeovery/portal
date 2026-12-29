package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/theme"
)

const (
	// Upper one-eighth block: the rule lands at the top edge of its cell,
	// opening room below it before the key row (the header rule mirrors it low).
	footerRuleGlyph      = "▔"
	footerKeyLabelGap    = " "
	footerEntrySeparator = " · "
)

func footerTopRule(w int, colour theme.Token, th theme.Theme, colourless bool) string {
	rule := strings.Repeat(footerRuleGlyph, w)
	return headerStyle(colour, th, colourless).Render(rule)
}

// `? help` is the escape hatch that makes every dropped entry recoverable, so
// the anchor survives while it fits and the left cluster gives way beneath it.
func assembleRightAnchoredRow(left string, leftWidth int, rightSeg string, rightWidth, w int, th theme.Theme, colourless bool) string {
	if rightSeg == "" {
		return headerPadRight(left, leftWidth, w, th, colourless)
	}
	if leftWidth+1+rightWidth <= w {
		spacerWidth := w - leftWidth - rightWidth
		spacer := headerCanvasBg(th, colourless).Render(strings.Repeat(" ", spacerWidth))
		return lipgloss.JoinHorizontal(lipgloss.Top, left, spacer, rightSeg)
	}
	if rightWidth <= w {
		return headerPadLeft(rightSeg, rightWidth, w, th, colourless)
	}
	return headerPadRight("", 0, w, th, colourless)
}
