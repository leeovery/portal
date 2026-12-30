package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

func openKillModal(m *Model, name string) {
	m.modal, m.endPrompt = modalKillConfirm, endPrompt{way: killing, session: Session{Name: name}}
}

func TestModalBlankScreen_ClearsListRowsBehindModal(t *testing.T) {
	const w, h = 90, 24
	m := newCanvasTestModel(t, w, h, theme.MemberDark)

	live := m.viewSessionList()
	for _, row := range []string{"alpha", "bravo", "charlie", "by group"} {
		if !strings.Contains(live, row) {
			t.Fatalf("pre-modal sanity: live view should contain %q, got:\n%s", row, live)
		}
	}

	openKillModal(&m, "alpha")
	view := m.viewSessionList()

	if !strings.Contains(view, "Kill session?") {
		t.Errorf("modal view should contain the kill panel header, got:\n%s", view)
	}
	if !strings.Contains(view, "alpha") {
		t.Errorf("modal view should contain the kill target name 'alpha', got:\n%s", view)
	}
	for _, gone := range []string{"bravo", "charlie", "by group"} {
		if strings.Contains(view, gone) {
			t.Errorf("modal view should NOT contain list/header text %q (page must be cleared), got:\n%s", gone, view)
		}
	}
}

func TestModalBlankScreen_CentresPanelUsingTerminalDims(t *testing.T) {
	const w, h = 90, 24
	m := newCanvasTestModel(t, w, h, theme.MemberDark)
	openKillModal(&m, "alpha")

	frame := m.View().Content

	if got := lipgloss.Height(frame); got != h {
		t.Errorf("composed modal frame height = %d, want exactly %d", got, h)
	}
	lines := strings.Split(frame, "\n")
	for i, line := range lines {
		if lw := lipgloss.Width(line); lw != w {
			t.Errorf("composed modal frame line %d width = %d, want exactly %d", i, lw, w)
		}
	}

	topBorderRow := -1
	for i, line := range lines {
		if strings.ContainsAny(line, "╭┌") {
			topBorderRow = i
			break
		}
	}
	if topBorderRow <= 0 {
		t.Fatalf("modal top border should be centred (not on the first row), found at row %d:\n%s", topBorderRow, frame)
	}
	if topBorderRow >= h-1 {
		t.Errorf("modal top border at row %d is not vertically centred (h=%d)", topBorderRow, h)
	}
	border := ansi.Strip(lines[topBorderRow])
	left, right := strings.Index(border, "╭"), len(border)-strings.Index(border, "╮")-len("╮")
	if left == 0 || max(left-right, right-left) > 1 {
		t.Errorf("the modal has %d cells to its left and %d to its right, want it centred", left, right)
	}
}

func TestModalBlankScreen_PaintsOwnedCanvasBackdrop(t *testing.T) {
	forEachCanvasMode(t, func(t *testing.T, mode theme.Member) {
		const w, h = 90, 24
		m := newCanvasTestModel(t, w, h, mode)
		openKillModal(&m, "alpha")

		frame := m.View().Content
		if seq := canvasSeq(t, themeForAppearance(t, mode)); !strings.Contains(frame, seq) {
			t.Errorf("modal frame does not contain the canvas background sequence %q (backdrop must be the owned canvas)", seq)
		}
	})
}

func TestModalBlankScreen_ColourlessClearsToNativeBg(t *testing.T) {
	const w, h = 90, 24
	m := New(fakeLister{}, WithColourless(true))
	m.termWidth = w
	m.termHeight = h
	m.applySessions([]Session{
		{Name: "alpha", Attached: true},
		{Name: "bravo", Attached: false},
	})
	openKillModal(&m, "alpha")

	frame := m.View().Content

	if got := lipgloss.Height(frame); got != h {
		t.Errorf("colourless modal frame height = %d, want exactly %d", got, h)
	}
	if seq := canvasSeq(t, testDarkTheme(t)); strings.Contains(frame, seq) {
		t.Errorf("colourless modal frame must not contain the dark canvas SGR %q (native bg only)", seq)
	}
	if seq := canvasSeq(t, testLightTheme(t)); strings.Contains(frame, seq) {
		t.Errorf("colourless modal frame must not contain the light canvas SGR %q (native bg only)", seq)
	}
	if !strings.Contains(frame, "Kill session?") {
		t.Errorf("colourless modal frame should contain the kill panel header, got:\n%s", frame)
	}
	if !strings.Contains(frame, "alpha") {
		t.Errorf("colourless modal frame should contain the kill target name 'alpha', got:\n%s", frame)
	}
	if strings.Contains(frame, "bravo") {
		t.Errorf("colourless modal frame should NOT contain list row 'bravo' (page cleared), got:\n%s", frame)
	}
}

func TestModalBlankScreen_ZeroDimsFallback(t *testing.T) {
	m := newCanvasTestModel(t, 0, 0, theme.MemberDark)
	openKillModal(&m, "alpha")

	frame := m.View().Content
	if got := lipgloss.Height(frame); got != 24 {
		t.Errorf("zero-size modal frame height = %d, want 24 fallback", got)
	}
	lines := strings.Split(frame, "\n")
	for i, line := range lines {
		if lw := lipgloss.Width(line); lw != 80 {
			t.Errorf("zero-size modal frame line %d width = %d, want 80 fallback", i, lw)
		}
	}
}

func TestModalBlankScreen_NoFlashBandLeaksIntoClearedView(t *testing.T) {
	const w, h = 90, 24
	m := newCanvasTestModel(t, w, h, theme.MemberDark)
	const flash = "session \"x\" no longer exists"
	m.setFlash(flash)
	if !strings.Contains(m.viewSessionList(), flash) {
		t.Fatalf("pre-modal sanity: flash band %q should be visible before the modal opens", flash)
	}

	openKillModal(&m, "alpha")
	view := m.viewSessionList()
	if strings.Contains(view, flash) {
		t.Errorf("flash band %q leaked into the cleared modal view:\n%s", flash, view)
	}
}
