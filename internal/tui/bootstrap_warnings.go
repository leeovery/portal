package tui

import (
	"fmt"
	"io"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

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
// dismisses them, any flash shown over them meanwhile, and are still owed at
// teardown unless that Esc came with the whole of them on screen.
func (m *Model) dismissStartupWarnings() {
	if fitted, _ := m.fittedStartupWarnings(); fitted.cut {
		m.pendingBootstrapWarnings = slices.Concat(m.bufferedWarnings, m.pendingBootstrapWarnings)
	}
	m.bufferedWarnings = nil
	m.resyncLayout()
}

// WithInitialStartupWarnings seeds what a bootstrap behind the loading page
// left for the notice band.
func WithInitialStartupWarnings(warnings []BootstrapWarning) Option {
	return func(m *Model) { m.bufferedWarnings = warnings }
}

func (m Model) startupWarningsClaim() (role noticeBandRole, said notice, ok bool) {
	if _, ok := m.fittedStartupWarnings(); !ok {
		return bandStartup, notice{}, false
	}
	var texts []string
	for _, w := range m.bufferedWarnings {
		texts = append(texts, warningText(w))
	}
	return bandStartup, notice{text: strings.Join(texts, "\n")}, true
}

func warningText(w BootstrapWarning) string { return strings.Join(w.Lines, "\n") }

// fittedWarnings is the start-up warnings as the notice band draws them.
type fittedWarnings struct {
	rows []string
	// more is how many warnings there are than rows shows.
	more int
	// cut is that some of the warnings' text is not among rows.
	cut bool
}

// fittedStartupWarnings fits the warnings to the rows a band that stays may
// take, false where there are none to show or no room to read one, which leaves
// them to the teardown.
func (m Model) fittedStartupWarnings() (fittedWarnings, bool) {
	warnings := m.bufferedWarnings
	if m.activePage == PageLoading || len(warnings) == 0 {
		return fittedWarnings{}, false
	}
	rows, width := m.stayingBandRows()-blankUnderBand, noticeBandTextWidth(bandStartup, m.contentWidth())
	if rows < 1 || width-hintColumn(len(warnings)-1, width) < readableWarning {
		return fittedWarnings{}, false
	}
	return fitWarnings(warnings, width, rows), true
}

// readableWarning is the least width a warning's words can be read at.
const readableWarning = 16

// fitWarnings shows as many of warnings as fit rows of width whole, and says
// how many more there are; a first that doesn't fit alone is cut, marked "…".
func fitWarnings(warnings []BootstrapWarning, width, rows int) fittedWarnings {
	shown, cut := wholeWarnings(warnings, width-hintColumn(0, width), rows)
	if len(shown) == len(warnings) {
		return fittedWarnings{rows: slices.Concat(shown...), cut: cut}
	}
	// The hint grows by its count, so the text is wrapped again beside it.
	shown, _ = wholeWarnings(warnings, width-hintColumn(len(warnings)-1, width), rows)
	return fittedWarnings{rows: slices.Concat(shown...), more: len(warnings) - len(shown), cut: true}
}

// wholeWarnings wraps the warnings that fit rows of width, one after the other.
// The first always shows: its lines run together where that fits them, and cut
// to rows where it doesn't, which cut reports.
func wholeWarnings(warnings []BootstrapWarning, width, rows int) (shown [][]string, cut bool) {
	for i, w := range warnings {
		wrapped := wrappedRows(warningText(w), width)
		if i == 0 && len(wrapped) > rows {
			wrapped = wrappedRows(strings.Join(w.Lines, " "), width)
			cut = len(wrapped) > rows
		}
		if i > 0 && len(wrapped) > rows {
			break
		}
		texts := capRows(wrapped, width, rows, "…")
		shown = append(shown, texts)
		rows -= len(texts)
	}
	return shown, cut
}

// startupHint is how many more warnings there are than show and, where Esc dismisses
// them, that key, in as few words as a narrow band has room for.
func startupHint(more, width int, dismisses bool) string {
	dismiss, others := escDismissHint, " more"
	if width < narrowStartupBand {
		dismiss, others = "esc", ""
	}
	var hints []string
	if more > 0 {
		hints = append(hints, fmt.Sprintf("+%d%s", more, others))
	}
	if dismisses {
		hints = append(hints, dismiss)
	}
	return strings.Join(hints, footerEntrySeparator)
}

// narrowStartupBand is the text width under which the long hint would leave the
// warnings less than about half the band.
const narrowStartupBand = 48

// hintColumn is the width the hint takes from the text beside it, their gap
// included, whether or not Esc is named in it now.
func hintColumn(more, width int) int {
	return ansi.StringWidth(startupHint(more, width, true)) + 2
}

// clearNotice takes down what the notice band shows, as key asks: any
// actionable key clears a flash, and Esc alone the start-up warnings. It
// reports whether that is all the key does. The first Esc on a failure does nothing
// more, nor does one with anything under a flash that is Esc's to answer, so one Esc
// never both uncovers or dismisses it and leaves the page. Another on a failure still up
// does as Esc would with no band there, what the failure hides being told elsewhere.
func (m *Model) clearNotice(key tea.KeyPressMsg) (spent bool) {
	if !isActionableKey(key) {
		return false
	}
	esc := keyIsCode(key, tea.KeyEscape)
	if m.failureOnScreen() {
		spent = esc && m.escAnswersNotice()
		m.failures.escaped = m.failures.escaped || esc
		return spent
	}
	spent = esc && m.escAnswersNotice()
	switch role, _, _ := m.flashSlotClaim(); {
	case m.flashText != "":
		m.clearFlash()
	case m.saysForName() != "":
		m.beingNamed().refused = !spent
	case spent && role == bandStartup:
		m.dismissStartupWarnings()
	}
	return spent
}

// escAnswersNotice reports whether answering the notice band is all an Esc would do.
func (m Model) escAnswersNotice() bool {
	return m.failures.escFirst() || !m.failureOnScreen() && m.escAnswersStanding()
}

// escAnswersStanding reports whether Esc answers what the band says, or would with
// nothing that passes over it. One group's band, there while Esc has another use, keeps
// what is under it from being answered unseen, and the preview beside the list has Esc
// before any band.
func (m Model) escAnswersStanding() bool {
	if m.escIsPreviews() {
		return false
	}
	if _, _, alone := m.aloneClaim(); alone {
		return m.escShowsEvery()
	}
	_, _, warned := m.startupWarningsClaim()
	return warned || m.tellsOfStop() || m.escShowsEvery()
}
