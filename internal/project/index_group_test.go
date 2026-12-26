package project_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/project"
)

func TestIndexGroup(t *testing.T) {
	c := project.Catalog{
		Projects: []project.Project{
			{Path: "/code/harbour/loom", Group: "personal"},
			{Path: "/code/harbour/api"},
			{Path: "/code/notes", Group: "personal"},
		},
		Groups: []project.Group{
			{Name: "everything", Folders: []string{"/code"}},
			{Name: "harbour", Folders: []string{"/code/harbour", "/work/harbour"}},
			{Name: "harb", Folders: []string{"/code/harb"}},
			{Name: "personal"},
		},
	}
	tests := []struct{ name, dir, want string }{
		{"its own group wins over its folder's", "/code/harbour/loom", "personal"},
		{"its own group wins with one linked folder far above", "/code/notes", "personal"},
		{"with none of its own it takes the nearest linked folder's", "/code/harbour/api", "harbour"},
		{"a folder deep in a linked one is in its group", "/code/harbour/a/b/c", "harbour"},
		{"a group's second folder counts as its first does", "/work/harbour/api", "harbour"},
		{"the linked folder itself is in its group", "/code/harbour", "harbour"},
		{"a folder whose name only starts with a linked one's isn't under it", "/code/harbourside", "everything"},
		{"nor is one a linked folder's name starts with", "/code/har", "everything"},
		{"a project not stored yet is in its folder's group", "/code/harb/new", "harb"},
		{"a folder under no linked one is in no group", "/srv/api", ""},
		{"no folder at all is in no group", "", ""},
	}
	idx := project.NewIndex(c)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := idx.Group(tt.dir); got != tt.want {
				t.Errorf("Group(%q) = %q, want %q", tt.dir, got, tt.want)
			}
		})
	}
}

func TestIndexFolderGroupPassesOverAProjectsOwn(t *testing.T) {
	idx := project.NewIndex(project.Catalog{
		Projects: []project.Project{{Path: "/code/harbour/loom", Group: "personal"}, {Path: "/srv/notes", Group: "personal"}},
		Groups:   []project.Group{{Name: "harbour", Folders: []string{"/code/harbour"}}, {Name: "personal"}},
	})
	for dir, want := range map[string]string{"/code/harbour/loom": "harbour", "/code/harbour/api": "harbour", "/srv/notes": "", "": ""} {
		if got := idx.FolderGroup(dir); got != want {
			t.Errorf("FolderGroup(%q) = %q, want %q", dir, got, want)
		}
	}
}

func TestIndexGroup_ComparesFoldersAsTheDiskDoes(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "Code", "Harbour")
	if err := os.MkdirAll(filepath.Join(real, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "clients")
	if err := os.Symlink(filepath.Join(base, "Code"), link); err != nil {
		t.Fatal(err)
	}
	linkedTo := func(folder string) project.Index {
		return project.NewIndex(project.Catalog{Groups: []project.Group{{Name: "harbour", Folders: []string{folder}}}})
	}

	t.Run("a folder linked through a symlink holds the real folder's projects", func(t *testing.T) {
		if got := linkedTo(filepath.Join(link, "Harbour")).Group(filepath.Join(real, "api")); got != "harbour" {
			t.Errorf("Group = %q, want harbour", got)
		}
	})

	t.Run("a project reached through a symlink is in the real folder's group", func(t *testing.T) {
		if got := linkedTo(real).Group(filepath.Join(link, "Harbour", "api")); got != "harbour" {
			t.Errorf("Group = %q, want harbour", got)
		}
	})

	t.Run("a path in another case is the same folder where the volume ignores case", func(t *testing.T) {
		lower := filepath.Join(base, "code", "harbour")
		if _, err := os.Stat(lower); err != nil {
			t.Skip("this volume tells case apart")
		}
		if got, want := project.CanonicalDirKey(lower), project.CanonicalDirKey(real); got != want {
			t.Errorf("CanonicalDirKey(%q) = %q, want %q", lower, got, want)
		}
		if got := linkedTo(lower).Group(filepath.Join(real, "api")); got != "harbour" {
			t.Errorf("Group under a link in another case = %q, want harbour", got)
		}
	})

	t.Run("only a folder linked itself is LinkedGroup's", func(t *testing.T) {
		idx := linkedTo("/Volumes/away/harbour")
		if at, under := idx.LinkedGroup("/Volumes/away/harbour/"), idx.LinkedGroup("/Volumes/away/harbour/api"); at != "harbour" || under != "" {
			t.Errorf("LinkedGroup = %q, and %q of one under it; want harbour and none", at, under)
		}
	})

	t.Run("a linked folder that isn't there still holds its projects", func(t *testing.T) {
		if got := linkedTo("/Volumes/away/harbour").Group("/Volumes/away/harbour/api"); got != "harbour" {
			t.Errorf("Group = %q, want harbour", got)
		}
	})
}
