package project_test

import (
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/portal/internal/project"
)

// A dead mount never answers, and would hold every change to the groups after it.
func TestAGroupChangeWaitsASecondAtMostForAFolderThatDoesntAnswer(t *testing.T) {
	const stored = `{"version":2,"projects":{"/mnt/gone/api":{"name":"api","group":"home"},"/mnt/gone/web":{"name":"web"},"/code/lumen":{"name":"lumen"}},"groups":[{"name":"home","folders":["/mnt/gone"]}]}`
	for name, tt := range map[string]struct {
		change func(*project.Store) (project.GroupChange, error)
		in     map[string]string
	}{
		"setting one's own": {
			func(s *project.Store) (project.GroupChange, error) { return s.SetGroup("/code/lumen", "work", "cli") },
			map[string]string{"/mnt/gone/api": "home", "/code/lumen": "work"},
		},
		"setting that of the one that doesn't answer": {
			func(s *project.Store) (project.GroupChange, error) { return s.SetGroup("/mnt/gone/web", "work", "cli") },
			map[string]string{"/mnt/gone/web": "work"},
		},
		"clearing one": {
			func(s *project.Store) (project.GroupChange, error) { return s.ClearGroup("/mnt/gone/api", "cli") },
			map[string]string{"/mnt/gone/api": ""},
		},
		"linking a folder": {
			func(s *project.Store) (project.GroupChange, error) { return s.LinkFolder("work", "/mnt/gone", "cli") },
			map[string]string{"/mnt/gone/api": "home"},
		},
		"unlinking one": {
			func(s *project.Store) (project.GroupChange, error) { return s.UnlinkFolder("/mnt/gone", "cli") },
			map[string]string{"/mnt/gone/api": "home"},
		},
		"renaming a group": {
			func(s *project.Store) (project.GroupChange, error) { return s.RenameGroup("home", "work", "cli") },
			map[string]string{"/mnt/gone/api": "work"},
		},
		"deleting one": {
			func(s *project.Store) (project.GroupChange, error) { return s.DeleteGroup("home", "cli") },
			map[string]string{"/mnt/gone/api": ""},
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store, _ := stageProjects(t, stored)
				project.StickResolvesForTest(t, func(path string) bool { return strings.HasPrefix(path, "/mnt/gone") })
				began := time.Now()
				if _, err := tt.change(store); err != nil {
					t.Fatal(err)
				}
				if took := time.Since(began); took > time.Second {
					t.Errorf("it took %v, want a second at most", took)
				}
				own := map[string]string{}
				for _, p := range mustLoad(t, store).Projects {
					own[p.Path] = p.Group
				}
				for path, want := range tt.in {
					if own[path] != want {
						t.Errorf("%s has group %q, want %q", filepath.Base(path), own[path], want)
					}
				}
			})
		})
	}
}
