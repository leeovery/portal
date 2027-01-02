package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	previewTitle = " ◉ preview "
	titleStart   = panelFrameTopLeft + panelRuleGlyph + previewTitle
	titleEnd     = panelRuleGlyph + panelFrameTopRight
	// titleGap is before a mark in the title, and before its word.
	titleGap = " "
	// leastTitleCells is what a session's name keeps of the box's title before
	// what it is doing gives way.
	leastTitleCells = 12
)

// previewBox is the preview in a box w wide and h tall: the session's own screen
// from its left edge, cut at the box's, under a border that says whose it is. That and
// the marker its title begins with are in the accent no other frame has.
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
	return headerStyle(accentMode(m.themeState.active), m.themeState.active, m.colourless).Render(glyphs)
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
	s := m.titledSession()
	r := m.sessionRows().row(w, false)
	if !titles(s, w) {
		r.put(plain(accentMode), panelFrameTopLeft+panelRuleGlyph)
		if at := r.at + ansi.StringWidth(previewTitle); at < w-1 {
			r.put(plain(accentMode), previewTitle)
		}
		r.put(plain(accentMode), strings.Repeat(panelRuleGlyph, max(w-1-r.at, 0))+panelFrameTopRight)
		return r.String()
	}
	r.put(plain(accentMode), panelFrameTopLeft+panelRuleGlyph)
	r.put(plain(accentMode), previewTitle)
	state := m.titledState(s, w)
	r.putWithin(r.at+titleRoom(w)-cellsOf(state), plain(textPrimary), s.DisplayName())
	r.put(plain(textMuted), " ")
	r.put(plain(accentMode), strings.Repeat(panelRuleGlyph, max(w-ansi.StringWidth(titleEnd)-cellsOf(state)-r.at, 0)))
	for _, p := range state {
		r.put(p.ink, p.text)
	}
	r.put(plain(accentMode), titleEnd)
	return r.String()
}

// titledSession is the session the box's title names: as its row has it, or while the watch
// is of one being snoozed as that was asked, whether or not it is listed still.
func (m Model) titledSession() Session {
	if m.watchesSignposted() && m.signpost.Where == Snoozing {
		return m.signpost.session
	}
	return m.rowOf(m.preview.session)
}

// titles reports whether the title of a box w wide names s.
func titles(s Session, w int) bool {
	return s.Name != "" && w >= ansi.StringWidth(previewTitle)+4
}

// titleRoom is the cells the title of a box w wide has for a session and what that is
// doing. The name is parted from the rule by a space, and the rule is never less than a
// cell.
func titleRoom(w int) int {
	return w - ansi.StringWidth(titleStart) - ansi.StringWidth(titleEnd) - 2
}

// titledState is what the title of a box w wide says s is doing, none where that would
// leave too little of its name.
func (m Model) titledState(s Session, w int) []inkedText {
	if !titles(s, w) {
		return nil
	}
	for _, said := range m.stateInTitle(s) {
		if titleRoom(w)-cellsOf(said) >= min(ansi.StringWidth(s.DisplayName()), leastTitleCells) {
			return said
		}
	}
	return nil
}

// stateInTitle is what s is doing as the box's title says it, the fullest first.
func (m Model) stateInTitle(s Session) [][]inkedText {
	look := s.state().look()
	mark := inkedText{look.ink, titleGap + m.spinner.frame.glyphOf(s.state())}
	word := inkedText{look.ink, mark.text + titleGap + cutCells(s.word(), titleProgramCells, "…")}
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
