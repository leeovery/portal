package cmd

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// A project is removed from its card, opened over the new-session card, as the
// picker closes.
func TestOpen_SeesTheProjectsSavesThroughAsItsPickerCloses(t *testing.T) {
	stage := func(t *testing.T) *realPickers {
		t.Helper()
		fake, _ := stageAttach(t, "blog-c3d4")
		isolateStateDir(t)
		pickers := stageRealPickers(t, fake, []pickerStep{
			typed('n'), typedCode(tea.KeyDown), typedCode(tea.KeyTab), typed('d'), typed('y'), typedCode(tea.KeyEsc), typed('q'),
		})
		if _, err := project.NewStore(os.Getenv("PORTAL_PROJECTS_FILE")).Upsert("/code/api", "api", "cli"); err != nil {
			t.Fatal(err)
		}
		return pickers
	}

	runInBubble(t, "before Portal exits", func(t *testing.T) {
		stage(t)
		_, stderr, err := runRootCmd(t, "open")
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		c, err := project.NewStore(os.Getenv("PORTAL_PROJECTS_FILE")).Load()
		if err != nil || len(c.Projects) != 0 || stderr.String() != "" {
			t.Errorf("projects are %v (%v), stderr %q; want none left and nothing said", c.Projects, err, stderr.String())
		}
	})

	runInBubble(t, "saying why one failed", func(t *testing.T) {
		stage(t).landed = func() {
			if err := os.WriteFile(os.Getenv("PORTAL_PROJECTS_FILE"), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		_, stderr, err := runRootCmd(t, "open")
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		if got := stderr.String(); !strings.HasPrefix(got, "couldn't remove project api: ") || !strings.Contains(got, "can't make sense of projects.json") {
			t.Errorf("stderr = %q, want why api wasn't removed", stderr.String())
		}
	})
}
