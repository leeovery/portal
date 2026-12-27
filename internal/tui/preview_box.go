package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

const (
	previewTitle = " preview "
	// leastTitleCells is what a session's name keeps of the box's title before
	// what it is doing gives way.
	leastTitleCells = 12
)

func border(th theme.Theme) theme.Token { return th.Border }

// previewBox is the preview in a box w wide and h tall: the session's own screen
// from its left edge, cut at the box's, under a border that says whose it is.
func (m Model) previewBox(w, h int) []string {
	if h <= 0 || w <= 0 {
		return nil
	}
	rows := []string{m.previewTop(w)}
	inner := max(w-2, 0)
	side := m.boxEdge(panelFrameSide)
	from, to := m.preview.view(max(h-2, 0))
	for i := from; len(rows) < h-1; i++ {
		line := spaces(inner)
		if i < to {
			line = m.previewLine(m.preview.lines[i], inner)
		}
		rows = append(rows, cutCells(side+line+side, w, ""))
	}
	if h > 1 {
		rows = append(rows, m.boxEdge(boxRule(panelFrameBottomLeft, w, panelFrameBottomRight)))
	}
	return rows
}

func (m Model) boxEdge(glyphs string) string {
	return headerStyle(m.themeState.active.Border, m.themeState.active, m.colourless).Render(glyphs)
}

func boxRule(left string, w int, right string) string {
	return cutCells(left+strings.Repeat(panelRuleGlyph, max(w-2, 0))+right, w, "")
}

// previewLine is a line of the body in exactly w cells. What a session drew is
// never themed, and a cut keeps the style's end that renderHistory gives each
// row, so none runs on; a line of Portal's own is in its own ink.
func (m Model) previewLine(line string, w int) string {
	if m.preview.body.kind != bodyRead {
		line = headerStyle(m.themeState.active.TextMuted, m.themeState.active, m.colourless).Render(" " + line)
	}
	line = cutCells(line, w, "")
	return line + spaces(w-ansi.StringWidth(line))
}

// previewTop is the box's top border: the session it shows, by the text its row
// shows, and what that is doing and since when, as its row says them. The name
// is cut to what they leave it.
func (m Model) previewTop(w int) string {
	s := m.rowOf(m.preview.session)
	r := m.sessionRows().row(w, false)
	if s.Name == "" || w < ansi.StringWidth(previewTitle)+4 {
		r.put(plain(border), panelFrameTopLeft+panelRuleGlyph)
		if at := r.at + ansi.StringWidth(previewTitle); at < w-1 {
			r.put(plain(textMuted), previewTitle)
		}
		r.put(plain(border), strings.Repeat(panelRuleGlyph, max(w-1-r.at, 0))+panelFrameTopRight)
		return r.String()
	}
	const end = panelRuleGlyph + panelFrameTopRight
	r.put(plain(border), panelFrameTopLeft+panelRuleGlyph)
	r.put(plain(textMuted), previewTitle)
	name := s.DisplayName()
	// The name is parted from the rule by a space, and the rule is never less
	// than a cell.
	var state []inkedText
	room := w - r.at - ansi.StringWidth(end) - 2
	for _, said := range m.stateInTitle(s) {
		if room-cellsOf(said) >= min(ansi.StringWidth(name), leastTitleCells) {
			state = said
			break
		}
	}
	r.putWithin(r.at+room-cellsOf(state), bold(textPrimary), name)
	r.put(plain(textMuted), " ")
	r.put(plain(border), strings.Repeat(panelRuleGlyph, max(w-ansi.StringWidth(end)-cellsOf(state)-r.at, 0)))
	for _, p := range state {
		r.put(p.ink, p.text)
	}
	r.put(plain(border), end)
	return r.String()
}

// stateInTitle is what s is doing as the box's title says it, the fullest first.
func (m Model) stateInTitle(s Session) [][]inkedText {
	look := s.state().look()
	mark, word := inkedText{look.ink, " " + look.glyph}, inkedText{look.ink, " " + look.glyph + " " + cutCells(s.word(), titleProgramCells, "…")}
	gap := inkedText{plain(textMuted), " "}
	said := [][]inkedText{{word, gap}, {mark, gap}}
	if age := ageLabel(s, m.asOf); age != "" {
		said = append([][]inkedText{{word, {plain(textMuted), " " + age + " "}}}, said...)
	}
	return said
}

// besideList is the list's rows, or what stands in their place, with the
// preview's box to their right. None runs on into it.
func (m Model) besideList(list []string) []string {
	th, w := m.themeState.active, m.listWidth()
	box := m.previewBox(m.boxWidth(), len(list))
	rows := make([]string, len(list))
	for i := range list {
		row := cutCells(list[i], w, "")
		rows[i] = headerPadRight(row, lipgloss.Width(row), w+1, th, m.colourless) + box[i]
	}
	return rows
}
