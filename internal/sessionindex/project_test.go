package sessionindex_test

import (
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/sessionindex"
)

func TestRecordProject(t *testing.T) {
	const saved = `{"version":2,"sessions":[{"name":"new","dir":"/code/api"},{"name":"recorded","dir":"/code/web","project":"/code/web"}]}`
	tests := []struct {
		name               string
		session, dir, repo string
		want               bool
		wantProject        string
	}{
		{name: "an entry with none", session: "new", dir: "/code/api", repo: "/code/api", want: true, wantProject: "/code/api"},
		{name: "an entry with one", session: "recorded", dir: "/code/web", repo: "/code/other", wantProject: "/code/web"},
		{name: "a session made in another folder", session: "new", dir: "/code/other", repo: "/code/other"},
		{name: "no project found", session: "new", dir: "/code/api"},
		{name: "no entry", session: "gone", dir: "/code/api", repo: "/code/api"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeIndex(t, dir, saved)
			var got bool
			if _, err := sessionindex.Update(dir, "internal", func(idx *sessionindex.Index) error {
				got = idx.RecordProject(tt.session, tt.dir, tt.repo)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("RecordProject = %v, want %v", got, tt.want)
			}
			idx, err := sessionindex.Read(dir)
			if err != nil {
				t.Fatal(err)
			}
			if e, _ := idx.Lookup(tt.session); e.Project != tt.wantProject {
				t.Errorf("project = %q, want %q", e.Project, tt.wantProject)
			}
		})
	}

	t.Run("an entry with none writes no member", func(t *testing.T) {
		dir := t.TempDir()
		writeIndex(t, dir, `{"version":2,"sessions":[{"name":"a","dir":"/code/api"}]}`)
		if _, err := sessionindex.Update(dir, "cli", func(idx *sessionindex.Index) error {
			return idx.SetLabel("a", "Alpha")
		}); err != nil {
			t.Fatal(err)
		}
		if data := string(readFile(t, dir)); strings.Contains(data, "project") {
			t.Errorf("sessions.json = %s, want no project member", data)
		}
	})
}
