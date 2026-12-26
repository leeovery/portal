package tui

import (
	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/theme"
)

// The bubbles/list built-in dot glyph; the restyle recolours it, nothing else.
const paginationDotGlyph = "•"

// The footer content paints its own canvas; this only ensures the bubbles/list
// wrapper around the footer area carries it too.
func canvasHelpStyles(l *list.Model, th theme.Theme) {
	canvas := th.Canvas.Color()
	l.Styles.HelpStyle = l.Styles.HelpStyle.Background(canvas)
}

func colourlessHelpStyles(l *list.Model) {
	l.Styles.HelpStyle = l.Styles.HelpStyle.UnsetBackground()
}

// Re-pointed rather than unset, or a frame that shows it paints the library's grey.
func canvasNoItemsStyle(l *list.Model, th theme.Theme) {
	l.Styles.NoItems = lipgloss.NewStyle().
		Foreground(th.TextMuted.Color()).
		Background(th.Canvas.Color())
}

func colourlessNoItemsStyle(l *list.Model) {
	l.Styles.NoItems = lipgloss.NewStyle()
}

// list.New reads the dot styles into Paginator.ActiveDot/InactiveDot once at
// construction, so the restyled dots must be re-fed into the live paginator.
func canvasPaginationDots(l *list.Model, th theme.Theme) {
	canvas := th.Canvas.Color()
	l.Styles.ActivePaginationDot = lipgloss.NewStyle().
		Foreground(th.AccentPrimary.Color()).
		Background(canvas).
		SetString(paginationDotGlyph)
	l.Styles.InactivePaginationDot = lipgloss.NewStyle().
		Foreground(th.TextFaint.Color()).
		Background(canvas).
		SetString(paginationDotGlyph)
	l.Paginator.ActiveDot = l.Styles.ActivePaginationDot.String()
	l.Paginator.InactiveDot = l.Styles.InactivePaginationDot.String()
	centrePaginationRow(l, lipgloss.NewStyle().Background(canvas))
}

func colourlessPaginationDots(l *list.Model) {
	l.Styles.ActivePaginationDot = lipgloss.NewStyle().SetString(paginationDotGlyph)
	l.Styles.InactivePaginationDot = lipgloss.NewStyle().SetString(paginationDotGlyph)
	l.Paginator.ActiveDot = l.Styles.ActivePaginationDot.String()
	l.Paginator.InactiveDot = l.Styles.InactivePaginationDot.String()
	centrePaginationRow(l, lipgloss.NewStyle())
}

// sizeList sizes l so its page count, and with it whether the pagination row
// shows, follows from its items and size alone, as a fresh draw's does.
// bubbles/list budgets that row by the page count it had before the size: one
// page budgets none, so a resize into paging would keep a row too many and
// push whatever is under the list off the foot. Sized as one page, then again
// by the page count that gives, the budget holds the row exactly when it shows.
func sizeList(l *list.Model, width, height int) {
	l.Paginator.TotalPages = 1
	l.SetSize(width, height)
	l.SetSize(width, height)
}

// Centred across the list width, not the terminal width. Must be re-run after
// each SetSize so the pinned width stays current.
func centrePaginationRow(l *list.Model, base lipgloss.Style) {
	l.Styles.PaginationStyle = base.Width(l.Width()).Align(lipgloss.Center)
}

func applyListCanvasMode(l *list.Model, delegate list.ItemDelegate, th theme.Theme, colourless bool) {
	l.SetDelegate(delegate)
	if colourless {
		colourlessHelpStyles(l)
		colourlessNoItemsStyle(l)
		colourlessPaginationDots(l)
		l.Styles.ArabicPagination = lipgloss.NewStyle()
		l.Styles.TitleBar = l.Styles.TitleBar.UnsetBackground()
		l.Styles.Title = stripListTitleColours(l.Styles.Title)
		return
	}
	canvasHelpStyles(l, th)
	canvasNoItemsStyle(l, th)
	canvasPaginationDots(l, th)
	// bubbles/list escalates to the arabic form when the dot row outgrows the
	// list width; unrepointed it keeps the library's own grey, which belongs to
	// no theme.
	l.Styles.ArabicPagination = lipgloss.NewStyle().
		Foreground(th.TextMuted.Color()).
		Background(th.Canvas.Color())
	// Background the title bar so its left-pad cells are canvas, not terminal bg.
	l.Styles.TitleBar = l.Styles.TitleBar.Background(th.Canvas.Color())
	l.Styles.Title = stripListTitleColours(l.Styles.Title)
}

func stripListTitleColours(title lipgloss.Style) lipgloss.Style {
	return title.UnsetBackground().UnsetForeground()
}
