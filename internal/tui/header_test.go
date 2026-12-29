package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

// headerAt is the header block of a page w cells wide, nothing beside its
// wordmark.
func headerAt(w int, th theme.Theme, colourless bool) string {
	caret := headerStyle(th.AccentPrimary, th, colourless).Bold(true)
	band := headerRow(headerWordmark(w, caret, th, colourless), "", w, th, colourless)
	return headerBlockUnder(band, th.Border, w, th, colourless)
}

func TestHeaderBlock_RendersWordmarkCaretRule(t *testing.T) {
	forEachBuiltinTheme(t, func(t *testing.T, th theme.Theme) {
		const w = 80
		header := headerAt(w, th, false)

		for _, want := range []string{"P O R T A L", "▌"} {
			if !strings.Contains(header, want) {
				t.Errorf("header does not contain %q:\n%s", want, header)
			}
		}
		for _, want := range []struct {
			role string
			tok  theme.Token
		}{
			{"text.primary wordmark", th.TextPrimary},
			{"accent.primary caret", th.AccentPrimary},
			{"border rule", th.Border},
		} {
			if seq := tokenFgSeq(t, want.tok); !strings.Contains(header, seq) {
				t.Errorf("header missing the %s foreground role sequence %q", want.role, seq)
			}
		}
		for i, line := range strings.Split(header, "\n") {
			if lw := lipgloss.Width(line); lw != w {
				t.Errorf("header line %d width = %d, want exactly %d (full-width, no overflow)", i, lw, w)
			}
		}
	})
}

func visibleContent(line string) string {
	return ansi.Strip(line)
}

func TestHeaderBlock_VerticalRhythm(t *testing.T) {
	const w = 80
	header := headerAt(w, testDarkTheme(t), false)
	lines := strings.Split(header, "\n")

	if len(lines) != 3 {
		t.Fatalf("header block has %d lines, want exactly 3 (band, rule, 1 blank):\n%s", len(lines), header)
	}

	if !strings.Contains(visibleContent(lines[0]), "P O R T A L") {
		t.Errorf("line 0 should be the PORTAL band, got %q", visibleContent(lines[0]))
	}
	if !strings.Contains(visibleContent(lines[1]), headerRuleGlyph) {
		t.Errorf("line 1 should be the separator rule flush under the band, got %q", visibleContent(lines[1]))
	}
	if got := strings.TrimSpace(visibleContent(lines[2])); got != "" {
		t.Errorf("line 2 should be blank (between the rule and the list), got visible %q", got)
	}

	for i, line := range lines {
		if lw := lipgloss.Width(line); lw != w {
			t.Errorf("header block line %d width = %d, want exactly %d", i, lw, w)
		}
	}
}

func TestHeaderBlock_BlankRowsPaintCanvas(t *testing.T) {
	const w = 80
	header := headerAt(w, testDarkTheme(t), false)
	lines := strings.Split(header, "\n")
	seq := canvasSeq(t, testDarkTheme(t))
	for _, idx := range []int{2} {
		if !strings.Contains(lines[idx], seq) {
			t.Errorf("blank row %d does not paint the canvas background sequence %q: %q", idx, seq, lines[idx])
		}
	}

	colourless := headerAt(w, testDarkTheme(t), true)
	clLines := strings.Split(colourless, "\n")
	if len(clLines) != 3 {
		t.Fatalf("colourless header block has %d lines, want 3", len(clLines))
	}
	for _, idx := range []int{2} {
		if strings.Contains(clLines[idx], seq) {
			t.Errorf("colourless blank row %d still paints the canvas background sequence %q", idx, seq)
		}
	}
}

func TestHeaderBlock_SeparatorRule(t *testing.T) {
	const w = 80
	header := headerAt(w, testDarkTheme(t), false)
	rule := headerSeparatorRule(w, testDarkTheme(t).Border, testDarkTheme(t), false)
	if got := lipgloss.Height(rule); got != 1 {
		t.Errorf("separator rule height = %d, want 1 (single full-width heavy rule matching the frame)", got)
	}
	if lw := lipgloss.Width(rule); lw != w {
		t.Errorf("rule width = %d, want %d (full-width)", lw, w)
	}
	if !strings.Contains(header, rule) {
		t.Errorf("header block does not contain the separator rule row")
	}
}

func TestHeaderBlock_NarrowTakesTheCompactWordmark(t *testing.T) {
	if fits := headerAt(headerWordmarkMinWidth, testDarkTheme(t), false); !strings.Contains(fits, "P O R T A L") {
		t.Errorf("a header with room for the whole wordmark lacks it:\n%s", fits)
	}
	compact := headerAt(headerWordmarkMinWidth-1, testDarkTheme(t), false)
	if strings.Contains(compact, "P O R T A L") || !strings.Contains(compact, headerCompactWordmark) {
		t.Errorf("header at width %d lacks the compact wordmark %q:\n%s", headerWordmarkMinWidth-1, headerCompactWordmark, compact)
	}
}

func TestHeaderBlock_NeverOverflows(t *testing.T) {
	for _, w := range []int{40, headerWordmarkMinWidth - 1, 20, 8} {
		header := headerAt(w, testDarkTheme(t), false)
		for i, line := range strings.Split(header, "\n") {
			if lw := lipgloss.Width(line); lw > w {
				t.Errorf("at width %d, header line %d width = %d (overflow)", w, i, lw)
			}
		}
	}
}

func TestHeaderBlock_PaintsOnCanvasNoEdgeBleed(t *testing.T) {
	forEachBuiltinTheme(t, func(t *testing.T, th theme.Theme) {
		header := headerAt(80, th, false)
		seq := canvasSeq(t, th)
		if !strings.Contains(header, seq) {
			t.Errorf("header does not paint the canvas background sequence %q:\n%s", seq, header)
		}
	})
}

func TestHeaderBlock_ColourlessDropsHueAndCanvas(t *testing.T) {
	header := headerAt(80, testDarkTheme(t), true)

	if !strings.Contains(header, "P O R T A L") {
		t.Errorf("colourless header missing wordmark:\n%s", header)
	}
	if seq := canvasSeq(t, testDarkTheme(t)); strings.Contains(header, seq) {
		t.Errorf("colourless header still paints the canvas background sequence %q", seq)
	}
	for _, tok := range []theme.Token{testDarkTheme(t).TextPrimary, testDarkTheme(t).AccentPrimary, testDarkTheme(t).TextMuted, testDarkTheme(t).Border} {
		if seq := tokenFgSeq(t, tok); strings.Contains(header, seq) {
			t.Errorf("colourless header still emits a foreground role sequence %q", seq)
		}
	}
}

func TestHeaderRows_AreThree(t *testing.T) {
	if headerRows != 3 {
		t.Errorf("headerRows = %d, want 3 (band, rule, 1 blank)", headerRows)
	}
	for _, colourless := range []bool{false, true} {
		if got := lipgloss.Height(headerAt(80, testDarkTheme(t), colourless)); got != headerRows {
			t.Errorf("colourless %t, the header block is %d rows, want the %d reserved", colourless, got, headerRows)
		}
	}
}

func TestViewSessionList_ComposesHeaderFirst(t *testing.T) {
	m := newCanvasTestModel(t, 90, 24, theme.MemberDark)
	view := m.viewSessionList()

	portalIdx := strings.Index(view, "P O R T A L")
	if portalIdx < 0 {
		t.Fatalf("Sessions view does not contain the header wordmark:\n%s", view)
	}
	titleIdx := strings.Index(view, "alpha")
	if titleIdx < 0 {
		t.Fatalf("Sessions view does not contain the list")
	}
	if portalIdx > titleIdx {
		t.Errorf("header wordmark (idx %d) appears after the list (idx %d); header must be first", portalIdx, titleIdx)
	}
}

func TestHeaderHeight_SubtractedFromListBudget(t *testing.T) {
	const w, h = 90, 24
	var sessions []Session
	for i := range 60 {
		sessions = append(sessions, Session{Name: nameN(i)})
	}

	m := New(fakeLister{}, WithCanvasMode(theme.MemberDark))
	m.termWidth = w
	m.termHeight = h
	m.applySessions(sessions)

	if got := lipgloss.Height(m.viewSessionList()); got > h {
		t.Errorf("composed Sessions view height = %d, want <= %d (header folded into budget)", got, h)
	}
	if got := lipgloss.Height(m.View().Content); got != h {
		t.Errorf("filled frame height = %d, want exactly %d", got, h)
	}
}

func TestHeaderHeight_CountedAtEverySizeApplySite(t *testing.T) {
	const w, h = 90, 20
	var sessions []Session
	for i := range 60 {
		sessions = append(sessions, Session{Name: nameN(i)})
	}

	m := New(fakeLister{}, WithCanvasMode(theme.MemberDark))
	updated, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m = updated.(Model)
	m.applySessions(sessions)

	if got := lipgloss.Height(m.viewSessionList()); got > h {
		t.Errorf("after resize+rebuild composed view height = %d, want <= %d", got, h)
	}
	if got := lipgloss.Height(m.View().Content); got != h {
		t.Errorf("after resize+rebuild filled frame height = %d, want exactly %d", got, h)
	}
}
