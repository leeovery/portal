package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/theme"
)

const (
	fullWordmark          = "P O R T A L"
	headerCompactWordmark = "PORTAL"
	headerCaret           = "▌"
	// Lower one-eighth block: sits at the bottom edge of its cell (unlike `─`)
	// and draws as one continuous bar with no inter-cell dashing (unlike `_`).
	headerRuleGlyph = "▁"
)

const headerFallbackWidth = 80

// headerWordmarkMinWidth is the width below which the wordmark collapses to its
// compact form: that of the wordmark and its caret.
const headerWordmarkMinWidth = 13

// The budget computation and the render must resolve width through here, or
// they disagree on the header's height.
func headerWidthOrFallback(width int) int {
	if width <= 0 {
		return headerFallbackWidth
	}
	return width
}

func headerStyle(fg theme.Token, th theme.Theme, colourless bool) lipgloss.Style {
	if colourless {
		return lipgloss.NewStyle()
	}
	return lipgloss.NewStyle().
		Foreground(fg.Color()).
		Background(th.Canvas.Color())
}

// Structural spacers must be painted so gaps are canvas, not terminal-bg islands.
func headerCanvasBg(th theme.Theme, colourless bool) lipgloss.Style {
	if colourless {
		return lipgloss.NewStyle()
	}
	return lipgloss.NewStyle().Background(th.Canvas.Color())
}

func headerWordmarkFor(width int) string {
	if width < headerWordmarkMinWidth {
		return headerCompactWordmark
	}
	return fullWordmark
}

// The panel's rule shares the page header's lane, so it renders here too — a
// change of glyph must move both.
func ruleOfWidth(w int, colour theme.Token, th theme.Theme, colourless bool) string {
	rule := strings.Repeat(headerRuleGlyph, max(w, 0))
	return headerStyle(colour, th, colourless).Render(rule)
}

func headerSeparatorRule(width int, colour theme.Token, th theme.Theme, colourless bool) string {
	return ruleOfWidth(headerWidthOrFallback(width), colour, th, colourless)
}

func blankCanvasRow(w int, th theme.Theme, colourless bool) string {
	return headerCanvasBg(th, colourless).Render(strings.Repeat(" ", w))
}

// headerBlockUnder is the header block, band its row and its rule in colour. No blank row parts the band
// from the rule: it reads taller than the one-row gutter over the band and
// unbalances the wordmark. The blank under it belongs here, so what follows the
// block starts on its first line.
func headerBlockUnder(band string, colour theme.Token, w int, th theme.Theme, colourless bool) string {
	rule := headerSeparatorRule(w, colour, th, colourless)
	blank := blankCanvasRow(w, th, colourless)
	return lipgloss.JoinVertical(lipgloss.Left, band, rule, blank)
}

func headerWordmark(w int, caret lipgloss.Style, th theme.Theme, colourless bool) string {
	wordmark := headerStyle(th.TextPrimary, th, colourless).Bold(true).Render(headerWordmarkFor(w) + " ")
	return wordmark + caret.Render(headerCaret)
}

func padRightWithStyle(seg string, segWidth, w int, fill lipgloss.Style) string {
	if segWidth >= w {
		return seg
	}
	pad := fill.Render(strings.Repeat(" ", w-segWidth))
	return lipgloss.JoinHorizontal(lipgloss.Top, seg, pad)
}

func headerPadRight(seg string, segWidth, w int, th theme.Theme, colourless bool) string {
	return padRightWithStyle(seg, segWidth, w, headerCanvasBg(th, colourless))
}

func headerPadLeft(seg string, segWidth, w int, th theme.Theme, colourless bool) string {
	if segWidth >= w {
		return seg
	}
	pad := headerCanvasBg(th, colourless).Render(strings.Repeat(" ", w-segWidth))
	return lipgloss.JoinHorizontal(lipgloss.Top, pad, seg)
}

// headerRow is a header's row, exactly width cells: left, and hint at its end where
// there is room.
func headerRow(left, hint string, width int, th theme.Theme, colourless bool) string {
	w := headerWidthOrFallback(width)
	leftWidth := lipgloss.Width(left)
	hintWidth := lipgloss.Width(hint)

	if leftWidth >= w || leftWidth+1+hintWidth > w {
		return headerPadRight(left, leftWidth, w, th, colourless)
	}

	spacerWidth := w - leftWidth - hintWidth
	spacer := headerCanvasBg(th, colourless).Render(strings.Repeat(" ", spacerWidth))
	return lipgloss.JoinHorizontal(lipgloss.Top, left, spacer, hint)
}

// headerBandRows is the rows of the header over its rule.
const headerBandRows = 1

// headerRows is how many rows the header block takes, at any width, and footerRows
// the footer: a rule and the keys.
const (
	headerRows = headerBandRows + 2
	footerRows = 2
)
