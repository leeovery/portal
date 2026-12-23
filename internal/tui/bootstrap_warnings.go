package tui

import (
	"io"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/leeovery/portal/internal/warning"
)

type BootstrapWarning = warning.Warning

// WriteBootstrapWarnings ignores write errors — diagnostics must not
// themselves fail the program.
func WriteBootstrapWarnings(w io.Writer, warnings []BootstrapWarning) {
	warning.WriteLines(w, warnings)
}

// The loading page hands its warnings to the picker's notice band rather than to
// stderr, which a live alt-screen would lose. They stay there until Esc
// dismisses them, any flash shown over them meanwhile, and one never dismissed
// is still owed at teardown.
func (m *Model) dismissStartupWarnings() {
	m.bufferedWarnings = nil
	m.resyncPageLayouts()
}

func (m Model) startupWarningsClaim() (role noticeBandRole, message string, ok bool) {
	if m.activePage == PageLoading {
		return bandWarning, "", false
	}
	var lines []string
	for _, w := range m.bufferedWarnings {
		lines = append(lines, w.Lines...)
	}
	message = strings.Join(lines, "\n")
	return bandWarning, message, message != ""
}

// clearNotice takes down what the notice band shows, as key asks: any
// actionable key clears a flash, and Esc alone the start-up warnings. It
// reports whether that is all the key does. Esc with warnings up does nothing
// more, so one Esc never both uncovers or dismisses them and leaves the page.
func (m *Model) clearNotice(key tea.KeyPressMsg) (spent bool) {
	if !isActionableKey(key) {
		return false
	}
	_, _, warned := m.startupWarningsClaim()
	spent = warned && keyIsCode(key, tea.KeyEscape)
	switch {
	case m.flashText != "":
		m.clearFlash()
	case spent:
		m.dismissStartupWarnings()
	}
	return spent
}
