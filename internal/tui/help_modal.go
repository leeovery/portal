package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/theme"
)

const (
	helpTitleGlyph = "?"
	helpTitle      = "Keybindings"
	helpColumnGap  = "   "
	// Sized for the widest glyph ("Home/End") so labels share a left edge.
	helpKeyColumnWidth = 10
)

// Deliberately not a keymapEntry: an indicator binds no key.
type helpLegendEntry struct {
	indicator string
	label     string
}

// markMeanings is what the marks on the list say of their sessions. Two share a
// row, so the panel is no taller than a terminal of 37 rows has room for.
var markMeanings = []struct {
	marks   []sessionState
	meaning string
}{
	{[]sessionState{stateAsking}, "Asking: it can't go on without you"},
	{[]sessionState{stateWaiting}, "Waiting for your reply"},
	{[]sessionState{stateWorking}, "Working"},
	{[]sessionState{stateIdle}, "Idle"},
	{[]sessionState{stateRunning, stateShell}, "Running a program, or at its prompt"},
	{[]sessionState{stateAsleep, stateKilled}, "Asleep, or killed: opening it brings it back"},
	{[]sessionState{stateNotAnswering}, "Not answering"},
}

const attachedLegendLabel = "Session attached"

// sessionsMarkLegend is the dot of a session open in a terminal, then markMeanings, each
// drawn as the rows draw it.
func sessionsMarkLegend(th theme.Theme, colourless bool) []helpLegendEntry {
	dot := terminalDot(colourless)
	legend := make([]helpLegendEntry, 1, 1+len(markMeanings))
	legend[0] = helpLegendEntry{indicator: headerStyle(dot.ink.token(th), th, colourless).Render(dot.text), label: attachedLegendLabel}
	for _, row := range markMeanings {
		marks := make([]string, len(row.marks))
		for j, state := range row.marks {
			look := state.look()
			marks[j] = headerStyle(look.ink.token(th), th, colourless).Bold(look.ink.bold).Render(look.glyph)
		}
		legend = append(legend, helpLegendEntry{indicator: strings.Join(marks, headerStyle(th.TextMuted, th, colourless).Render("/")), label: row.meaning})
	}
	return legend
}

// helpModalLayout is the help panel: its title holds still, and the keys and
// the legend under them scroll. scrolls has the title name the scroll keys.
func helpModalLayout(entries []keymapEntry, legend []helpLegendEntry, scrolls bool, th theme.Theme, colourless bool) panelLayout {
	bodyRows := helpModalBodyRows(entries, th, colourless)
	legendRows := helpModalLegendRows(legend, th, colourless)

	// The title must be laid out here rather than inside framedPanelRows: its
	// width depends on contentWidth, since `esc close` right-aligns to it.
	contentWidth := lipgloss.Width(helpModalHeader(0, scrolls, th, colourless))
	for _, r := range slices.Concat(bodyRows, legendRows) {
		contentWidth = max(contentWidth, lipgloss.Width(r))
	}
	title := helpModalHeader(contentWidth, scrolls, th, colourless)

	compartments := [][]string{{title}, bodyRows}
	if len(legendRows) > 0 {
		compartments = append(compartments, legendRows)
	}
	return panelLayout{compartments: compartments, head: 1}
}

// helpModalHint is what the title says of the help modal's own keys, each as
// its descriptor names it; the scroll keys only where the body scrolls.
func helpModalHint(scrolls bool) string {
	var hints []string
	for _, e := range helpModalKeymap() {
		if e.Key == helpScrollKey && !scrolls {
			continue
		}
		hints = append(hints, e.Key+" "+e.Action)
	}
	return strings.Join(hints, footerEntrySeparator)
}

// The indicator arrives already rendered, so the glyph column takes it
// unstyled rather than re-colouring it.
func helpModalLegendRows(legend []helpLegendEntry, th theme.Theme, colourless bool) []string {
	rows := make([]string, 0, len(legend))
	for _, e := range legend {
		rows = append(rows, keyColumnRow(
			e.indicator, e.label,
			lipgloss.NewStyle(),
			headerStyle(th.TextSecondary, th, colourless),
			helpKeyColumnWidth, helpColumnGap, th, colourless,
		))
	}
	return rows
}

// At or below the natural width (including the width-0 probe) it renders at
// natural width rather than dropping the hint or wrapping.
func helpModalHeader(width int, scrolls bool, th theme.Theme, colourless bool) string {
	left := modalTitle(helpTitleGlyph, helpTitle, th, colourless)
	leftWidth := lipgloss.Width(left)

	dismiss := headerStyle(th.TextMuted, th, colourless).Render(helpModalHint(scrolls))
	dismissWidth := lipgloss.Width(dismiss)

	naturalWidth := leftWidth + 1 + dismissWidth
	spacerWidth := 1
	if width > naturalWidth {
		spacerWidth = width - leftWidth - dismissWidth
	}
	spacer := headerCanvasBg(th, colourless).Render(strings.Repeat(" ", spacerWidth))
	return lipgloss.JoinHorizontal(lipgloss.Top, left, spacer, dismiss)
}

// modalTitle is a modal's title as the help modal draws its own, its glyph in
// the accent.
func modalTitle(glyph, title string, th theme.Theme, colourless bool) string {
	return modalTitleIn(th.AccentPrimary, glyph, title, th, colourless)
}

// modalTitleIn is a modal's title, its glyph in accent, then title in bold
// primary text. Under NO_COLOR the glyph and the bold carry it.
func modalTitleIn(accent theme.Token, glyph, title string, th theme.Theme, colourless bool) string {
	glyphSeg := headerStyle(accent, th, colourless).Bold(true).Render(glyph)
	gap := headerCanvasBg(th, colourless).Render(" ")
	titleSeg := headerStyle(th.TextPrimary, th, colourless).Bold(true).Render(title)
	return lipgloss.JoinHorizontal(lipgloss.Top, glyphSeg, gap, titleSeg)
}

func helpModalBodyRows(entries []keymapEntry, th theme.Theme, colourless bool) []string {
	rows := make([]string, 0, len(entries))
	for _, e := range entries {
		// A help modal doesn't list the key that opens it.
		if e.Key == helpKey {
			continue
		}
		rows = append(rows, helpModalRow(e, th, colourless))
	}
	return rows
}

func helpModalRow(e keymapEntry, th theme.Theme, colourless bool) string {
	keyTok := th.AccentKey
	if isDestructiveHelpKey(e) {
		keyTok = th.StateDestructive
	}
	return keyColumnRow(
		helpKeyGlyph(e), helpActionLabel(e),
		headerStyle(keyTok, th, colourless).Bold(true),
		headerStyle(th.TextSecondary, th, colourless),
		helpKeyColumnWidth, helpColumnGap, th, colourless,
	)
}

func helpActionLabel(e keymapEntry) string {
	if e.HelpAction != "" {
		return e.HelpAction
	}
	return e.Action
}

func helpKeyGlyph(e keymapEntry) string {
	if e.HelpKey != "" {
		return e.HelpKey
	}
	return e.Key
}

// Reads the structural flag rather than matching key glyphs, so a future
// non-destructive `d`/`k` binding cannot render red.
func isDestructiveHelpKey(e keymapEntry) bool {
	return e.Destructive
}

// Key-exclusive: Esc must not fall through to the list's, which clears what is
// found or quits: over a list being found in it closes the help alone.
func (m Model) updateHelpModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch {
	case isRuneKey(keyMsg, "?") || keyIsCode(keyMsg, tea.KeyEscape):
		m.modal = modalNone
	case keyIsCode(keyMsg, tea.KeyUp):
		m.helpScroll = m.helpScrolledBy(-1)
	case keyIsCode(keyMsg, tea.KeyDown):
		m.helpScroll = m.helpScrolledBy(+1)
	}
	return m, nil
}

// helpScrolledBy is the help modal's scroll moved delta rows, held within
// what the room the modal has lets it scroll, from where it's drawn.
func (m Model) helpScrolledBy(delta int) int {
	entries, legend := m.helpModalEntries()
	furthest := helpModalLayout(entries, legend, false, m.themeState.active, m.colourless).maxOffset(modalRoom(m.contentHeight()))
	return min(max(min(m.helpScroll, furthest)+delta, 0), furthest)
}

// helpModalEntries are the keys and legend the help modal lists over the
// active page: filtered through the same slice the footer renders from, so a
// blocked key leaves both surfaces in lockstep.
func (m Model) helpModalEntries() ([]keymapEntry, []helpLegendEntry) {
	if m.previewForm() == previewWhole {
		return m.previewKeymap(), nil
	}
	return m.sessionsHelpKeymap(), sessionsMarkLegend(m.themeState.active, m.colourless)
}

// viewHelpModal is help over a cleared page, but over the whole-screen preview, which
// it leaves in view around it.
func (m Model) viewHelpModal() string {
	if m.fillsScreen() {
		return overlayCentred(m.viewWholePreview(), m.helpOverPreview())
	}
	entries, legend := m.helpModalEntries()
	return renderHelpModalOnClearedCanvas(entries, legend, m.helpScroll, m.contentWidth(), m.contentHeight(), m.themeState.active, m.colourless)
}

// helpOverPreview is the help panel as it is drawn over the whole-screen preview.
func (m Model) helpOverPreview() string {
	entries, legend := m.helpModalEntries()
	return renderHelpPanel(entries, legend, m.helpScroll, m.contentHeight(), m.themeState.active, m.colourless)
}

// overlayCentred is page with panel over the middle of it, cut to the page's width.
func overlayCentred(page, panel string) string {
	return over(page, centredOn(lipgloss.Width(page), lipgloss.Height(page), panel))
}

// over is page with panel over it.
func over(page string, panel placedPanel) string {
	return lipgloss.NewCompositor(lipgloss.NewLayer(page), lipgloss.NewLayer(panel.panel).X(panel.x).Y(panel.y).Z(1)).Render()
}

// placedPanel is a panel and the cells of its page it covers.
type placedPanel struct {
	panel      string
	x, y, w, h int
}

// centredOn is panel over the middle of a page w by h, cut to its width.
func centredOn(w, h int, panel string) placedPanel {
	rows := strings.Split(panel, "\n")
	for i, row := range rows {
		rows[i] = cutCells(row, w, "")
	}
	over := placedPanel{panel: strings.Join(rows, "\n"), h: len(rows)}
	over.w = lipgloss.Width(over.panel)
	over.x, over.y = (w-over.w)/2, max((h-over.h)/2, 0)
	return over
}

func (p placedPanel) covers(x, y int) bool {
	return x >= p.x && x < p.x+p.w && y >= p.y && y < p.y+p.h
}
