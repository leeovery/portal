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

// picked are the frames the sessions page and its cards were signed off by, each kept as the
// design drew it. Unlike a golden frame, none is ever drawn again: a screen
// that comes to differ from one has left the design, but in the footer's keys,
// drawn before g was offered only while a group is hidden. A card's stand in it,
// so its frame is held whole.
var picked = []string{
	"sessions-by-state", "sessions-by-state-phone", "sessions-by-group", "sessions-most-recent", "sessions-snoozed",
	"new-session", "new-session-typing", "project-card", "groups", "group-card",
	"preview-beside", "preview-beside-tablet", "preview-phone",
	"sessions-finding", "sessions-finding-phone", "sessions-restarted",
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
			// Only the list's footer names g: the preview's own is held as it is.
			footer := slices.IndexFunc(frame.text(), func(row string) bool { return strings.HasSuffix(row, "? help") })
			d := drawingNamed(t, name)
			diffs := slices.DeleteFunc(drawnAgainst(t, d, result.Theme, frame), func(diff difference) bool { return footer >= 0 && diff.row == footer+1 })
			if len(diffs) > 0 {
				t.Error(describe(d.Stem(), diffs))
			}
		})
	}
}
