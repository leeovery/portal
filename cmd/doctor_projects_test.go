package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/project"
)

// unreadableProjectStore stages a projects.json the store cannot read — inside
// a directory with no permissions, so Load fails with a permission error rather
// than reporting the file simply absent.
func unreadableProjectStore(t *testing.T) *project.Store {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "noread")
	if err := os.Mkdir(dir, 0o000); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	return project.NewStore(filepath.Join(dir, "projects.json"))
}

func malformedProjectStore(t *testing.T) *project.Store {
	t.Helper()

	path := filepath.Join(t.TempDir(), "projects.json")
	if err := os.WriteFile(path, []byte(`{"projects":[],}`), 0o600); err != nil {
		t.Fatalf("write projects.json: %v", err)
	}
	return project.NewStore(path)
}

// A projects.json Portal can't use fails the line, naming the fault.
func TestStaleProjectsCheckFailsOnAFileItCannotUse(t *testing.T) {
	cases := []struct {
		name  string
		store *project.Store
		want  string
	}{
		{name: "a file it can't read", store: unreadableProjectStore(t), want: "could not read projects.json"},
		{name: "a file that doesn't parse", store: malformedProjectStore(t), want: "projects.json holds malformed JSON"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertCheck(t, checkStaleProjects(tc.store), checkFail, tc.want)
		})
	}
}

func TestStaleProjectsCheckWithNoStoreIsNotEvaluable(t *testing.T) {
	assertCheck(t, checkStaleProjects(nil), checkNotEvaluable, "could not read projects.json")
}
