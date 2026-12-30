package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func lineIndexContaining(lines []string, substr string) int {
	for i, l := range lines {
		if strings.Contains(l, substr) {
			return i
		}
	}
	return -1
}

func renderedSessionLines(t *testing.T, m Model) []string {
	t.Helper()
	return strings.Split(m.View().Content, "\n")
}

func flashModelWithSessions(names ...string) Model {
	sessions := make([]Session, 0, len(names))
	for _, n := range names {
		sessions = append(sessions, Session{Name: n, Attached: false})
	}
	m := NewModelWithSessions(sessions)
	m.termWidth = 80
	m.termHeight = 24
	return m
}

func TestSessionsView_NoFlashRow_WhenFlashTextEmpty(t *testing.T) {
	m := flashModelWithSessions("alpha-row")
	if got := noticeSlotBandRows(m); got != 0 {
		t.Errorf("%d band rows with no flash raised, want none", got)
	}
}

func TestSessionsView_FlashRow_AppearsBetweenHeaderAndList(t *testing.T) {
	m := flashModelWithSessions("alpha-row")
	const flash = "session \"alpha\" no longer exists"
	m.setFlash(flash)

	lines := renderedSessionLines(t, m)
	header := lineIndexContaining(lines, headerRuleGlyph)
	band := lineIndexContaining(lines, flash)
	row := lineIndexContaining(lines, "alpha-row")
	if header < 0 || band != header+2 || row <= band {
		t.Errorf("header's rule, band and first row on lines %d, %d and %d, want the band under a blank below the rule, and the row below it:\n%s",
			header, band, row, strings.Join(lines, "\n"))
	}
}

func TestSessionsView_FlashActivation_ShiftsListDownByTwo(t *testing.T) {
	m := flashModelWithSessions("alpha-row")

	beforeLines := renderedSessionLines(t, m)
	beforeIdx := lineIndexContaining(beforeLines, "alpha-row")
	if beforeIdx < 0 {
		t.Fatalf("session row missing in baseline render")
	}

	m.setFlash("transient")
	afterLines := renderedSessionLines(t, m)
	afterIdx := lineIndexContaining(afterLines, "alpha-row")
	if afterIdx < 0 {
		t.Fatalf("session row missing in flash render")
	}

	if afterIdx-beforeIdx != 2 {
		t.Errorf("activation row shift: want +2 (band + blank), got %d (before=%d after=%d)",
			afterIdx-beforeIdx, beforeIdx, afterIdx)
	}
}

func TestSessionsView_FlashDeactivation_ShiftsListUpByTwo(t *testing.T) {
	m := flashModelWithSessions("alpha-row")
	m.setFlash("transient")

	withFlashLines := renderedSessionLines(t, m)
	withFlashIdx := lineIndexContaining(withFlashLines, "alpha-row")
	if withFlashIdx < 0 {
		t.Fatalf("session row missing in flash render")
	}

	m.clearFlash()
	clearedLines := renderedSessionLines(t, m)
	clearedIdx := lineIndexContaining(clearedLines, "alpha-row")
	if clearedIdx < 0 {
		t.Fatalf("session row missing in cleared render")
	}

	if withFlashIdx-clearedIdx != 2 {
		t.Errorf("deactivation row shift: want -2 (i.e. cleared idx + 2 == flash idx), got delta %d (flash=%d cleared=%d)",
			withFlashIdx-clearedIdx, withFlashIdx, clearedIdx)
	}
}

func TestSessionsView_FlashText_AppearsVerbatim(t *testing.T) {
	m := flashModelWithSessions("alpha-row")
	const flash = `session "weird-name with spaces" no longer exists`
	m.setFlash(flash)

	rendered := m.View().Content
	if !strings.Contains(rendered, flash) {
		t.Errorf("expected verbatim flash text %q in rendered output, got:\n%s", flash, rendered)
	}
}

func TestSessionsView_OnlyOneFlashRowAdded(t *testing.T) {
	m := flashModelWithSessions("alpha-row")
	const flash = "__FLASH_MARKER_42__"

	baselineLines := renderedSessionLines(t, m)
	m.setFlash(flash)
	flashedLines := renderedSessionLines(t, m)

	if len(flashedLines) != len(baselineLines) {
		t.Errorf("flash insertion must not change the frame height (band absorbed under the fill): baseline=%d flashed=%d",
			len(baselineLines), len(flashedLines))
	}

	count := 0
	for _, l := range flashedLines {
		if strings.Contains(l, flash) {
			count++
		}
	}
	if count != 1 {
		t.Errorf("flash text occurrences: want 1, got %d", count)
	}
}

func TestLoadingPage_FlashTextNotRendered(t *testing.T) {
	m := flashModelWithSessions("alpha-row")
	const flash = "__SHOULD_NOT_APPEAR_ON_LOADING__"
	m.setFlash(flash)

	m.activePage = PageLoading
	out := m.View().Content
	if strings.Contains(out, flash) {
		t.Errorf("flash text leaked onto Loading page render:\n%s", out)
	}
}

func noticeSlotBandRows(m Model) int {
	lines := strings.Split(ansi.Strip(m.viewSessionList()), "\n")
	stop := len(lines)
	if below := strings.TrimRight(ansi.Strip(m.sessionListBody()[0]), " "); below != "" {
		if idx := lineIndexContaining(lines, below); idx >= 0 {
			stop = idx
		}
	}
	rows := 0
	for _, line := range lines[:stop] {
		if strings.HasPrefix(line, noticeBarGlyph) {
			rows++
		}
	}
	return rows
}
