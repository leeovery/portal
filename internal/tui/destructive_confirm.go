package tui

import (
	"cmp"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

const (
	destructiveTitleGlyph = "▲"
	// The most cells a row takes, however long the target's name, and what the panel
	// takes round it.
	destructiveBodyWidth   = 52
	promptFrameWidth       = 2*panelRowInset + 2
	destructiveKeyCancel   = "esc"
	destructiveLabelCancel = "cancel"
)

type destructiveConfirmSpec struct {
	// title heads the confirmation in its own compartment, drawn as a
	// destructive act's title; header, a rendered row, heads it there
	// instead, for a confirmation that destroys nothing.
	title  string
	header string
	// targetName is wrapped, never cut, since its end may be all that tells it from
	// another. harmless has it in the accent, nothing of it being lost.
	targetName string
	harmless   bool
	// under is a row under the name, cut at its start where it is too long, empty for
	// none.
	under string
	// consequence follows the rows above after a blank one; empty, neither is
	// drawn.
	consequence string
	// note closes the body after a blank row: why its own act couldn't be carried out,
	// or what that waits on. Saying nothing, neither is drawn.
	note         cardNote
	confirmKey   string
	confirmLabel string
	// keep is a choice beside the cancel that also keeps the target, its hint
	// between the confirmation's and the cancel's. Its zero value offers none.
	keep footerHintGroup
	// cancelLabel is what Esc's hint says it does, cancel when empty.
	cancelLabel string
	// hints, when set, are the footer's key hints whole, in place of the
	// confirmation's, keep's and cancel's: for a modal that confirms nothing.
	hints []footerHintGroup
}

// placeConfirmation is the confirmation as a modal in a region width by height.
func placeConfirmation(spec destructiveConfirmSpec, width, height int, th theme.Theme, colourless bool) string {
	return placeModal(destructiveConfirmLayout(spec, width, th, colourless), 0, width, height, th, colourless)
}

// destructiveConfirmLayout is the framed confirmation in a region width cells wide:
// its title and key hints hold still, and its body scrolls.
func destructiveConfirmLayout(spec destructiveConfirmSpec, width int, th theme.Theme, colourless bool) panelLayout {
	return panelLayout{compartments: destructiveConfirmCompartments(spec, promptRoom(destructiveBodyWidth, width), th, colourless), head: 1, foot: 1}
}

// promptRoom is the cells of a prompt's row in a region width cells wide, wanted
// where it has them.
func promptRoom(wanted, width int) int { return max(min(wanted, width-promptFrameWidth), 1) }

// destructiveConfirmCompartments are the confirmation's parts, no row of them wider
// than wrapWidth.
func destructiveConfirmCompartments(spec destructiveConfirmSpec, wrapWidth int, th theme.Theme, colourless bool) [][]string {
	header := spec.header
	if header == "" {
		header = destructiveHeaderRow(spec.title, th, colourless)
	}
	body := destructiveBodyRows(spec, wrapWidth, th, colourless)
	footer := modalFooterRows(destructiveHints(spec), wrapWidth, th, colourless)
	return [][]string{{cutCells(header, wrapWidth, "…")}, body, footer}
}

// Glyph + bold carry the destructive signal under NO_COLOR, where the hue drops.
func destructiveHeaderRow(title string, th theme.Theme, colourless bool) string {
	style := headerStyle(th.StateDestructive, th, colourless).Bold(true)
	glyph := style.Render(destructiveTitleGlyph)
	gap := headerCanvasBg(th, colourless).Render(" ")
	titleSeg := style.Render(title)
	return lipgloss.JoinHorizontal(lipgloss.Top, glyph, gap, titleSeg)
}

func destructiveBodyRows(spec destructiveConfirmSpec, wrapWidth int, th theme.Theme, colourless bool) []string {
	ink := th.StateDestructive
	if spec.harmless {
		ink = th.AccentPrimary
	}
	var rows []string
	for _, row := range nameRows(spec.targetName, wrapWidth) {
		rows = append(rows, headerStyle(ink, th, colourless).Bold(true).Render(row))
	}
	if spec.under != "" {
		rows = append(rows, headerStyle(th.TextMuted, th, colourless).Render(endOf(spec.under, wrapWidth)))
	}
	if spec.consequence != "" {
		rows = append(rows, headerCanvasBg(th, colourless).Render(""))
		rows = append(rows, destructiveConsequenceRows(spec.consequence, wrapWidth, th, colourless)...)
	}
	if lines := spec.note.lines(wrapWidth); len(lines) > 0 {
		rows = append(rows, headerCanvasBg(th, colourless).Render(""))
		for _, line := range lines {
			rows = append(rows, headerStyle(line.ink.token(th), th, colourless).Render(line.text))
		}
	}
	return rows
}

// nameRows is name whole, in rows no wider than width. A row begins with whatever
// spaces were before it but the one it broke at, since they may be all that tells
// the name from another.
func nameRows(name string, width int) []string {
	width = max(width, 2) // The widest a character is.
	var rows []string
	for _, row := range wrappedRows(name, width) {
		_, broke := utf8.DecodeRuneInString(row.gap)
		for left := row.gap[broke:] + row.text; left != ""; left = dropCells(left, width) {
			rows = append(rows, cutCells(left, width, ""))
		}
	}
	return rows
}

func destructiveConsequenceRows(text string, wrapWidth int, th theme.Theme, colourless bool) []string {
	wrapped := ansi.Wordwrap(text, wrapWidth, "")
	style := headerStyle(th.TextMuted, th, colourless)
	lines := strings.Split(wrapped, "\n")
	rows := make([]string, 0, len(lines))
	for _, line := range lines {
		rows = append(rows, style.Render(line))
	}
	return rows
}

func destructiveHints(spec destructiveConfirmSpec) []footerHintGroup {
	if len(spec.hints) > 0 {
		return spec.hints
	}
	groups := []footerHintGroup{{spec.confirmKey, spec.confirmLabel}}
	if spec.keep.key != "" {
		groups = append(groups, spec.keep)
	}
	return append(groups, footerHintGroup{destructiveKeyCancel, cmp.Or(spec.cancelLabel, destructiveLabelCancel)})
}
