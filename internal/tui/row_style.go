package tui

import (
	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/theme"
)

const (
	selectorBar = "▌"
	// Fixed 2-cell column (glyph + trailing cell); a row without the bar renders
	// two blank cells, so what follows always starts at the same left edge.
	leftBarColumnWidth = 2
)

// nameBase is a name's weight wherever a page or a panel lists some: attributes
// alone, for rowTokenStyle to ink.
var nameBase = lipgloss.NewStyle().Bold(true)

func rowBgStyle(th theme.Theme, selected, colourless bool) lipgloss.Style {
	if colourless {
		return lipgloss.NewStyle()
	}
	if selected {
		return lipgloss.NewStyle().Background(th.BgSelection.Color())
	}
	return lipgloss.NewStyle().Background(th.Canvas.Color())
}

func rowTokenStyle(base lipgloss.Style, fg theme.Token, th theme.Theme, selected, colourless bool) lipgloss.Style {
	if colourless {
		return base
	}
	styled := base.Foreground(fg.Color())
	if selected {
		return styled.Background(th.BgSelection.Color())
	}
	return styled.Background(th.Canvas.Color())
}

// hasBar reports whether a list's row has selectorBar: the highlighted one, only where it
// has no tint to be told by, or one too faint for that as the terminal draws it.
func hasBar(selected, colourless, faintTint bool) bool {
	return selected && (colourless || faintTint)
}

func padTo(s string, n int) string { return s + spaces(n-lipgloss.Width(s)) }

func spaces(n int) string {
	if n <= 0 {
		return ""
	}
	b := make([]byte, n)
	for i := range b {
		b[i] = ' '
	}
	return string(b)
}
