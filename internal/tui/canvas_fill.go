package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

func canvasStyle(th theme.Theme) lipgloss.Style {
	return lipgloss.NewStyle().Background(th.Canvas.Color())
}

// Renders view as w by h painted cells: content taller than h is clamped, a
// shorter view padded with blank canvas rows. Each line is
// padded individually rather than via lipgloss.Place, which pads only beyond the
// single widest line. Under NO_COLOR the layout holds and every padding cell is a
// plain space with no background SGR.
func fillPaneCanvas(view string, w, h int, th theme.Theme, colourless bool) string {
	if colourless {
		return fillColourless(view, w, h)
	}
	canvas := canvasStyle(th)
	canvasBg := canvasBgParams(th.Canvas.Color())
	parser := ansi.NewParser()

	out := make([]string, 0, h)
	for line := range strings.SplitSeq(view, "\n") {
		if len(out) == h {
			break
		}
		out = append(out, padLineToCanvasWidth(backfillCanvasBackground(line, canvasBg, parser), w, canvas))
	}
	blank := canvas.Render(strings.Repeat(" ", w))
	for len(out) < h {
		out = append(out, blank)
	}
	return strings.Join(out, "\n")
}

// Deliberately paints no canvas background — the mode is undecided, so committing
// to either canvas here is the flip the gate exists to avoid.
func (m Model) blankFrame() string {
	w, h := m.termDims()
	blank := strings.Repeat(" ", w)
	lines := make([]string, h)
	for i := range lines {
		lines[i] = blank
	}
	return strings.Join(lines, "\n")
}

// The last layer over the composed page, bar the theme slide-over, which is
// composited on the way out so the fill never paints over a panel cell.
func (m Model) fillCanvas(view string) string {
	w, h := m.termDims()
	contentW := m.contentWidth()
	contentH := m.pageHeight()
	filled := fillPaneCanvas(view, contentW, contentH, m.themeState.active, m.colourless)
	content := m.overlayThemePanelOnContent(filled, contentW, contentH)
	// NO_COLOR: keep the layout, but every gutter cell is a plain space with no
	// background SGR.
	if m.colourless {
		return insetColourless(content, w, h, contentW, contentH)
	}
	return insetCanvasCanvas(strings.Split(content, "\n"), w, h, contentW, canvasStyle(m.themeState.active))
}

// The position is load-bearing: after the fill, because the panel is opaque and
// paints its own cells, so the fill's backfill and pad must not process them;
// before the gutter inset, because the panel's right edge is the content region's,
// not the terminal's.
func (m Model) overlayThemePanelOnContent(content string, contentW, contentH int) string {
	if !m.themePanel.open {
		return content
	}
	// Re-stamped per frame rather than trusted from the last size-apply: a band
	// raised or cleared by a message the panel never sees would otherwise leave
	// the panel a row out of step with the page under it.
	p := m.themePanel
	p.bandRows = m.pageBandHeight()
	panel := renderThemePanel(p, contentH, m.themeState.active, m.colourless)
	return overlayThemePanel(content, panel, contentW)
}

// Shared by both inset placers so coloured and colourless frames match in layout.
func gutterPadding(w, h, contentW, contentH int) (leftPad, rightPad, topPad, botPad int) {
	hGutter := w - contentW
	leftPad = hGutter / 2
	rightPad = hGutter - leftPad
	// The sessions page keeps no gutter under its footer, so an odd row goes on
	// top.
	vGutter := h - contentH
	topPad = (vGutter + 1) / 2
	botPad = vGutter - topPad
	return leftPad, rightPad, topPad, botPad
}

func insetCanvasCanvas(contentRows []string, w, h, contentW int, canvas lipgloss.Style) string {
	leftPad, rightPad, topPad, botPad := gutterPadding(w, h, contentW, len(contentRows))

	fullBlank := canvas.Render(strings.Repeat(" ", w))
	leftCol := ""
	if leftPad > 0 {
		leftCol = canvas.Render(strings.Repeat(" ", leftPad))
	}
	rightCol := ""
	if rightPad > 0 {
		rightCol = canvas.Render(strings.Repeat(" ", rightPad))
	}

	out := make([]string, 0, h)
	for range topPad {
		out = append(out, fullBlank)
	}
	for _, row := range contentRows {
		out = append(out, leftCol+row+rightCol)
	}
	for range botPad {
		out = append(out, fullBlank)
	}
	return strings.Join(out, "\n")
}

// Must keep fillPaneCanvas's line geometry; only the SGR-free padding differs.
func fillColourless(view string, w, h int) string {
	blank := strings.Repeat(" ", w)
	lines := strings.Split(view, "\n")
	out := make([]string, 0, h)
	for _, line := range lines {
		if len(out) == h {
			break
		}
		line = strings.TrimRight(line, " ")
		gap := w - lipgloss.Width(line)
		if gap > 0 {
			line += strings.Repeat(" ", gap)
		}
		out = append(out, line)
	}
	for len(out) < h {
		out = append(out, blank)
	}
	return strings.Join(out, "\n")
}

// Must keep insetCanvasCanvas's geometry; only the SGR-free gutters differ.
func insetColourless(content string, w, h, contentW, contentH int) string {
	leftPad, rightPad, topPad, botPad := gutterPadding(w, h, contentW, contentH)

	fullBlank := strings.Repeat(" ", w)
	leftCol := strings.Repeat(" ", leftPad)
	rightCol := strings.Repeat(" ", rightPad)

	out := make([]string, 0, h)
	for range topPad {
		out = append(out, fullBlank)
	}
	for row := range strings.SplitSeq(content, "\n") {
		out = append(out, leftCol+row+rightCol)
	}
	for range botPad {
		out = append(out, fullBlank)
	}
	return strings.Join(out, "\n")
}

// Folds the canvas background into every SGR that resets the background to
// default, so bare spacer cells cannot bleed the terminal's own theme through.
// SGRs setting an explicit background are left untouched. The parser is passed in
// so the per-line loop reuses one instance; sharing is safe — Params is unread.
func backfillCanvasBackground(line, canvasBg string, parser *ansi.Parser) string {
	if canvasBg == "" {
		return line
	}
	canvasSetParams := strings.Split(canvasBg, ";")

	var b strings.Builder
	b.Grow(len(line) + len(canvasBg) + 8)

	src := []byte(line)
	state := byte(0)
	bgActive := false

	// Content arrives grapheme-by-grapheme, so buffer a contiguous run and wrap it
	// once rather than per cell — that keeps the rendered text searchable and the
	// SGR overhead minimal.
	var run []byte
	flushRun := func() {
		if len(run) == 0 {
			return
		}
		if bgActive {
			b.Write(run)
		} else {
			// Close with a reset so no state leaks past the run.
			b.WriteString("\x1b[")
			b.WriteString(canvasBg)
			b.WriteByte('m')
			b.Write(run)
			b.WriteString("\x1b[m")
		}
		run = run[:0]
	}

	for len(src) > 0 {
		seq, width, n, newState := ansi.DecodeSequence(src, state, parser)
		if n == 0 {
			break
		}
		isSGR := ansi.HasCsiPrefix(seq) && seq[len(seq)-1] == 'm'
		switch {
		case isSGR:
			flushRun()
			params := sgrParamsList(string(seq))
			bgActive = sgrBackgroundActive(bgActive, params)
			if !bgActive {
				// The sequence dropped the bg to terminal-default; fold the
				// canvas params into it so the following cells stay painted.
				b.WriteString(rewriteSGRWithCanvasBg(params, canvasSetParams))
				bgActive = true
			} else {
				b.Write(seq)
			}
		case width > 0:
			run = append(run, seq...)
		default:
			flushRun()
			b.Write(seq)
		}
		src = src[n:]
		state = newState
	}
	flushRun()
	return b.String()
}

func rewriteSGRWithCanvasBg(originalParams, canvasParams []string) string {
	merged := make([]string, 0, len(originalParams)+len(canvasParams))
	for _, p := range originalParams {
		// A bare reset arrives as one empty param; substitute an explicit "0"
		// so the rewritten sequence has no leading ";".
		if p == "" {
			merged = append(merged, "0")
			continue
		}
		merged = append(merged, p)
	}
	merged = append(merged, canvasParams...)
	return "\x1b[" + strings.Join(merged, ";") + "m"
}

// A bare "\x1b[m" yields a single empty element, which callers treat as a full
// reset.
func sgrParamsList(seq string) []string {
	inner := strings.TrimSuffix(strings.TrimPrefix(seq, "\x1b["), "m")
	if inner == "" {
		return []string{""}
	}
	return strings.Split(inner, ";")
}

// Folds an SGR sequence's parameters into the running "is an explicit background
// active?" flag. Extended-colour runs are consumed whole so a colour channel
// value that happens to equal a bg code can never be misread as a bg change.
func sgrBackgroundActive(active bool, params []string) bool {
	for i := 0; i < len(params); i++ {
		switch p := params[i]; {
		case p == "" || p == "0" || p == "49":
			active = false
		case p == "48":
			active = true
			i = consumeExtendedColorRun(params, i)
		case p == "38":
			i = consumeExtendedColorRun(params, i)
		case isNamedBackground(p):
			active = true
		}
	}
	return active
}

// Returns the index of the last channel parameter of an extended-colour SGR run
// starting at i (38/48 followed by 2;r;g;b or 5;n). An over-run index needs no
// clamp — the caller's loop re-checks the bound.
func consumeExtendedColorRun(params []string, i int) int {
	if i+1 >= len(params) {
		return i
	}
	switch params[i+1] {
	case "2":
		return i + 4
	case "5":
		return i + 2
	}
	return i
}

func isNamedBackground(p string) bool {
	switch p {
	case "40", "41", "42", "43", "44", "45", "46", "47",
		"100", "101", "102", "103", "104", "105", "106", "107":
		return true
	}
	return false
}

// Derived through lipgloss so the backfill folds the same bytes the leaf styles
// paint. An empty result disables the backfill.
func canvasBgParams(c color.Color) string {
	probe := lipgloss.NewStyle().Background(c).Render(" ")
	idx := strings.IndexByte(probe, 'm')
	if idx <= 0 || !strings.HasPrefix(probe, "\x1b[") {
		return ""
	}
	return probe[len("\x1b["):idx]
}

// Strips bubbles/list's trailing block-padding first. An over-width line is never
// truncated here — horizontal overflow is handled by name truncation.
func padLineToCanvasWidth(line string, width int, canvas lipgloss.Style) string {
	line = strings.TrimRight(line, " ")
	gap := width - lipgloss.Width(line)
	if gap <= 0 {
		return line
	}
	return line + canvas.Render(strings.Repeat(" ", gap))
}
