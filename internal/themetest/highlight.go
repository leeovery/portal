package themetest

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

// highlightBar is the bar a highlighted row has with no colour.
const highlightBar = "▌"

// boxSides part a line into what stands beside, or inside, a box.
const boxSides = "│╭╮╰╯├┤"

type tintedCell struct {
	glyph  string
	tinted bool
}

// HighlightText is frame's text, each row highlighted in colour begun with the bar it has
// without, so both read alike. A row is highlighted where all it says, between a line's
// ends or the sides of a box, is on one unbroken run of the bg.selection of one of themes,
// begun by a blank: one tinted in part has no bar. How far the run goes past the last it
// says isn't judged, since what is off it there may be the page's margin.
func HighlightText(frame string, themes ...theme.Theme) string {
	var tints []string
	for _, th := range themes {
		r, g, b, _ := th.BgSelection.Color().RGBA()
		tints = append(tints, fmt.Sprintf("48;2;%d;%d;%d", r>>8, g>>8, b>>8))
	}
	var text strings.Builder
	var part []tintedCell
	flush := func() {
		for i, c := range part {
			if i == highlightFrom(part) {
				c.glyph = highlightBar
			}
			text.WriteString(c.glyph)
		}
		part = part[:0]
	}
	tinted, state := false, byte(0)
	parser := ansi.NewParser()
	for len(frame) > 0 {
		glyph, width, n, next := ansi.DecodeSequence(frame, state, parser)
		frame, state = frame[n:], next
		switch {
		case strings.HasPrefix(glyph, "\x1b[") && strings.HasSuffix(glyph, "m"):
			tinted = tintAfter(tinted, glyph, tints)
		case glyph == "\n" || width > 0 && strings.Contains(boxSides, glyph):
			flush()
			text.WriteString(glyph)
		case width > 0 || !strings.HasPrefix(glyph, "\x1b"):
			part = append(part, tintedCell{glyph, tinted})
		}
	}
	flush()
	return text.String()
}

// tintAfter is whether what follows the SGR sgr is on one of tints, where what came before
// it was as tinted has it.
func tintAfter(tinted bool, sgr string, tints []string) bool {
	params := strings.Split(strings.TrimSuffix(strings.TrimPrefix(sgr, "\x1b["), "m"), ";")
	for len(params) > 0 {
		taken := 1
		if (params[0] == "38" || params[0] == "48") && len(params) >= 5 && params[1] == "2" {
			taken = 5
		}
		switch params[0] {
		case "", "0", "49":
			tinted = false
		case "48":
			tinted = slices.Contains(tints, strings.Join(params[:taken], ";"))
		}
		params = params[taken:]
	}
	return tinted
}

// highlightFrom is where part's bar goes, -1 where it isn't a highlighted row's.
func highlightFrom(part []tintedCell) int {
	from := slices.IndexFunc(part, func(c tintedCell) bool { return c.tinted })
	if from < 0 || part[from].glyph != " " {
		return -1
	}
	to := from
	for to < len(part) && part[to].tinted {
		to++
	}
	if slices.ContainsFunc(slices.Concat(part[:from], part[to:]), func(c tintedCell) bool { return c.tinted || c.glyph != " " }) {
		return -1
	}
	return from
}
