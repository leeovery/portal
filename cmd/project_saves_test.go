package cmd

import (
	"os"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/project"
)

// A removal is asked for as the picker closes, on y then q.
func TestOpen_SeesTheProjectsSavesThroughAsItsPickerCloses(t *testing.T) {
	stage := func(t *testing.T) *realPickers {
		t.Helper()
		fake, _ := stageAttach(t, "blog-c3d4")
		isolateStateDir(t)
		pickers := stageRealPickers(t, fake, []pickerStep{typed('x'), typed('d'), typed('y'), typed('q')})
		if _, err := project.NewStore(os.Getenv("PORTAL_PROJECTS_FILE")).Upsert("/code/api", "api", "cli"); err != nil {
			t.Fatal(err)
		}
		return pickers
	}

	t.Run("before Portal exits", func(t *testing.T) {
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

	t.Run("saying why one failed", func(t *testing.T) {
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
