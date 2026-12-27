package capture

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/theme"
)

// pickedThemeSlug is the theme the design was drawn in.
const pickedThemeSlug = "nord-wave"

// picked are the frames the list and its cards were signed off by, each kept as the
// design drew it. Unlike a golden frame, none is ever drawn again: a screen
// that comes to differ from one has left the design. By group and finding were since
// decided anew from top to bottom, so their golden frames alone hold them.
var picked = []string{
	"sessions-by-state", "sessions-by-state-phone", "sessions-one-group", "sessions-most-recent", "sessions-snoozed",
	"new-session", "new-session-typing", "project-card", "groups", "group-card",
	"preview-beside", "preview-beside-tablet", "preview-phone",
	"sessions-restarted",
}

// redrawn are the rows of each that a later decision changed, held by their golden frames
// alone: the header, which names every session too; a heading, which has an arrow and
// folds; the columns' names; what is typed in a box, and what more it finds; and the
// footer, which names other keys.
var redrawn = map[string][]int{
	"sessions-by-state":       {2, 5, 10, 16, 22, 28, 31, 44},
	"sessions-by-state-phone": {2, 5, 10, 16, 22, 28, 31, 36},
	"sessions-one-group":      {2, 7, 10, 13, 17, 20, 44},
	"sessions-most-recent":    {2, 4, 44},
	"sessions-snoozed":        {2, 7, 12, 18, 24, 29, 32, 44},
	"new-session":             {14},
	"new-session-typing":      {14, 22},
	"preview-beside":          {2, 5, 10, 16, 22, 28, 31, 53},
	"preview-beside-tablet":   {2, 5, 10, 16, 22, 28, 31, 44},
	"preview-phone":           {36},
	"sessions-restarted":      {2, 7, 25, 44},
}

// reframed are those with a preview, whose box has since gone back to 1.1.5's colour and
// marker, by the row its title is on, from 1. That is held by their golden frames alone,
// and the rest of its edge to be as it was but for its colour.
var reframed = map[string]int{"preview-beside": 5, "preview-beside-tablet": 5, "preview-phone": 1}

// ofTheNewFrame is whether diff is of the preview's box having gone back so.
func ofTheNewFrame(diff difference, title int, mode colour) bool {
	recoloured := diff.frame
	recoloured.fg = mode
	return diff.row == title || strings.Contains("│╰─╯", diff.frame.glyph) && diff.drawn == recoloured
}

// ofANewColour is whether diff is only of a colour since changed: text that was too faint to
// read, a highlighted name, and a highlighted row's mark and word, each to the token its
// row's golden frame holds it to.
func ofANewColour(diff difference, th theme.Theme) bool {
	became := func(was, is theme.Token) bool {
		return diff.frame.fg == colourOf(was.Color()) && diff.drawn.fg == colourOf(is.Color())
	}
	was := diff.frame
	was.fg = diff.drawn.fg
	return was == diff.drawn && (became(th.TextSubtle, th.TextMuted) || became(th.TextPrimary, th.TextOnSelection) ||
		became(th.TextMuted, th.TextTertiary) || became(th.AccentAttention, th.TextPrimary))
}

// ages is the column each list's ages end in, from 1. They have since moved a cell to the
// left, for the dot of a session open in a terminal, two cells past them.
var ages = map[string]int{
	"sessions-by-state": 105, "sessions-by-state-phone": 70, "sessions-one-group": 105, "sessions-most-recent": 105, "sessions-snoozed": 105,
	"preview-beside": 63, "preview-beside-tablet": 45, "sessions-restarted": 105,
}

func ofTheAge(diff difference, ends int) bool { return diff.col > ends-4 && diff.col <= ends+1 }

// rebanded are those with a band that warns of nothing, whose colours have since gone back
// to 1.1.5's, by the row it is on, from 1. Its text stays as it was, and its golden frame
// alone holds its colours.
var rebanded = map[string]int{"sessions-one-group": 5, "sessions-snoozed": 5, "sessions-restarted": 5}

func ofTheNewBand(diff difference, band int) bool {
	return diff.row == band && diff.drawn.glyph == diff.frame.glyph
}

// reboxed are the cards whose boxes have since gone back to 1.1.5's, the outline of each
// light however it stands, and its text and the title in the tokens they had. What they
// say stays as it was, and their golden frames alone hold their colours.
var reboxed = []string{"project-card", "group-card"}

var light = strings.NewReplacer("┏", "┌", "┓", "┐", "┗", "└", "┛", "┘", "━", "─", "┃", "│")

func ofTheNewBoxes(diff difference) bool {
	return diff.drawn.glyph == light.Replace(diff.frame.glyph) && diff.drawn.bg == diff.frame.bg
}

func TestEachScreenIsAsItWasPicked(t *testing.T) {
	result, rejection, found := theme.NewSilentLoader().LoadBuiltin(pickedThemeSlug)
	if !found || rejection != nil {
		t.Fatalf("the design's theme %q: found %v, rejected %v", pickedThemeSlug, found, rejection)
	}
	for _, name := range picked {
		t.Run(name, func(t *testing.T) {
			kept, err := os.ReadFile(filepath.Join("testdata", "picked", name+ansiExt))
			if err != nil {
				t.Fatal(err)
			}
			frame, err := parse(strings.TrimSuffix(string(kept), "\n"))
			if err != nil {
				t.Fatalf("parsing the picked frame: %v", err)
			}
			d := drawingNamed(t, name)
			diffs := drawnAgainst(t, d, result.Theme, frame)
			diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return slices.Contains(redrawn[name], diff.row) })
			diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return ofANewColour(diff, result.Theme) })
			if ends, ok := ages[name]; ok {
				diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return ofTheAge(diff, ends) })
			}
			if title, ok := reframed[name]; ok {
				mode := colourOf(result.Theme.AccentMode.Color())
				diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return ofTheNewFrame(diff, title, mode) })
			}
			if band, ok := rebanded[name]; ok {
				diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return ofTheNewBand(diff, band) })
			}
			if slices.Contains(reboxed, name) {
				diffs = slices.DeleteFunc(diffs, ofTheNewBoxes)
			}
			if len(diffs) > 0 {
				t.Error(describe(d.Stem(), diffs))
			}
		})
	}
}
