package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
)

// showing is m with its preview showing vt, as the session drew it.
func showing(t *testing.T, w, h int, vt string) Model {
	t.Helper()
	m, _, _ := previewedList(t, w, h, false)
	m.history = newPreviewHistory(historyFor(t, vt, m.sessions))
	return openPreviewOn(t, m)
}

// boxRows are the rows of the box m draws beside its list.
func boxRows(m Model) []string { return m.previewBox(m.boxWidth(), m.sessionList.Height()) }

// A session drawn for a wider terminal is cut at the box's edge by its cells:
// never wrapped, never past it, and never short of it.
func TestPreviewBox_CutsASessionAtItsEdge(t *testing.T) {
	for name, line := range map[string]string{
		"plain text":                    strings.Repeat("0123456789", 30),
		"characters two cells wide":     strings.Repeat("漢字", 100),
		"one of them across the edge":   "." + strings.Repeat("漢字", 100),
		"marks joined to what's before": strings.Repeat("e\u0301", 200),
		"characters joined in one":      strings.Repeat("👩‍💻", 100),
		"keycaps":                       strings.Repeat("1️⃣ ", 100),
		"a keycap across the edge":      strings.Repeat("x", 71) + "1️⃣ and on",
		"many keycaps before the edge":  "1️⃣2️⃣3️⃣ " + strings.Repeat("y", 300),
		"colour from edge to edge":      "\x1b[41m" + strings.Repeat("x", 300) + "\x1b[0m",
		"a colour never put back":       "\x1b[1;31;44m" + strings.Repeat("x", 300),
		"short":                         "short",
		"nothing":                       "",
	} {
		t.Run(name, func(t *testing.T) {
			m := showing(t, 120, 30, line+"\r\nthe next line")
			rows := boxRows(m)
			if len(rows) != m.sessionList.Height() {
				t.Errorf("the box is %d rows, want the list's %d", len(rows), m.sessionList.Height())
			}
			for i, row := range rows {
				if w := lipgloss.Width(row); w != m.boxWidth() {
					t.Errorf("row %d is %d cells, want %d: %q", i, w, m.boxWidth(), row)
				}
			}
			if next := ansi.Strip(rows[2]); !strings.HasPrefix(next, "│the next line ") {
				t.Errorf("under it is %q, want the next line: nothing wraps", next)
			}
		})
	}
}

// Nothing a session printed acts on the terminal the picker draws on.
func TestPreviewBox_LetsNothingASessionPrintedOutOfIt(t *testing.T) {
	for name, printed := range map[string]string{
		"a move of the cursor":     "a\x1b[10Bb",
		"a clear of the screen":    "\x1b[2Ja",
		"a title":                  "\x1b]0;mine\x07a",
		"a hyperlink never closed": "\x1b]8;;https://example.com\x1b\\a",
		"a write to the clipboard": "\x1b]52;c;aGk=\x07a",
		"another screen":           "\x1b[?1049ha",
		"a tab and a backspace":    "a\tb\bc",
		"a bell":                   "a\x07",
	} {
		t.Run(name, func(t *testing.T) {
			m := showing(t, 120, 30, printed)
			for i, row := range boxRows(m) {
				if left := nonSGR(row); len(left) != 0 {
					t.Errorf("row %d carries %q", i, left)
				}
			}
		})
	}
}

// A style running on at the cut ends there, so the border and the rows after
// are in their own.
func TestPreviewBox_ClosesEveryStyleItCuts(t *testing.T) {
	m := showing(t, 120, 30, "\x1b[7;31m"+strings.Repeat("x", 300)+"\r\nplain")
	row := boxRows(m)[1]
	cut := strings.LastIndex(row, "x")
	if after := row[cut+1:]; !strings.HasPrefix(after, "\x1b[m") && !strings.HasPrefix(after, "\x1b[0m") {
		t.Errorf("after the cut comes %q, want the style ended first", after)
	}
}

// x/ansi before 0.11.10 panicked on a sequence of more than 32 parameters,
// taking the picker with it.
func TestPreviewBox_DrawsAStyleOfMoreParametersThanTheParserKeeps(t *testing.T) {
	m := showing(t, 120, 30, "\x1b["+strings.Repeat("1;", 40)+"1mdeploy finished")
	if text := strings.Join(screen(m), "\n"); !strings.Contains(text, "deploy finished") {
		t.Errorf("the session's text isn't in:\n%s", text)
	}
}

// Its title is the session's label or name, cut to leave what it is doing and
// since when, which goes a piece at a time as the box narrows.
func TestPreviewBox_TitleSaysWhoseItIsAndWhatThatIsDoing(t *testing.T) {
	asleep := asleepFor("nightly export", 26*time.Hour)
	for _, tt := range []struct {
		session Session
		width   int
		want    string
	}{
		{doing("banner", agents.Asking, 4*time.Minute), 50, "╭─ ◉ preview banner ─────────────────── ? asking 4m ─╮"},
		{asleep, 50, "╭─ ◉ preview nightly export ─────────── z asleep 1d ─╮"},
		{Session{Name: "wedge", NotAnswering: true}, 50, "╭─ ◉ preview wedge ──────────────────── ! not answering ─╮"},
		{doing("a name too long for the box it is over", agents.Asking, 4*time.Minute), 50, "╭─ ◉ preview a name too long for… ─ ? asking 4m ─╮"},
		{doing("a name too long for the box it is over", agents.Asking, 4*time.Minute), 40, "╭─ ◉ preview a name too l… ─ ? asking ─╮"},
		{doing("a name too long for the box it is over", agents.Asking, 4*time.Minute), 32, "╭─ ◉ preview a name too … ─ ? ─╮"},
		{unheard("banner", "npm", 4*time.Minute), 50, "╭─ ◉ preview banner ──────────────────── › npm 4m ─╮"},
		{unheard("banner", strings.Repeat("long", 60), 4*time.Minute), 50, "╭─ ◉ preview banner ─── › longlonglonglonglon… 4m ─╮"},
		{doing("banner", agents.Asking, 4*time.Minute), 18, "╭─ ◉ preview … ─╮"},
	} {
		t.Run(fmt.Sprintf("%s at %d cells", tt.session.Name, tt.width), func(t *testing.T) {
			m := Model{themeState: themeState{active: testDarkTheme(t)}, sessions: []Session{tt.session}, asOf: testNow}
			m.preview.session = tt.session.Name
			if got := ansi.Strip(m.previewTop(tt.width)); squeezed(got) != squeezed(tt.want) || lipgloss.Width(got) != tt.width {
				t.Errorf("the title is %q, %d cells, want %q at %d", got, lipgloss.Width(got), tt.want, tt.width)
			}
		})
	}
}

// Every edge of it, and the marker its title begins with, are in accent.mode, and the
// session's name in primary text, wherever it stands: no other box is in that colour.
func TestPreviewBox_EveryEdgeAndItsMarkerAreInTheModeAccent(t *testing.T) {
	for name, width := range map[string]int{"beside the list": 120, "over the whole screen": 73} {
		t.Run(name, func(t *testing.T) {
			m := showing(t, width, 30, "hello")
			th := m.themeState.active
			mode := func(text string) string { return headerStyle(th.AccentMode, th, false).Render(text) }
			view := m.View().Content
			w, h := m.boxWidth(), m.sessionList.Height()
			if m.previewCovers() {
				w, h = width, m.wholeBoxRows()
			}
			box := m.previewBox(w, h)
			for what, want := range map[string]string{
				"its marker":         mode("╭─") + mode(" ◉ preview "),
				"its name":           headerStyle(th.TextPrimary, th, false).Render("alpha"),
				"its bottom edge":    mode("╰" + strings.Repeat("─", w-2) + "╯"),
				"its top right edge": mode("─╮"),
			} {
				if !strings.Contains(strings.Join(box, "\n"), want) {
					t.Errorf("%s isn't drawn %q:\n%q", what, want, box[0])
				}
			}
			for i, row := range box[1 : len(box)-1] {
				if !strings.HasPrefix(row, mode("│")) || !strings.HasSuffix(row, mode("│")) {
					t.Fatalf("row %d is %q, want both its sides in the mode accent", i+1, row)
				}
			}
			if !strings.Contains(ansi.Strip(view), "╭─ ◉ preview alpha ") {
				t.Errorf("the screen has no such box:\n%s", ansi.Strip(view))
			}
		})
	}
}

// squeezed is row with every run of its rule drawn as one, so a test says what a
// title reads and not how long its rule is.
func squeezed(row string) string {
	for strings.Contains(row, "──") {
		row = strings.ReplaceAll(row, "──", "─")
	}
	return row
}

func TestPreviewBox_FitsWhateverRoomThereIs(t *testing.T) {
	m := showing(t, 120, 30, strings.Repeat("漢字", 40)+"\r\n"+numbered(1, 50))
	for w := range 40 {
		for h := range 8 {
			rows := m.previewBox(w, h)
			if want := h; w > 0 && len(rows) != want {
				t.Errorf("%dx%d: %d rows", w, h, len(rows))
			}
			for i, row := range rows {
				if got := lipgloss.Width(row); got != w {
					t.Errorf("%dx%d: row %d is %d cells: %q", w, h, i, got, ansi.Strip(row))
				}
			}
		}
	}
}
