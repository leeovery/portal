package project_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/project"
	"golang.org/x/sys/unix"
)

// spelledTwice is a projects.json with one folder stored by its real path and
// through a symlink, as a project each and, by the symlink, a linked folder.
func spelledTwice(t *testing.T, realGroup, linkGroup string) (store *project.Store, path, real, link string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real, link = filepath.Join(base, "harbour"), filepath.Join(base, "current")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	store, path = stageProjects(t, fmt.Sprintf(`{"version":2,"projects":{
		%q:{"name":"harbour","last_used":"2026-01-01T00:00:00Z","group":%q},
		%q:{"name":"harbour","last_used":"2026-01-02T00:00:00Z","group":%q}
	},"groups":[{"name":"clients","folders":[%q]}]}`, real, realGroup, link, linkGroup, link))
	return store, path, real, link
}

func TestSetAndClearGroup_ReachEverySpellingOfTheFolder(t *testing.T) {
	store, _, real, link := spelledTwice(t, "work", "home")
	both := func() []string {
		idx := project.NewIndex(mustLoad(t, store))
		return []string{idx.Group(real), idx.Group(link)}
	}

	if _, err := store.SetGroup(real, "quay", "cli"); err != nil {
		t.Fatal(err)
	}
	if got := ownGroups(mustLoad(t, store)); got[real] != "quay" || got[link] != "quay" {
		t.Errorf("own groups = %v, want quay on both", got)
	}

	if done, err := store.SetGroup(link, "quay", "cli"); err != nil || done.Changed {
		t.Errorf("SetGroup by the other spelling = %+v, %v; want nothing left to change", done, err)
	}
	if done, err := store.ClearGroup(link, "cli"); err != nil || done.Was != "quay" {
		t.Errorf("ClearGroup = %+v, %v; want quay cleared", done, err)
	}
	if got := both(); !slices.Equal(got, []string{"clients", "clients"}) {
		t.Errorf("groups = %q, want the folder's for both", got)
	}
}

func TestAGroupsCountTakesAFolderSavedTwiceForOneProject(t *testing.T) {
	store, _, real, _ := spelledTwice(t, "", "")

	if done, err := store.DeleteGroup("clients", "cli"); err != nil || done.Projects != 1 {
		t.Errorf("DeleteGroup = %+v, %v; want the one project it had", done, err)
	}
	if done, err := store.SetGroup(real, "quay", "cli"); err != nil || done.Projects != 1 {
		t.Errorf("SetGroup = %+v, %v; want one project in it", done, err)
	}
}

// Which was used last orders the projects, and must not choose the group.
func TestIndexGroup_TwoSpellingsAnswerAlikeWhicheverWasUsedLast(t *testing.T) {
	store, _, real, link := spelledTwice(t, "work", "home")
	want := project.NewIndex(mustLoad(t, store)).Group(real)
	for _, used := range []string{real, link, real} {
		if _, err := store.Upsert(used, "harbour", "internal"); err != nil {
			t.Fatal(err)
		}
		idx := project.NewIndex(mustLoad(t, store))
		if idx.Group(real) != want || idx.Group(link) != want {
			t.Errorf("groups = %q and %q once %s was used, want %q for both", idx.Group(real), idx.Group(link), filepath.Base(used), want)
		}
	}
}

func TestUnlinkFolder_FindsALinkByAnySpelling(t *testing.T) {
	t.Run("one stored through a symlink, by the real folder", func(t *testing.T) {
		store, _, real, _ := spelledTwice(t, "", "")
		if done, err := store.UnlinkFolder(real, "cli"); err != nil || done.Group != "clients" {
			t.Errorf("UnlinkFolder = %+v, %v; want it unlinked from clients", done, err)
		}
	})

	t.Run("one gone since, by the symlink it was linked through", func(t *testing.T) {
		store, _, real, link := spelledTwice(t, "", "")
		if _, err := store.LinkFolder("quay", link, "cli"); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(real); err != nil {
			t.Fatal(err)
		}
		if done, err := store.UnlinkFolder(link, "cli"); err != nil || done.Group != "quay" {
			t.Errorf("UnlinkFolder = %+v, %v; want it unlinked from quay", done, err)
		}
	})

	t.Run("one gone since, under a folder typed in another case", func(t *testing.T) {
		store, _, real, _ := spelledTwice(t, "", "")
		client := filepath.Join(real, "ferry")
		if _, err := store.LinkFolder("quay", client, "cli"); err != nil {
			t.Fatal(err)
		}
		upper := filepath.Join(filepath.Dir(real), strings.ToUpper(filepath.Base(real)))
		if _, err := os.Stat(upper); err != nil {
			t.Skip("this volume tells case apart")
		}
		if done, err := store.UnlinkFolder(filepath.Join(upper, "ferry"), "cli"); err != nil || done.Group != "quay" {
			t.Errorf("UnlinkFolder = %+v, %v; want it unlinked from quay", done, err)
		}
	})
}

// A dead mount holds whatever reads a path on it, and the lock would hold every
// other Portal's change, and each new session, with it.
func TestChangesResolveNoPathUnderTheLock(t *testing.T) {
	for name, change := range map[string]func(s *project.Store, real string) error{
		"link": func(s *project.Store, real string) error { _, err := s.LinkFolder("quay", real, "cli"); return err },
		"move": func(s *project.Store, real string) error {
			_, err := s.MoveFolder(real, "clients", "", "cli")
			return err
		},
		"replace": func(s *project.Store, real string) error {
			_, err := s.ReplaceFolder(real, real+"/api", "", "clients", "cli")
			return err
		},
		"add":         func(s *project.Store, _ string) error { return s.AddGroup("quay", "cli") },
		"unlink":      func(s *project.Store, real string) error { _, err := s.UnlinkFolder(real, "cli"); return err },
		"set-group":   func(s *project.Store, real string) error { _, err := s.SetGroup(real, "quay", "cli"); return err },
		"clear-group": func(s *project.Store, real string) error { _, err := s.ClearGroup(real, "cli"); return err },
		"rename":      func(s *project.Store, _ string) error { _, err := s.RenameGroup("clients", "quay", "cli"); return err },
		"delete":      func(s *project.Store, _ string) error { _, err := s.DeleteGroup("clients", "cli"); return err },
		"upsert":      func(s *project.Store, real string) error { _, err := s.Upsert(real, "harbour", "cli"); return err },
		"follow": func(s *project.Store, real string) error {
			if err := os.Rename(real, real+"-moved"); err != nil {
				return err
			}
			look, err := s.Look()
			if err != nil {
				return err
			}
			return s.Follow(look, nil, "internal")
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, path, real, _ := spelledTwice(t, "work", "home")
			project.WatchResolvesForTest(t, func(resolved string) {
				f, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, 0o600)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = f.Close() }()
				// Shared, since the paths are resolved all at once: it is the change's own
				// lock this is refused by, never another path's look.
				if err := unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB); err != nil {
					t.Errorf("%s was resolved under projects.json.lock", resolved)
				}
			})
			if err := change(store, real); err != nil {
				t.Fatal(err)
			}
		})
	}
}
