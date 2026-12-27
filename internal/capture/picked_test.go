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
// footer with no z on an asleep session.
var redrawn = map[string][]int{
	"sessions-by-state":       {2, 5, 10, 16, 22, 28, 31},
	"sessions-by-state-phone": {2, 5, 10, 16, 22, 28, 31},
	"sessions-one-group":      {2, 7, 10, 13, 17, 20},
	"sessions-most-recent":    {2, 4},
	"sessions-snoozed":        {2, 7, 12, 18, 24, 29, 32},
	"new-session":             {14},
	"new-session-typing":      {14, 22},
	"preview-beside":          {2, 5, 10, 16, 22, 28, 31},
	"preview-beside-tablet":   {2, 5, 10, 16, 22, 28, 31},
	"sessions-restarted":      {2, 7, 25, 44},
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
			if len(diffs) > 0 {
				t.Error(describe(d.Stem(), diffs))
			}
		})
	}
}
