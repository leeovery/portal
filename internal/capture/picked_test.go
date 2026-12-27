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
// that comes to differ from one has left the design.
var picked = []string{
	"sessions-by-state", "sessions-by-state-phone", "sessions-by-group", "sessions-one-group", "sessions-most-recent", "sessions-snoozed",
	"new-session", "new-session-typing", "project-card", "groups", "group-card",
	"preview-beside", "preview-beside-tablet", "preview-phone",
	"sessions-finding", "sessions-finding-phone", "sessions-restarted",
}

// refooted are those whose footer has since come to name other keys, ⇥ in the find
// box, no z on an asleep session, and over the preview 1.1.5's own, so that row is held by
// their golden frames alone.
var refooted = []string{"sessions-finding", "sessions-finding-phone", "sessions-restarted", "preview-phone"}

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
			if slices.Contains(refooted, name) {
				footer := len(frame.text())
				diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return diff.row == footer })
			}
			if title, ok := reframed[name]; ok {
				mode := colourOf(result.Theme.AccentMode.Color())
				diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return ofTheNewFrame(diff, title, mode) })
			}
			if len(diffs) > 0 {
				t.Error(describe(d.Stem(), diffs))
			}
		})
	}
}
