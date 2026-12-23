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

// Re-pointed rather than unset because it reaches a rendered frame: the
// command-pending + zero-projects frame would otherwise paint the library's grey.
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

// Centred across the list width, not the terminal width. Must be re-run after
// each SetSize so the pinned width stays current.
func centrePaginationRow(l *list.Model, base lipgloss.Style) {
	l.Styles.PaginationStyle = base.Width(l.Width()).Align(lipgloss.Center)
}

// The title-bar geometry is deliberately not here — only the two page lists carry
// it (applyPageListCanvasMode).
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
		Foreground(th.TextFaint.Color()).
		Background(th.Canvas.Color())
	// Background the title bar so its left-pad cells are canvas, not terminal bg.
	l.Styles.TitleBar = l.Styles.TitleBar.Background(th.Canvas.Color())
	l.Styles.Title = stripListTitleColours(l.Styles.Title)
}

// Layered over the background the shared sequence just set, so the gap row
// inherits the canvas.
func applyPageListCanvasMode(l *list.Model, delegate list.ItemDelegate, th theme.Theme, colourless bool) {
	applyListCanvasMode(l, delegate, th, colourless)
	l.Styles.TitleBar = listTitleBarStyle(l.Styles.TitleBar)
}

// Unset rather than re-pointed: the section-header surgery replaces the whole
// title line, so nothing paints the box.
func stripListTitleColours(title lipgloss.Style) lipgloss.Style {
	return title.UnsetBackground().UnsetForeground()
}

// One row of the page's vertical rhythm, not just padding; consumers measure it
// through listTitleBarStyle rather than restating the count.
const listTitleBarBottomGap = 1

// PaddingLeft(0) keeps the filter input at the same column as everything else;
// PaddingBottom makes the title bar two lines, which bubbles/list auto-budgets
// from the item area. applySectionHeader's surgery replaces only line 0.
func listTitleBarStyle(base lipgloss.Style) lipgloss.Style {
	return base.PaddingLeft(0).PaddingBottom(listTitleBarBottomGap)
}

// Measured through the real renderer, never restated, so the slide-over lands its
// label on the page's header row by construction.
func sectionHeaderBlockRows() int {
	return lipgloss.Height(listTitleBarStyle(lipgloss.NewStyle()).
		Render(renderSectionHeaderRow("", 0, theme.Theme{}, true)))
}

func (m *Model) styleFilterInput() {
	m.styleListFilterInput(&m.sessionList)
	m.styleListFilterInput(&m.projectList)
}

// No .Background(canvas) here deliberately — the input renders over the canvas
// the title bar already paints. Blink is off so captured frames are deterministic.
func (m *Model) styleListFilterInput(l *list.Model) {
	l.FilterInput.Prompt = filterPromptPrefix
	styles := l.FilterInput.Styles()
	if m.colourless {
		// Pin hue-free styles so no accent SGR is emitted at all, beyond what
		// the writer layer would strip.
		styles.Focused.Prompt = lipgloss.NewStyle()
		styles.Focused.Text = lipgloss.NewStyle()
		styles.Cursor.Color = lipgloss.NoColor{}
		styles.Cursor.Blink = false
		l.FilterInput.SetStyles(styles)
		return
	}
	attention := m.themeState.active.AccentAttention.Color()
	styles.Focused.Prompt = lipgloss.NewStyle().Foreground(attention)
	styles.Focused.Text = lipgloss.NewStyle().Foreground(attention)
	styles.Cursor.Color = attention
	styles.Cursor.Blink = false
	l.FilterInput.SetStyles(styles)
}
