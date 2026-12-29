package tui

import (
	"cmp"
	"slices"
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
	listedBodyWidth        = 76 - promptFrameWidth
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
	// listed are the names of several, in place of targetName. They scroll, and what
	// follows them holds still.
	listed []listedName
	// under is a row under the name, cut at its start where it is too long, empty for
	// none.
	under string
	// changed is what is no longer as the user was asked, in the row over the
	// consequence. It never scrolls away: it is all that tells one asking from the next.
	changed string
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
	// scrolls is that the names listed have more than the room there is.
	scrolls bool
	// cancelLabel is what Esc's hint says it does, cancel when empty.
	cancelLabel string
	// hints, when set, are the footer's key hints whole, in place of the
	// confirmation's, keep's and cancel's: for a modal that confirms nothing.
	hints []footerHintGroup
}

// listedName is a name among several, and what is said beside it, if anything.
type listedName struct{ name, beside string }

// placeConfirmation is the confirmation as a modal in a region width by height.
func placeConfirmation(spec destructiveConfirmSpec, width, height int, th theme.Theme, colourless bool) string {
	return placeModal(destructiveConfirmLayout(spec, width, height, th, colourless), 0, width, height, th, colourless)
}

// listedFloor is the fewest names listed that show over what holds still under them:
// with room for no more, that scrolls with them, but for what has changed, under it all.
const listedFloor = 3

// destructiveConfirmLayout is the framed confirmation in a region width by height: its
// title and key hints hold still, and its body scrolls.
func destructiveConfirmLayout(spec destructiveConfirmSpec, width, height int, th theme.Theme, colourless bool) panelLayout {
	room := promptRoom(max(listedNeeds(spec.listed, listedBodyWidth), destructiveBodyWidth), width)
	layout := panelLayout{compartments: destructiveConfirmCompartments(spec, room, th, colourless), head: 1, foot: 1}
	if len(spec.listed) == 0 && spec.changed == "" {
		return layout
	}
	layout.held = len(destructiveSaidRows(spec, room, th, colourless))
	if layout.maxOffset(modalRoom(height)) > 0 && layout.room(modalRoom(height)) < listedFloor {
		changed := destructiveChangedRows(spec, room, th, colourless)
		spec.changed = ""
		layout.compartments[1] = append(destructiveBodyRows(spec, room, th, colourless), changed...)
		layout.held = len(changed)
	}
	return layout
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
	return slices.Concat(destructiveNameRows(spec, wrapWidth, th, colourless), destructiveSaidRows(spec, wrapWidth, th, colourless))
}

// destructiveNameRows are the rows of the body that say what the confirmation is of.
func destructiveNameRows(spec destructiveConfirmSpec, wrapWidth int, th theme.Theme, colourless bool) []string {
	ink := th.StateDestructive
	if spec.harmless {
		ink = th.AccentPrimary
	}
	style := headerStyle(ink, th, colourless).Bold(true)
	if len(spec.listed) > 0 {
		return listedRows(spec.listed, wrapWidth, style, th, colourless)
	}
	var rows []string
	for _, row := range nameRows(spec.targetName, wrapWidth) {
		rows = append(rows, style.Render(row))
	}
	if spec.under != "" {
		rows = append(rows, headerStyle(th.TextMuted, th, colourless).Render(endOf(spec.under, wrapWidth)))
	}
	return rows
}

const (
	// besideGap parts a name listed from what is said beside it.
	besideGap = 2
	// listedBullet is before each name listed, whose other rows line up with the name.
	listedBullet = "• "
	// listedIndent sets what is said under a listed name in from it, so that it doesn't
	// pass for more of the name.
	listedIndent = 2
)

// listedColumn is the one cell whatever is said beside a name listed starts at, in rows of
// room cells after their bullets: the first of those that leave the fewest names with it under them instead.
// most is how many cells the most said there takes.
func listedColumn(listed []listedName, room int) (at, most int) {
	names, besides := make([]int, len(listed)), make([]int, len(listed))
	for i, l := range listed {
		names[i], besides[i] = ansi.StringWidth(l.name), ansi.StringWidth(l.beside)
	}
	fitted := 0
	for _, column := range slices.Compact(slices.Sorted(slices.Values(names))) {
		column += besideGap
		fit, widest := 0, 0
		for i, beside := range besides {
			if beside > 0 && fitsBeside(names[i], beside, column, room) {
				fit, widest = fit+1, max(widest, beside)
			}
		}
		if fit > fitted {
			at, most, fitted = column, widest, fit
		}
	}
	return at, most
}

// fitsBeside reports whether a name of so many cells leaves what is said beside it its
// place at column, in a row of room cells.
func fitsBeside(name, beside, column, room int) bool {
	return name+besideGap <= column && column+beside <= room
}

// listedNeeds is the cells of a row that has each of listed on one, and what is said
// beside them in their column, or as much of that as most.
func listedNeeds(listed []listedName, most int) int {
	bullet := ansi.StringWidth(listedBulletIn(listed, most))
	at, beside := listedColumn(listed, most-bullet)
	needs := at + beside
	for _, l := range listed {
		needs = max(needs, ansi.StringWidth(l.name))
	}
	return min(bullet+needs, most)
}

// listedRows is each name whole after its bullet, with what is said beside it on its one
// row, in the one column, or on rows of its own under the name where it doesn't fit there.
func listedRows(listed []listedName, room int, style lipgloss.Style, th theme.Theme, colourless bool) []string {
	quiet, blank := headerStyle(th.TextMuted, th, colourless), headerCanvasBg(th, colourless)
	bullet := listedBulletIn(listed, room)
	in := ansi.StringWidth(bullet)
	column, _ := listedColumn(listed, room-in)
	var rows []string
	for _, l := range listed {
		lead := quiet.Render(bullet)
		for _, row := range l.rows(column, room-in, style, quiet, blank) {
			rows = append(rows, lead+row)
			lead = blank.Render(spaces(in))
		}
	}
	return rows
}

// listedBulletIn is what is before each of listed in rows of room cells: nothing where one
// alone is left, which is no list, or where so narrow a row can't spare the cells.
func listedBulletIn(listed []listedName, room int) string {
	if len(listed) == 1 || room <= 2*ansi.StringWidth(listedBullet) {
		return ""
	}
	return listedBullet
}

// rows is l in rows of room cells, what is said beside its name at column where it fits.
func (l listedName) rows(column, room int, style, quiet, blank lipgloss.Style) []string {
	name := ansi.StringWidth(l.name)
	if l.beside != "" && fitsBeside(name, ansi.StringWidth(l.beside), column, room) {
		return []string{style.Render(l.name) + blank.Render(spaces(column-name)) + quiet.Render(l.beside)}
	}
	var rows []string
	for _, row := range nameRows(l.name, room) {
		rows = append(rows, style.Render(row))
	}
	under := min(listedIndent, room/2)
	for _, row := range nameRows(l.beside, room-under) {
		rows = append(rows, blank.Render(spaces(under))+quiet.Render(row))
	}
	return rows
}

// destructiveSaidRows are the rows of the body under those: what has changed, what the
// act costs, and the note.
func destructiveSaidRows(spec destructiveConfirmSpec, wrapWidth int, th theme.Theme, colourless bool) []string {
	var rows []string
	if spec.consequence != "" {
		rows = append(rows, headerCanvasBg(th, colourless).Render(""))
		rows = append(rows, destructiveChangedRows(spec, wrapWidth, th, colourless)...)
		rows = append(rows, wrappedInkRows(spec.consequence, wrapWidth, headerStyle(th.TextMuted, th, colourless))...)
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

func destructiveChangedRows(spec destructiveConfirmSpec, wrapWidth int, th theme.Theme, colourless bool) []string {
	if spec.changed == "" {
		return nil
	}
	return wrappedInkRows(spec.changed, wrapWidth, headerStyle(th.AccentAttention, th, colourless))
}

// wrappedInkRows is text wrapped between its words to wrapWidth, each row in style.
func wrappedInkRows(text string, wrapWidth int, style lipgloss.Style) []string {
	lines := strings.Split(ansi.Wordwrap(text, wrapWidth, ""), "\n")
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
	groups = append(groups, footerHintGroup{destructiveKeyCancel, cmp.Or(spec.cancelLabel, destructiveLabelCancel)})
	if spec.scrolls {
		groups = append(groups, footerHintGroup{severalScrollKey, severalLabelScroll})
	}
	return groups
}
