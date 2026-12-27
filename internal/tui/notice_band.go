package tui

import (
	"fmt"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/theme"
)

const noticeBarGlyph = "▌"

// What tells a warning apart under NO_COLOR: no other band carries it.
const flashWarningGlyph = "⚠"

type noticeBandRole int

const (
	bandWarning noticeBandRole = iota
	bandInfo
	// bandDone says what was just done, naming what it was done to in the
	// attention colour.
	bandDone
	// bandStopped tells of the sessions' last stop, until Esc or an open.
	bandStopped
	// bandAlone says only one group is shown, until Esc.
	bandAlone
	// bandUnsupported says Portal can open no windows in this terminal, and
	// where to read of it.
	bandUnsupported
	// bandStartup is bandWarning cut to the page's height and naming the key
	// that dismisses it, since it stays until then.
	bandStartup
)

// escDismissHint names the key that takes down a band that stays till then.
const escDismissHint = "esc dismiss"

const noGroupsSignpostText = "No groups yet. Press g, then n, to make one."

func (r noticeBandRole) barToken(th theme.Theme) theme.Token {
	switch r {
	case bandWarning, bandStartup, bandDone, bandStopped, bandAlone, bandUnsupported:
		return th.AccentAttention
	default:
		return th.AccentPrimary
	}
}

func (r noticeBandRole) tintToken(th theme.Theme) theme.Token {
	switch r {
	case bandInfo:
		return th.BgSelection
	default:
		return th.BgAttention
	}
}

func (r noticeBandRole) statusGlyph() string {
	switch r {
	case bandWarning, bandStartup, bandUnsupported:
		return flashWarningGlyph
	default:
		return ""
	}
}

// Band cells with no foreground paint through this, so the row is one tint with
// no bg island.
func noticeBandTintStyle(tint theme.Token, th theme.Theme, colourless bool) lipgloss.Style {
	if colourless {
		return lipgloss.NewStyle()
	}
	return lipgloss.NewStyle().Background(tint.Color())
}

func noticeBandFgStyle(fg, tint theme.Token, th theme.Theme, colourless bool) lipgloss.Style {
	if colourless {
		return lipgloss.NewStyle()
	}
	return lipgloss.NewStyle().
		Foreground(fg.Color()).
		Background(tint.Color())
}

// Shared so band renders cannot diverge in bar glyph, bar colour, or tint.
type bandBase struct {
	tint theme.Token
	bar  string
	gap  string
}

func newBandBase(role noticeBandRole, th theme.Theme, colourless bool) bandBase {
	tint := role.tintToken(th)
	return bandBase{
		tint: tint,
		bar:  noticeBandFgStyle(role.barToken(th), tint, th, colourless).Bold(role == bandDone || role == bandStopped || role == bandAlone).Render(noticeBarGlyph),
		gap:  noticeBandTintStyle(tint, th, colourless).Render(" "),
	}
}

// notice is what a band says. label, where there is one, is the part of text
// that stands out, before being what comes ahead of it, and hint what is at its right,
// after the key it says the use of where key names one.
type notice struct{ text, before, label, key, hint string }

// noticeOf says label between before and after, standing out.
func noticeOf(before, label, after string) notice {
	return notice{text: before + label + after, before: before, label: label}
}

// lettersIn is how many characters text has that wrapping leaves be: all but spaces.
func lettersIn(text string) int { return len([]rune(strings.Join(strings.Fields(text), ""))) }

// bandRows is a band's text as it is laid out: its rows, what of them stands
// out, and a hint at the right end of the first, after its key, where link leads.
type bandRows struct {
	rows                           []string
	before, label, key, hint, link string
}

// labelled is text, the row that is the band's row'th, about its label, which stands
// out. ok is false where it isn't in that row, or not whole.
func (b bandRows) labelled(row int) (before, after string, ok bool) {
	at, text := lettersIn(b.before), b.rows[row]
	for _, above := range b.rows[:row] {
		at -= lettersIn(above)
	}
	if b.label == "" || at < 0 {
		return "", "", false
	}
	for i, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		if at == 0 {
			after, ok = strings.CutPrefix(text[i:], b.label)
			return text[:i], after, ok
		}
		at--
	}
	return "", "", false
}

// The result is multi-line when the message does not fit the width left after
// the prefix, so a caller budgeting rows must measure the rendered height.
func renderNoticeBand(role noticeBandRole, said notice, width int, th theme.Theme, colourless bool) string {
	rows := wrappedLines(said.text, noticeBandTextWidth(role, width))
	return renderNoticeBandRows(role, bandRows{rows: rows, before: said.before, label: said.label, hint: said.hint}, width, th, colourless)
}

// renderBandText is the text of said's row'th row, the label in it standing out. A
// label the wrapping cut in two doesn't.
func renderBandText(role noticeBandRole, said bandRows, row int, fg lipgloss.Style, tint theme.Token, th theme.Theme, colourless bool) string {
	before, after, found := said.labelled(row)
	if !found {
		return fg.Render(said.rows[row])
	}
	out := noticeBandFgStyle(role.barToken(th), tint, th, colourless).Bold(true)
	drawn := fg.Render(before) + out.Render(said.label)
	if after != "" {
		drawn += fg.Render(after)
	}
	return drawn
}

// noticeBandTextWidth is the width a band's text wraps to, after its prefix. A
// pathologically narrow band degrades to a 1-cell column so the bar still
// renders.
func noticeBandTextWidth(role noticeBandRole, width int) int {
	return max(headerWidthOrFallback(width)-noticeBandPrefixWidth(role), 1)
}

func noticeBandPrefixWidth(role noticeBandRole) int {
	width := lipgloss.Width(noticeBarGlyph) + 1
	if glyph := role.statusGlyph(); glyph != "" {
		width += lipgloss.Width(glyph) + 1
	}
	return width
}

func renderNoticeBandRows(role noticeBandRole, said bandRows, width int, th theme.Theme, colourless bool) string {
	w := headerWidthOrFallback(width)
	base := newBandBase(role, th, colourless)
	tint := base.tint
	gap := base.gap
	bar := base.bar
	fg := noticeBandFgStyle(noticeBandOnBandText(role, th), tint, th, colourless)
	hintStyle := fg
	if said.link != "" {
		hintStyle = fg.Hyperlink(said.link)
	}
	hint := hintStyle.Render(said.hint)
	if said.key != "" {
		hint = noticeBandFgStyle(th.AccentKey, tint, th, colourless).Bold(true).Render(said.key) + fg.Render(" "+said.hint+" ")
	}

	glyph := role.statusGlyph()
	prefixWidth := noticeBandPrefixWidth(role)

	barGapWidth := lipgloss.Width(noticeBarGlyph) + 1
	var contIndent string
	if prefixWidth > barGapWidth {
		contIndent = noticeBandTintStyle(tint, th, colourless).Render(strings.Repeat(" ", prefixWidth-barGapWidth))
	}

	lines := make([]string, 0, len(said.rows))
	for i, text := range said.rows {
		segs := []string{bar, gap}
		if i == 0 {
			if glyph != "" {
				segs = append(segs, fg.Render(glyph), gap)
			}
		} else if contIndent != "" {
			segs = append(segs, contIndent)
		}
		segs = append(segs, renderBandText(role, said, i, fg, tint, th, colourless))
		if space := w - prefixWidth - lipgloss.Width(text) - lipgloss.Width(hint); i == 0 && said.hint != "" && space > 0 {
			segs = append(segs, noticeBandTintStyle(tint, th, colourless).Render(strings.Repeat(" ", space)), hint)
		}

		row := lipgloss.JoinHorizontal(lipgloss.Top, segs...)
		lines = append(lines, noticeBandPadRight(row, lipgloss.Width(row), w, tint, th, colourless))
	}

	return strings.Join(lines, "\n")
}

func noticeBandPadRight(seg string, segWidth, w int, tint theme.Token, th theme.Theme, colourless bool) string {
	return padRightWithStyle(seg, segWidth, w, noticeBandTintStyle(tint, th, colourless))
}

// activeNoticeBand is the band shown over the list, one at a time: why
// nothing opened, what is taking long to, a flash, then what stands until it
// changes.
func (m Model) activeNoticeBand() (role noticeBandRole, said notice, ok bool) {
	if m.abortBannerText != "" {
		return bandWarning, notice{text: m.abortBannerText, hint: escDismissHint}, true
	}
	if said, live := m.openingClaim(); live {
		return bandInfo, said, true
	}
	if role, said, live := m.flashSlotClaim(); live {
		return role, said, true
	}
	switch {
	case m.multiSelectMode:
	case m.tellsOfStop():
		return bandStopped, m.stopNotice(), true
	case m.unsupportedTerminal():
		return bandUnsupported, notice{}, true
	case m.noGroupsYet():
		return bandInfo, notice{text: noGroupsSignpostText}, true
	}
	// ok=false, so the returned role is a never-rendered placeholder.
	return bandWarning, notice{}, false
}

// Some roles compose their own band from the model, and don't consume what is
// said.
func (m Model) renderBand(role noticeBandRole, said notice) string {
	th, width := m.themeState.active, m.contentWidth()
	switch role {
	case bandStartup:
		fitted, _ := m.fittedStartupWarnings()
		hint := startupHint(fitted.more, noticeBandTextWidth(role, width), !m.escClosesPreview())
		return renderNoticeBandRows(role, bandRows{rows: fitted.rows, hint: hint}, width, th, m.colourless)
	case bandStopped:
		text := noticeBandTextWidth(role, width)
		rows := capRows(wrappedRows(said.text, text), text, m.stopBandRows(), "…")
		return renderNoticeBandRows(role, bandRows{rows: rows}, width, th, m.colourless)
	case bandAlone:
		return renderNoticeBandRows(role, m.aloneRows(said, width), width, th, m.colourless)
	case bandUnsupported:
		return renderUnsupportedBand(m.detectIdentity, width, th, m.colourless)
	default:
		return renderNoticeBand(role, said, width, th, m.colourless)
	}
}

const (
	unsupportedDocsHint = "see docs"
	unsupportedDocsURL  = "https://github.com/leeovery/portal/blob/main/docs/custom-terminals.md"
)

// renderUnsupportedBand names the terminal, cut to its row, beside a link that
// is a bare word in a terminal that draws none.
func renderUnsupportedBand(id spawn.Identity, width int, th theme.Theme, colourless bool) string {
	text := fmt.Sprintf("unsupported terminal — %s · %s", id.Name, id.BundleID)
	room := noticeBandTextWidth(bandUnsupported, width)
	if beside := room - lipgloss.Width(unsupportedDocsHint) - 1; beside > 0 {
		room = beside
	}
	return renderNoticeBandRows(bandUnsupported, bandRows{
		rows: []string{cutCells(text, room, "…")}, hint: unsupportedDocsHint, link: unsupportedDocsURL,
	}, width, th, colourless)
}

func (m Model) flashClaim() (role noticeBandRole, said notice, ok bool) {
	if m.flashText == "" {
		return bandWarning, notice{}, false
	}
	return m.flashRole, notice{text: m.flashText, before: m.flashBefore, label: m.flashLabel}, true
}

// Reads the origin the flash carries and never the message text: precedence
// keyed on wording would move a signal out of the tier on a copy edit.
func (m Model) themeFlashClaim() (role noticeBandRole, said notice, ok bool) {
	if m.flashOrigin != flashOriginTheme {
		return bandWarning, notice{}, false
	}
	return m.flashClaim()
}

// The model holds one flashText, so the first two arms return the same claim and
// their order changes no rendered outcome. The tier is kept rather than folded
// away because it is granted at set time by setThemeFlash: a contender that can
// stay live for a whole panel session belongs below it, as a failure that is still
// to be told does.
func (m Model) passingClaim() (role noticeBandRole, said notice, ok bool) {
	if role, said, live := m.themeFlashClaim(); live {
		return role, said, true
	}
	if role, said, live := m.flashClaim(); live {
		return role, said, true
	}
	if said := m.saysForName(); said != "" {
		return bandInfo, notice{text: said}, true
	}
	return m.failureClaim()
}

// failureClaim is the failure to be said, until it counts as told.
func (m Model) failureClaim() (role noticeBandRole, said notice, ok bool) {
	why := m.failures.said()
	return bandWarning, notice{text: why}, why != ""
}

// flashSlotClaim is what passes, or else what stays under it until Esc: that one
// group is shown alone, since nothing else says why the other sessions are missing,
// and then the start-up warnings.
func (m Model) flashSlotClaim() (role noticeBandRole, said notice, ok bool) {
	if role, said, live := m.passingClaim(); live {
		return role, said, true
	}
	if role, said, live := m.aloneClaim(); live {
		return role, said, true
	}
	return m.startupWarningsClaim()
}

// text.on-selection is co-tuned for the info band's tint.
func noticeBandOnBandText(role noticeBandRole, th theme.Theme) theme.Token {
	if role == bandInfo {
		return th.TextOnSelection
	}
	return th.TextOnAttention
}

func (m Model) renderActiveNoticeBand() string {
	role, said, ok := m.activeNoticeBand()
	if !ok {
		return ""
	}
	return m.renderBand(role, said)
}

// Composition and height reserve both consume this, so the reserved row count is
// by construction the rendered height. The blank is an explicit canvas row, not
// "", so the height is deterministic.
func (m Model) renderSessionBandSlot() string {
	band := m.renderActiveNoticeBand()
	if band == "" {
		return ""
	}
	blank := blankCanvasRow(m.contentWidth(), m.themeState.active, m.colourless)
	return lipgloss.JoinVertical(lipgloss.Left, band, blank)
}
