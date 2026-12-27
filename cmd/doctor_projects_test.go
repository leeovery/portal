package cmd

import (
	"os"
	"path/filepath"
	"strings"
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

func projectStoreHolding(t *testing.T, content string) *project.Store {
	t.Helper()

	path := filepath.Join(t.TempDir(), "projects.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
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

// A file of the wrong shape is no syntax error, so the line says what holds for
// both and leaves the fault to the decoder's reason.
func TestStaleProjectsCheckSaysWhyAFileDoesNotDecode(t *testing.T) {
	for name, tc := range map[string]struct{ content, reason string }{
		"broken JSON":     {`{"projects":{},}`, "(at byte 16)"},
		"no version":      {`{"projects":[]}`, "it has no version"},
		"a list group":    {`{"version":2,"projects":{"/code/api":{"group":["work"]}}}`, "group"},
		"a date-only use": {`{"version":2,"projects":{"/code/api":{"last_used":"2026-01-22"}}}`, "2026-01-22"},
		"a list on top":   {"[\n]\n", "array"},
	} {
		t.Run(name, func(t *testing.T) {
			got := checkStaleProjects(projectStoreHolding(t, tc.content))
			t.Log(got.detail)
			if got.status != checkFail {
				t.Errorf("status = %v, want fail", got.status)
			}
			if !strings.HasPrefix(got.detail, "can't make sense of projects.json: ") || !strings.Contains(got.detail, tc.reason) {
				t.Errorf("detail = %q, want the fault, then a reason naming %q", got.detail, tc.reason)
			}
			if strings.Contains(got.detail, "\n") {
				t.Errorf("detail = %q, want one line", got.detail)
			}
		})
	}
}
