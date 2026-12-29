package project_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/portal/internal/alias"
	"github.com/leeovery/portal/internal/follow"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/sessionindex"
)

// site is a disk's folders, and a projects.json that knows some of them.
type site struct {
	base  string
	store *project.Store
	file  string
}

func newSite(t *testing.T, folders ...string) site {
	t.Helper()
	return newSiteIn(t, t.TempDir(), folders...)
}

func newSiteIn(t *testing.T, dir string, folders ...string) site {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("Portal finds a folder that has moved on macOS alone")
	}
	base, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, file := stageProjects(t, `{"version":2,"projects":{},"groups":[]}`)
	s := site{base: base, store: store, file: file}
	for _, folder := range folders {
		s.mkdir(t, folder)
	}
	return s
}

func (s site) at(folder string) string { return filepath.Join(s.base, folder) }

func (s site) mkdir(t *testing.T, folder string) {
	t.Helper()
	if err := os.MkdirAll(s.at(folder), 0o755); err != nil {
		t.Fatal(err)
	}
}

func (s site) mv(t *testing.T, from, to string) {
	t.Helper()
	s.mkdir(t, filepath.Dir(to))
	if err := os.Rename(s.at(from), s.at(to)); err != nil {
		t.Fatal(err)
	}
}

func (s site) rm(t *testing.T, folder string) {
	t.Helper()
	if err := os.RemoveAll(s.at(folder)); err != nil {
		t.Fatal(err)
	}
}

// open has a session started in folder, as a project of its own.
func (s site) open(t *testing.T, folders ...string) {
	t.Helper()
	for _, folder := range folders {
		if _, err := s.store.Upsert(s.at(folder), project.DefaultName(folder), "internal"); err != nil {
			t.Fatal(err)
		}
	}
}

func (s site) link(t *testing.T, group, folder string) {
	t.Helper()
	if _, err := s.store.LinkFolder(group, s.at(folder), "cli"); err != nil {
		t.Fatal(err)
	}
}

func (s site) set(t *testing.T, group, folder string) {
	t.Helper()
	if _, err := s.store.SetGroup(s.at(folder), group, "cli"); err != nil {
		t.Fatal(err)
	}
}

func (s site) rename(t *testing.T, folder, name string) {
	t.Helper()
	if err := s.store.Rename(s.at(folder), name, "tui"); err != nil {
		t.Fatal(err)
	}
}

// follow is one look, and what it found stored.
func (s site) follow(t *testing.T) {
	t.Helper()
	look, err := s.store.Look()
	if err != nil {
		t.Fatalf("Look: %v", err)
	}
	if err := s.store.Follow(look, nil, "internal"); err != nil {
		t.Fatalf("Follow: %v", err)
	}
}

func (s site) content(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(s.file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// stored is each project, as name and own group by its folder in the site.
func (s site) stored(t *testing.T) map[string]string {
	t.Helper()
	stored := map[string]string{}
	for _, p := range mustLoad(t, s.store).Projects {
		stored[s.short(p.Path)] = strings.TrimSuffix(p.Name+" in "+p.Group, " in ")
	}
	return stored
}

// linked is each group's folders.
func (s site) linked(t *testing.T) map[string][]string {
	t.Helper()
	linked := map[string][]string{}
	for _, g := range mustLoad(t, s.store).Groups {
		for _, folder := range g.Folders {
			linked[g.Name] = append(linked[g.Name], s.short(folder))
		}
	}
	return linked
}

func (s site) short(path string) string { return strings.TrimPrefix(path, s.base+"/") }

func (s site) stale(t *testing.T) []string {
	t.Helper()
	stale, err := s.store.StaleEntries()
	if err != nil {
		t.Fatal(err)
	}
	var folders []string
	for _, p := range stale {
		folders = append(folders, s.short(p.Path))
	}
	slices.Sort(folders)
	return folders
}

func (s site) assertStored(t *testing.T, want map[string]string) {
	t.Helper()
	if got := s.stored(t); !maps.Equal(got, want) {
		t.Errorf("projects = %q, want %q", got, want)
	}
}

func (s site) assertLinked(t *testing.T, want map[string][]string) {
	t.Helper()
	if got := s.linked(t); !reflect.DeepEqual(got, want) {
		t.Errorf("linked folders = %q, want %q", got, want)
	}
}

func (s site) assertStale(t *testing.T, want ...string) {
	t.Helper()
	if got := s.stale(t); !slices.Equal(got, want) {
		t.Errorf("stale = %q, want %q", got, want)
	}
}

func TestFollow_AProjectGoesWhereItsFolderDoes(t *testing.T) {
	for _, tt := range []struct{ name, to, want string }{
		{"renamed, by its new name", "code/ferry", "ferry"},
		{"moved", "clients/2026/api", "api"},
		{"moved and renamed", "clients/ferry", "ferry"},
		{"a bare repository, by the name before its .git", "code/ferry.git", "ferry"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSite(t, "code/api", "code/web")
			s.open(t, "code/api", "code/web")
			used := mustLoad(t, s.store).Projects[1].LastUsed
			s.mv(t, "code/api", tt.to)
			s.assertStale(t)

			s.follow(t)

			s.assertStored(t, map[string]string{tt.to: tt.want, "code/web": "web"})
			s.assertStale(t)
			if got := mustLoad(t, s.store).Projects[1]; got.Path != s.at(tt.to) || !got.LastUsed.Equal(used) {
				t.Errorf("project = %+v, want it last used at %s, as it was", got, used)
			}
		})
	}
}

func TestFollow_AProjectKeepsAnyNameItWasGiven(t *testing.T) {
	s := newSite(t, "code/api")
	s.open(t, "code/api")
	s.rename(t, "code/api", "Billing")
	s.mv(t, "code/api", "code/ferry")

	s.follow(t)

	s.assertStored(t, map[string]string{"code/ferry": "Billing"})
}

func TestFollow_AProjectIsFollowedAgainAndAgain(t *testing.T) {
	s := newSite(t, "code/api")
	s.open(t, "code/api")
	for n, to := range []string{"code/ferry", "clients/ferry", "clients/quay"} {
		s.mv(t, []string{"code/api", "code/ferry", "clients/ferry"}[n], to)
		s.follow(t)
	}
	s.assertStored(t, map[string]string{"clients/quay": "quay"})
}

func TestFollow_AFolderMovedTakesEverythingUnderItAlong(t *testing.T) {
	s := newSite(t, "code/harbour/api", "code/harbour/web", "code/lumen")
	s.open(t, "code/harbour/api", "code/harbour/web", "code/lumen")
	s.link(t, "harbour", "code/harbour")

	s.mv(t, "code/harbour", "clients/quay")
	s.follow(t)

	s.assertStored(t, map[string]string{"clients/quay/api": "api", "clients/quay/web": "web", "code/lumen": "lumen"})
	s.assertLinked(t, map[string][]string{"harbour": {"clients/quay"}})
}

// The nearer of two folders that have moved is the one that says where.
func TestFollow_AFolderMovedOutOfOneThatMovedGoesItsOwnWay(t *testing.T) {
	s := newSite(t, "code/harbour/api", "code/harbour/web")
	s.open(t, "code/harbour/api", "code/harbour/web")
	s.link(t, "harbour", "code/harbour")

	s.mv(t, "code/harbour/api", "kiln/ferry")
	s.mv(t, "code/harbour", "clients/quay")
	s.follow(t)

	s.assertStored(t, map[string]string{"kiln/ferry": "ferry in harbour", "clients/quay/web": "web"})
}

func TestFollow_AFolderWithNothingSeenThereGoesWithTheOneItIsUnder(t *testing.T) {
	s := newSite(t, "code/harbour/api")
	s.open(t, "code/harbour/api")
	s.forgetSeen(t)
	s.link(t, "harbour", "code/harbour")

	s.mv(t, "code/harbour", "clients/quay")
	s.assertStale(t)
	s.follow(t)

	s.assertStored(t, map[string]string{"clients/quay/api": "api"})
}

// forgetSeen has the file written again by a Portal that knows nothing of what was
// seen.
func (s site) forgetSeen(t *testing.T) {
	t.Helper()
	before, _, held := strings.Cut(s.content(t), `"folder_ids"`)
	if !held {
		t.Fatalf("projects.json = %s, want it to say which folders were seen", s.content(t))
	}
	if err := os.WriteFile(s.file, []byte(strings.TrimRight(before, " \n,")+"}"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFollow_WhatIsNoMoveIsAsItWas(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(t *testing.T, s site)
		stale  []string
	}{
		{"a folder deleted", func(t *testing.T, s site) { s.rm(t, "code/api") }, []string{"code/api"}},
		{"a folder in somebody's Trash", func(t *testing.T, s site) { s.mv(t, "code/api", "home/.Trash/api") }, []string{"code/api"}},
		{"a folder in a disk's Trash", func(t *testing.T, s site) { s.mv(t, "code/api", ".Trashes/501/api") }, []string{"code/api"}},
		{"a folder in one that was put in a Trash", func(t *testing.T, s site) { s.mv(t, "code", "home/.Trash/code") }, []string{"code/api"}},
		{"a copy", func(t *testing.T, s site) { s.copy(t, "code/api", "code/ferry") }, nil},
		{"a copy that outlasts what it was made from", func(t *testing.T, s site) {
			s.copy(t, "code/api", "code/ferry")
			s.rm(t, "code/api")
		}, []string{"code/api"}},
		{"a folder deleted and made again", func(t *testing.T, s site) { s.rm(t, "code/api"); s.mkdir(t, "code/api") }, nil},
		{"a folder renamed, with another made in its place", func(t *testing.T, s site) {
			s.mv(t, "code/api", "code/ferry")
			s.mkdir(t, "code/api")
		}, nil},
		{"a file in a folder's place", func(t *testing.T, s site) {
			s.mv(t, "code/api", "code/ferry")
			if err := os.WriteFile(s.at("code/api"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSite(t, "code/api")
			s.open(t, "code/api")
			tt.change(t, s)

			s.follow(t)

			s.assertStored(t, map[string]string{"code/api": "api"})
			s.assertStale(t, tt.stale...)
		})
	}
}

func (s site) copy(t *testing.T, from, to string) {
	t.Helper()
	if out, err := exec.Command("cp", "-R", s.at(from), s.at(to)).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v: %s", err, out)
	}
}

func TestFollow_AFolderMadeAgainIsTheOneFollowedFromThen(t *testing.T) {
	for name, seen := range map[string]func(t *testing.T, s site){
		"once a look has seen it":            func(t *testing.T, s site) { s.follow(t) },
		"once a session is started in it":    func(t *testing.T, s site) { s.open(t, "code/api") },
		"once a group is linked to it":       func(t *testing.T, s site) { s.link(t, "harbour", "code/api") },
		"once its file has lost what it had": func(t *testing.T, s site) { s.forgetSeen(t); s.follow(t) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, "code/api")
			s.open(t, "code/api")
			s.mv(t, "code/api", "code/api-old")
			s.mkdir(t, "code/api")
			seen(t, s)

			s.mv(t, "code/api", "code/ferry")
			s.follow(t)

			s.assertStored(t, map[string]string{"code/ferry": "ferry"})
		})
	}
}

func TestFollow_AFolderReachedByALinkIsFollowed(t *testing.T) {
	s := newSite(t, "disk/code/api")
	if err := os.Symlink(s.at("disk/code"), s.at("code")); err != nil {
		t.Fatal(err)
	}
	s.open(t, "code/api")

	s.mv(t, "disk/code/api", "disk/code/ferry")
	s.follow(t)

	s.assertStored(t, map[string]string{"disk/code/ferry": "ferry"})
}

// Most Macs' disks answer to a name in any case, so one whose case alone has changed
// is still there by its old name.
func TestFollow_AFolderRenamedInCaseAloneIsFollowed(t *testing.T) {
	s := newSite(t, "code/api", "code/harbour/web")
	s.needsAnyCase(t)
	s.open(t, "code/api", "code/harbour/web")
	s.set(t, "quay", "code/api")
	s.link(t, "harbour", "code/harbour")

	s.mv(t, "code/api", "code/API")
	s.mv(t, "code/harbour", "code/Harbour")
	s.assertStale(t)
	s.follow(t)

	s.assertStored(t, map[string]string{"code/API": "API in quay", "code/Harbour/web": "web"})
	s.assertLinked(t, map[string][]string{"harbour": {"code/Harbour"}})
	s.assertSettled(t)
}

func (s site) needsAnyCase(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(strings.ToUpper(s.base)); err != nil {
		t.Skip("this volume tells case apart")
	}
}

// assertSettled holds that another look finds nothing left to do.
func (s site) assertSettled(t *testing.T) {
	t.Helper()
	before := s.content(t)
	s.follow(t)
	if after := s.content(t); after != before {
		t.Errorf("a second look left projects.json as %s, want it as the first did, %s", after, before)
	}
}

func TestUpsert_AFolderTypedInAnotherCaseIsNoSecondProject(t *testing.T) {
	s := newSite(t, "code/notes")
	s.needsAnyCase(t)

	s.open(t, "code/Notes", "code/notes", "code/NOTES")

	s.assertStored(t, map[string]string{"code/notes": "notes"})
	s.assertSettled(t)
	if known, err := s.store.Knows(s.at("code/Notes")); !known || err != nil {
		t.Errorf("Knows = %v, %v; want the project known by it", known, err)
	}
	s.mv(t, "code/notes", "code/ferry")
	s.follow(t)
	s.assertStored(t, map[string]string{"code/ferry": "ferry"})
}

func TestKnows(t *testing.T) {
	s := newSite(t, "code/api", "code/web", "code/new")
	s.open(t, "code/api", "code/web")
	s.mv(t, "code/web", "code/web-old")
	s.mkdir(t, "code/web")
	for folder, want := range map[string]bool{"code/api": true, "code/new": false, "code/web": false, "code/web-old": false, "code/nowhere": false} {
		if known, err := s.store.Knows(s.at(folder)); known != want || err != nil {
			t.Errorf("Knows(%s) = %v, %v; want %v", folder, known, err, want)
		}
	}
}

func TestFollow_KeepsAProjectInItsGroup(t *testing.T) {
	for _, tt := range []struct {
		name   string
		group  func(t *testing.T, s site)
		stored map[string]string
	}{
		{"one set on it stays set, wherever it goes", func(t *testing.T, s site) {
			s.set(t, "quay", "code/harbour/api")
			s.link(t, "harbour", "code/harbour")
			s.link(t, "clients", "clients")
		}, map[string]string{"clients/api": "api in quay"}},
		{"its folder's alone is set on it, where no folder gives it one", func(t *testing.T, s site) {
			s.link(t, "harbour", "code/harbour")
		}, map[string]string{"clients/api": "api in harbour"}},
		{"another folder's takes the place of its folder's", func(t *testing.T, s site) {
			s.link(t, "harbour", "code/harbour")
			s.link(t, "clients", "clients")
		}, map[string]string{"clients/api": "api"}},
		{"in none, it stays in none", func(*testing.T, site) {}, map[string]string{"clients/api": "api"}},
		{"its own folder's link goes with it", func(t *testing.T, s site) {
			s.link(t, "harbour", "code/harbour/api")
		}, map[string]string{"clients/api": "api"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSite(t, "code/harbour/api", "clients")
			s.open(t, "code/harbour/api")
			tt.group(t, s)

			s.mv(t, "code/harbour/api", "clients/api")
			s.follow(t)

			s.assertStored(t, tt.stored)
			s.assertSettled(t)
		})
	}
}

func TestFollow_AFolderLinkedStaysLinked(t *testing.T) {
	t.Run("where it goes, in its place among its group's", func(t *testing.T) {
		s := newSite(t, "code/harbour", "code/kiln", "code/quay")
		for _, folder := range []string{"code/harbour", "code/kiln", "code/quay"} {
			s.link(t, "work", folder)
		}
		s.mv(t, "code/kiln", "clients/kiln")
		s.follow(t)
		s.assertLinked(t, map[string][]string{"work": {"code/harbour", "clients/kiln", "code/quay"}})
	})

	t.Run("but not one that was deleted, which is where it was", func(t *testing.T) {
		s := newSite(t, "code/harbour")
		s.link(t, "work", "code/harbour")
		s.rm(t, "code/harbour")
		s.follow(t)
		s.assertLinked(t, map[string][]string{"work": {"code/harbour"}})
	})

	t.Run("a folder linked by where it is now already keeps that group", func(t *testing.T) {
		s := newSite(t, "code/harbour")
		s.link(t, "work", "code/harbour")
		s.mv(t, "code/harbour", "clients/harbour")
		s.link(t, "clients", "clients/harbour")
		s.follow(t)
		s.assertLinked(t, map[string][]string{"clients": {"clients/harbour"}})
	})

	t.Run("by any of the changes that link one", func(t *testing.T) {
		for name, link := range map[string]func(s site) error{
			"LinkFolder": func(s site) error { _, err := s.store.LinkFolder("work", s.at("code/harbour"), "cli"); return err },
			"MoveFolder": func(s site) error { _, err := s.store.MoveFolder(s.at("code/harbour"), "", "work", "tui"); return err },
			"ReplaceFolder": func(s site) error {
				_, err := s.store.ReplaceFolder(s.at("code/kiln"), s.at("code/harbour"), "", "work", "tui")
				return err
			},
		} {
			t.Run(name, func(t *testing.T) {
				s := newSite(t, "code/harbour", "code/kiln")
				s.link(t, "work", "code/kiln")
				if err := link(s); err != nil {
					t.Fatal(err)
				}
				s.mv(t, "code/harbour", "clients/harbour")
				s.follow(t)
				if got := s.linked(t)["work"]; !slices.Contains(got, "clients/harbour") {
					t.Errorf("work's folders = %q, want clients/harbour among them", got)
				}
			})
		}
	})
}

// The new place is a project already where a session was started in it before Portal
// had looked.
func TestFollow_AProjectWhereOneIsAlreadyIsMadeOneWithIt(t *testing.T) {
	for _, tt := range []struct {
		name  string
		given func(t *testing.T, s site)
		want  string
	}{
		{"neither given a name or a group", func(*testing.T, site) {}, "ferry"},
		{"by the moved one's name and in its group", func(t *testing.T, s site) {
			s.rename(t, "work/api", "Billing")
			s.set(t, "quay", "work/api")
		}, "Billing in quay"},
		{"by the new place's own name and in its group, before the moved one's", func(t *testing.T, s site) {
			s.rename(t, "work/api", "Billing")
			s.set(t, "quay", "work/api")
			s.rename(t, "code/ferry", "Boats")
			s.set(t, "harbour", "code/ferry")
		}, "Boats in harbour"},
		{"in the group the moved one's folder gave it, where nothing else gives it one", func(t *testing.T, s site) {
			s.link(t, "work", "work")
		}, "ferry in work"},
		{"in the group its folder gives it now", func(t *testing.T, s site) {
			s.link(t, "work", "work")
			s.link(t, "home", "code")
		}, "ferry"},
		{"in the group the new place's folder gives it, before the moved one's own", func(t *testing.T, s site) {
			s.set(t, "quay", "work/api")
			s.link(t, "home", "code")
		}, "ferry"},
		{"in the group the new place's folder gives it, before one linked to the folder that moved", func(t *testing.T, s site) {
			s.link(t, "work", "work/api")
			s.link(t, "home", "code")
		}, "ferry in home"},
		{"in the group of the link that moved with it, the new place in none", func(t *testing.T, s site) {
			s.link(t, "work", "work/api")
		}, "ferry"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSite(t, "work/api", "code/kiln")
			s.open(t, "code/kiln", "work/api")
			s.mv(t, "work/api", "code/ferry")
			s.open(t, "code/ferry")
			tt.given(t, s)
			used := mustLoad(t, s.store).Projects[0].LastUsed

			s.follow(t)

			s.assertStored(t, map[string]string{"code/ferry": tt.want, "code/kiln": "kiln"})
			if got := mustLoad(t, s.store).Projects[0]; !got.LastUsed.Equal(used) {
				t.Errorf("last used at %s, want the later of the two, %s", got.LastUsed, used)
			}
			s.assertSettled(t)
		})
	}

	t.Run("one saved by two paths, in the group set on either, where its new place gives another", func(t *testing.T) {
		s := newSite(t, "disk/api", "clients")
		if err := os.Symlink(s.at("disk"), s.at("code")); err != nil {
			t.Fatal(err)
		}
		s.open(t, "code/api")
		s.set(t, "quay", "code/api")
		s.open(t, "disk/api")
		s.link(t, "work", "clients")
		s.mv(t, "disk/api", "clients/api")

		s.follow(t)

		s.assertStored(t, map[string]string{"clients/api": "api in quay"})
	})

	t.Run("the later last use is the moved one's", func(t *testing.T) {
		s := newSite(t, "code/api")
		s.open(t, "code/api")
		s.mv(t, "code/api", "code/ferry")
		s.open(t, "code/ferry")
		s.open(t, "code/api")
		used := mustLoad(t, s.store).Projects[0].LastUsed

		s.follow(t)

		if got := mustLoad(t, s.store).Projects; len(got) != 1 || !got[0].LastUsed.Equal(used) {
			t.Errorf("projects = %+v, want one, last used at %s", got, used)
		}
	})
}

// A disk that is away has none of its folders, and is no evidence that they moved.
func TestFollow_AProjectOnADiskThatIsAwayStaysWhereItIs(t *testing.T) {
	s := newSite(t)
	const onDisk = "/Volumes/Portal Test Disk/code/api"
	content := fmt.Sprintf(`{"version":2,"projects":{%q:{"name":"api"}},"groups":[{"name":"harbour","folders":[%q]}],"folder_ids":{%q:{"id":42,"born":"2026-01-01T00:00:00Z"}}}`,
		onDisk, filepath.Dir(onDisk), onDisk)
	if err := os.WriteFile(s.file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	s.follow(t)

	if got := s.content(t); got != content {
		t.Errorf("projects.json = %s, want it untouched", got)
	}
	s.assertStale(t)
}

// A volume gives an id again once its folder has gone.
func TestFollow_AFolderOfTheSameIDMadeAtAnotherTimeIsAnother(t *testing.T) {
	s := newSite(t, "code/api", "code/other")
	s.open(t, "code/api")
	info, err := os.Stat(s.at("code/other"))
	if err != nil {
		t.Fatal(err)
	}
	s.rm(t, "code/api")
	content := fmt.Sprintf(`{"version":2,"projects":{%q:{"name":"api"}},"groups":[],"folder_ids":{%q:{"id":%d,"born":"2020-01-01T00:00:00Z"}}}`,
		s.at("code/api"), s.at("code/api"), info.Sys().(*syscall.Stat_t).Ino)
	if err := os.WriteFile(s.file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	s.follow(t)

	s.assertStored(t, map[string]string{"code/api": "api"})
	s.assertStale(t, "code/api")
}

// What was seen is only ever found out again, so what can't be read of it is none, and
// the rest of the file stands.
func TestLoad_ReadsAFileWhoseFoldersSeenMakeNoSense(t *testing.T) {
	for _, seen := range []string{`7`, `null`, `["a"]`, `{"/code/api":7}`, `{"/code/api":{"id":"x"}}`, `{"/code/api":{"id":-4,"born":"soon"}}`, `{"/code/api":{}}`} {
		t.Run(seen, func(t *testing.T) {
			store, _ := stageProjects(t, `{"version":2,"projects":{"/code/api":{"name":"api"}},"groups":[],"folder_ids":`+seen+`}`)
			if c := mustLoad(t, store); len(c.Projects) != 1 || c.Projects[0].Name != "api" {
				t.Errorf("projects = %+v, want api", c.Projects)
			}
			if _, err := store.Upsert("/code/web", "web", "internal"); err != nil {
				t.Errorf("Upsert: %v", err)
			}
		})
	}

	t.Run("one that can't be read costs no other", func(t *testing.T) {
		s := newSite(t, "code/api")
		s.open(t, "code/api")
		content := strings.Replace(s.content(t), `"folder_ids": {`, `"folder_ids": {"/code/web": 7,`, 1)
		if err := os.WriteFile(s.file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		s.mv(t, "code/api", "code/ferry")
		s.follow(t)
		s.assertStored(t, map[string]string{"code/ferry": "ferry"})
	})
}

// The file keeps nothing of a folder it no longer names.
func TestWhatWasSeenGoesWithItsProject(t *testing.T) {
	s := newSite(t, "code/api", "code/web")
	s.open(t, "code/api", "code/web")
	if err := s.store.Remove(s.at("code/api"), "tui"); err != nil {
		t.Fatal(err)
	}
	if got := s.content(t); strings.Contains(got, "code/api") || strings.Count(got, `"born"`) != 1 {
		t.Errorf("projects.json = %s, want web alone, as it was seen", got)
	}
}

func TestLookAndStaleEntries_ChangeNothing(t *testing.T) {
	s := newSite(t, "code/api", "code/web")
	s.open(t, "code/api", "code/web")
	s.forgetSeen(t)
	s.open(t, "code/api")
	s.mv(t, "code/api", "code/ferry")
	before := s.content(t)

	if _, err := s.store.Look(); err != nil {
		t.Fatal(err)
	}
	s.assertStale(t)

	if got := s.content(t); got != before {
		t.Errorf("projects.json = %s, want it as it was, %s", got, before)
	}
}

func TestFollow_WritesNothingWithNothingNew(t *testing.T) {
	s := newSite(t, "code/api")
	s.open(t, "code/api")
	if err := os.Remove(s.file + ".lock"); err != nil {
		t.Fatal(err)
	}

	s.follow(t)

	if _, err := os.Stat(s.file + ".lock"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the lock was taken, stat = %v", err)
	}
}

func TestCleanStale_KeepsAProjectThatCanBeFollowed(t *testing.T) {
	s := newSite(t, "code/api", "code/web")
	s.open(t, "code/api", "code/web")
	s.mv(t, "code/api", "code/ferry")
	s.rm(t, "code/web")

	removed, err := s.store.CleanStale()

	if err != nil || len(removed) != 1 || removed[0].Path != s.at("code/web") {
		t.Errorf("CleanStale = %+v, %v; want web alone", removed, err)
	}
	s.follow(t)
	s.assertStored(t, map[string]string{"code/ferry": "ferry"})
}

// A dead mount never answers, and the daemon looks each minute for as long as it runs:
// an ask left behind each time would come to more threads than a process may have.
func TestLook_WaitsASecondAtMostAndAsksADeadMountOnce(t *testing.T) {
	const stored = `{"version":2,"projects":{"/mnt/gone/api":{"name":"api"},"/code/lumen":{"name":"lumen"}},"groups":[{"name":"home","folders":["/mnt/gone"]}]}`
	synctest.Test(t, func(t *testing.T) {
		store, _ := stageProjects(t, stored)
		var asked atomic.Int32
		project.StickResolvesForTest(t, func(path string) bool {
			stuck := strings.HasPrefix(path, "/mnt/gone")
			if stuck {
				asked.Add(1)
			}
			return stuck
		})
		for n, wait := range []time.Duration{time.Second, 0, 0} {
			began := time.Now()
			stale, err := store.StaleEntries()
			if err != nil {
				t.Fatal(err)
			}
			if took := time.Since(began); took != wait {
				t.Errorf("look %d took %s, want %s", n+1, took, wait)
			}
			if len(stale) != 1 || stale[0].Name != "lumen" {
				t.Errorf("stale = %+v, want lumen alone: nothing is known of what doesn't answer", stale)
			}
		}
		if got := asked.Load(); got != 2 {
			t.Errorf("asked %d times, want once for each folder there", got)
		}
	})
}

func TestFollowLogging(t *testing.T) {
	s := newSite(t, "code/harbour/api")
	s.open(t, "code/harbour/api")
	s.link(t, "harbour", "code/harbour")
	s.mv(t, "code/harbour", "clients/quay")

	t.Run("a write that fails is its caller's to log, and is done by the next look", func(t *testing.T) {
		sink := logtest.Install(t)
		dir := filepath.Dir(s.file)
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		look, err := s.store.Look()
		if err != nil {
			t.Fatal(err)
		}

		if err := s.store.Follow(look, nil, "internal"); err == nil {
			t.Error("Follow = nil, want the write's failure")
		}

		if got := sink.Records(); len(got) != 0 {
			t.Errorf("logged %v, want nothing", got)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("each change made is an INFO, with where it was", func(t *testing.T) {
		sink := logtest.Install(t)

		s.follow(t)

		moved := map[string]string{}
		for _, rec := range sink.Records().Matching("projects", "move").AtExactLevel(slog.LevelInfo) {
			logtest.AssertRecord(t, rec, logtest.RecordWant{Level: slog.LevelInfo, Msg: "move", Component: "projects", Op: "move", Via: "internal"})
			moved[s.short(rec.AttrString(t, "path"))] = rec.AttrString(t, "value") + ", " + strings.Replace(rec.AttrString(t, "detail"), s.base+"/", "", 1)
		}
		want := map[string]string{"clients/quay": "harbour, was code/harbour", "clients/quay/api": "api, was code/harbour/api"}
		if !maps.Equal(moved, want) {
			t.Errorf("logged %q, want %q", moved, want)
		}
	})
}

// Two folders that changed places are each where the other was, and one renamed to a
// name another has just left is where that was. Each is told by what it is.
func TestFollow_FoldersThatTakeEachOthersPlacesAreEachFollowed(t *testing.T) {
	swap := func(t *testing.T, s site) {
		s.mv(t, "code/web", "code/tmp")
		s.mv(t, "code/api", "code/web")
		s.mv(t, "code/tmp", "code/api")
	}
	for _, tt := range []struct {
		name    string
		folders []string
		move    func(t *testing.T, s site)
		stored  map[string]string
		linked  map[string][]string
	}{
		{"one renamed to what another was called", nil, func(t *testing.T, s site) {
			s.mv(t, "code/web", "code/web-old")
			s.mv(t, "code/api", "code/web")
		}, map[string]string{"code/web": "Billing in quay", "code/web-old": "web-old in harbour"}, nil},
		{"two that changed places", nil, swap, map[string]string{"code/web": "Billing in quay", "code/api": "api in harbour"}, nil},
		{"a chain of three", []string{"code/lumen"}, func(t *testing.T, s site) {
			s.mv(t, "code/lumen", "code/kiln")
			s.mv(t, "code/web", "code/lumen")
			s.mv(t, "code/api", "code/web")
		}, map[string]string{"code/web": "Billing in quay", "code/lumen": "lumen in harbour", "code/kiln": "kiln"}, nil},
		{"three that went round", []string{"code/lumen"}, func(t *testing.T, s site) {
			s.mv(t, "code/lumen", "code/tmp")
			s.mv(t, "code/web", "code/lumen")
			s.mv(t, "code/api", "code/web")
			s.mv(t, "code/tmp", "code/api")
		}, map[string]string{"code/web": "Billing in quay", "code/lumen": "lumen in harbour", "code/api": "api"}, nil},
		{"two that changed places, a project of the same name in each", []string{"code/web/cmd", "code/api/cmd"}, func(t *testing.T, s site) {
			s.rename(t, "code/api/cmd", "Invoices")
			swap(t, s)
		}, map[string]string{"code/web": "Billing in quay", "code/api": "api in harbour", "code/web/cmd": "Invoices", "code/api/cmd": "cmd"}, nil},
		{"two that changed places, a folder of the same name in each, one a project", []string{"code/web/cmd"}, func(t *testing.T, s site) {
			s.mkdir(t, "code/api/cmd")
			swap(t, s)
		}, map[string]string{"code/web": "Billing in quay", "code/api": "api in harbour", "code/api/cmd": "cmd"}, nil},
		{"one gone inside what took its place", nil, func(t *testing.T, s site) {
			s.mv(t, "code/web", "code/tmp")
			s.mv(t, "code/api", "code/web")
			s.mv(t, "code/tmp", "code/web/old")
		}, map[string]string{"code/web": "Billing in quay", "code/web/old": "old in harbour"}, nil},
		{"two linked folders that changed places", []string{"code/web/cmd"}, func(t *testing.T, s site) {
			s.link(t, "work", "code/web")
			s.link(t, "home", "code/api")
			swap(t, s)
		}, map[string]string{"code/web": "Billing in quay", "code/api": "api in harbour", "code/api/cmd": "cmd"},
			map[string][]string{"work": {"code/api"}, "home": {"code/web"}}},
		{"one deleted, whose place another took, is made one with that", nil, func(t *testing.T, s site) {
			s.rm(t, "code/web")
			s.mv(t, "code/api", "code/web")
		}, map[string]string{"code/web": "Billing in harbour"}, nil},
		{"one that stayed in a folder made again in its folder's place", []string{"code/web/cmd"}, func(t *testing.T, s site) {
			s.mv(t, "code/web", "code/tmp")
			s.mv(t, "code/api", "code/web")
			s.mv(t, "code/tmp/cmd", "code/web/cmd")
			s.mv(t, "code/tmp", "code/web-old")
		}, map[string]string{"code/web": "Billing in quay", "code/web-old": "web-old in harbour", "code/web/cmd": "cmd"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			folders := append([]string{"code/web", "code/api"}, tt.folders...)
			s := newSite(t, folders...)
			s.open(t, folders...)
			s.rename(t, "code/api", "Billing")
			s.set(t, "quay", "code/api")
			s.set(t, "harbour", "code/web")
			tt.move(t, s)
			s.assertStale(t)

			s.follow(t)

			s.assertStored(t, tt.stored)
			if tt.linked != nil {
				s.assertLinked(t, tt.linked)
			}
			s.assertSettled(t)
			s.mv(t, "code/web", "clients/ferry")
			s.follow(t)
			if got := s.stored(t)["clients/ferry"]; !strings.HasPrefix(got, "Billing") {
				t.Errorf("projects = %q, want Billing followed on to clients/ferry", s.stored(t))
			}
		})
	}
}

// A session is started in the place another project's folder has just left before Portal
// has looked, and what was last seen there is all that tells where that went.
func TestUpsert_ForgetsNoFolderWhosePlaceAnotherTook(t *testing.T) {
	s := newSite(t, "code/web", "code/api")
	s.open(t, "code/web", "code/api")
	s.rename(t, "code/api", "Billing")
	s.mv(t, "code/web", "code/web-old")
	s.mv(t, "code/api", "code/web")

	s.open(t, "code/web")
	s.link(t, "work", "code/web")
	s.follow(t)

	s.assertStored(t, map[string]string{"code/web": "Billing", "code/web-old": "web-old"})
	// Stored before anything followed, a path is of the folder last seen there: whoever
	// takes one from a person follows first.
	s.assertLinked(t, map[string][]string{"work": {"code/web-old"}})
}

// A path is of the folder there now, and only with none there of the one that was.
func TestLook_WhatSomebodyMeansByAPath(t *testing.T) {
	s := newSite(t, "code/api", "code/web/cmd", "code/docs/cmd")
	s.open(t, "code/api", "code/web", "code/docs")
	s.mv(t, "code/api", "code/ferry")
	s.mv(t, "code/web", "code/api")
	s.mv(t, "code/docs", "work/docs")
	look, err := s.store.Look()
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]struct{ was, meant string }{
		"code/api":      {"code/ferry", "code/api"},
		"code/web":      {"code/api", "code/api"},
		"code/web/cmd":  {"code/api/cmd", "code/api/cmd"},
		"code/docs/cmd": {"work/docs/cmd", "work/docs/cmd"},
		"code/other":    {"code/other", "code/other"},
	} {
		if got := s.short(look.Now(s.at(path))); got != want.was {
			t.Errorf("what was at %s is at %s, want %s", path, got, want.was)
		}
		if got := s.short(look.Meant(s.at(path))); got != want.meant {
			t.Errorf("%s means %s, want %s", path, got, want.meant)
		}
	}
}

// Between the look and the lock, another may have followed the same folder, and the
// folder have gone on.
func TestFollow_ALookGoneStaleIsNotApplied(t *testing.T) {
	for name, meanwhile := range map[string]func(t *testing.T, s site){
		"followed elsewhere, and moved on": func(t *testing.T, s site) {
			s.follow(t)
			s.mv(t, "code/ferry", "code/quay")
			s.follow(t)
			s.mkdir(t, "code/api")
			s.open(t, "code/api")
		},
		"another folder's project there now": func(t *testing.T, s site) {
			s.mkdir(t, "code/api")
			s.open(t, "code/api")
		},
		"removed": func(t *testing.T, s site) {
			if err := s.store.Remove(s.at("code/api"), "tui"); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, "code/api")
			s.open(t, "code/api")
			s.mv(t, "code/api", "code/ferry")
			look, err := s.store.Look()
			if err != nil {
				t.Fatal(err)
			}
			meanwhile(t, s)
			before := s.content(t)

			if err := s.store.Follow(look, json.RawMessage(`{"a":1}`), "internal"); !errors.Is(err, project.ErrChanged) {
				t.Errorf("Follow = %v, want ErrChanged", err)
			}

			if after := s.content(t); after != before {
				t.Errorf("projects.json = %s, want it as it was, %s", after, before)
			}
		})
	}
}

// What a session's start or a rename changes is no reason to look again.
func TestFollow_AProjectUsedOrRenamedSinceTheLookIsFollowed(t *testing.T) {
	s := newSite(t, "code/api", "code/web")
	s.open(t, "code/api", "code/web")
	s.mv(t, "code/api", "code/ferry")
	look, err := s.store.Look()
	if err != nil {
		t.Fatal(err)
	}
	s.rename(t, "code/api", "Billing")
	s.open(t, "code/web")

	if err := s.store.Follow(look, nil, "internal"); err != nil {
		t.Fatal(err)
	}

	s.assertStored(t, map[string]string{"code/ferry": "Billing", "code/web": "web"})
}

// What is left to be done is its caller's to read, and is kept through every other
// change until it is done.
func TestFollow_KeepsWhatIsLeftToDoUntilItIsDone(t *testing.T) {
	s := newSite(t, "code/api")
	s.open(t, "code/api")
	left := func(t *testing.T) string {
		t.Helper()
		look, err := s.store.Look()
		if err != nil {
			t.Fatal(err)
		}
		return string(look.Left())
	}
	look, err := s.store.Look()
	if err != nil {
		t.Fatal(err)
	}
	const todo = `{"b":{"was":"~/R\u0026D"},"a":[1]}`
	if err := s.store.Follow(look, json.RawMessage(todo), "internal"); err != nil {
		t.Fatal(err)
	}

	s.rename(t, "code/api", "Billing")
	if got := left(t); got != todo {
		t.Errorf("left = %s, want %s", got, todo)
	}
	if err := s.store.Settle(json.RawMessage(`{"another":"follow's"}`)); err != nil {
		t.Fatal(err)
	}
	if got := left(t); got != todo {
		t.Errorf("left = %s, want it kept, another's being what was done", got)
	}
	if err := s.store.Settle(json.RawMessage(todo)); err != nil {
		t.Fatal(err)
	}
	if got := s.content(t); left(t) != "" || strings.Contains(got, "following") {
		t.Errorf("projects.json = %s, want nothing left", got)
	}
}

// A folder that doesn't answer may be anywhere, so nothing moves with one it is in, nor
// to the place it was in.
func TestFollow_ADoubtOnWhatMovedPutsItOff(t *testing.T) {
	for _, tt := range []struct {
		name  string
		stuck string
		move  func(t *testing.T, s site)
		want  map[string]string
	}{
		{"of a folder in the one that moved", "code/api/cmd", func(t *testing.T, s site) { s.mv(t, "code/api", "code/ferry") },
			map[string]string{"code/api": "api", "code/api/cmd": "cmd", "code/web": "web"}},
		{"of the one whose place it took", "code/web", func(t *testing.T, s site) {
			s.mv(t, "code/web", "code/web-old")
			s.mv(t, "code/api", "code/web")
		}, map[string]string{"code/api": "api", "code/api/cmd": "cmd", "code/web": "web"}},
		{"but not of one it has nothing to do with", "code/web", func(t *testing.T, s site) { s.mv(t, "code/api", "code/ferry") },
			map[string]string{"code/ferry": "ferry", "code/ferry/cmd": "cmd", "code/web": "web"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSite(t, "code/api/cmd", "code/web")
			s.open(t, "code/api", "code/api/cmd", "code/web")
			tt.move(t, s)
			synctest.Test(t, func(t *testing.T) {
				project.StickResolvesForTest(t, func(path string) bool { return path == s.at(tt.stuck) })
				look, err := s.store.Look()
				if err != nil {
					t.Fatal(err)
				}
				if put := errors.Is(look.Unsure(), project.ErrUnsure); put != (tt.want["code/api"] != "") {
					t.Errorf("Unsure = %v", look.Unsure())
				}
				if err := s.store.Follow(look, nil, "internal"); err != nil {
					t.Fatal(err)
				}
				s.assertStored(t, tt.want)
				s.assertStale(t)
			})
			s.follow(t)
			if _, still := s.stored(t)["code/api"]; still {
				t.Errorf("projects = %q, want them followed once the disk answers", s.stored(t))
			}
		})
	}
}

// A folder that isn't there has gone only where the disk has said what became of it.
func TestLook_ADoubtIsOfWhatTheDiskSaidNothingOf(t *testing.T) {
	s := newSite(t, "code/api/cmd", "code/web")
	if err := os.Symlink(s.at("code"), s.at("link")); err != nil {
		t.Fatal(err)
	}
	s.open(t, "code/api", "code/web")
	s.mv(t, "code/api", "code/ferry")
	s.rm(t, "code/web")
	synctest.Test(t, func(t *testing.T) {
		project.StickResolvesForTest(t, func(path string) bool { return path == s.at("code/api") })
		look, err := s.store.Look()
		if err != nil {
			t.Fatal(err)
		}
		if look.Moved() || look.Unsure() != nil {
			t.Errorf("moved = %v and unsure = %v, want nothing moved, nor turning on it", look.Moved(), look.Unsure())
		}
		for path, doubted := range map[string]bool{"code/api": true, "code/api/cmd": true, "link/api/cmd": true, "code/web": false, "code/api-old": false, "code": false} {
			if err := look.Doubt(s.at(path)); errors.Is(err, project.ErrUnsure) != doubted {
				t.Errorf("Doubt(%s) = %v, want one: %v", path, err, doubted)
			}
		}
	})
	look, err := s.store.Look()
	if err != nil {
		t.Fatal(err)
	}
	if err := look.Doubt(s.at("code/api")); err != nil {
		t.Errorf("Doubt = %v once the disk answers, want none", err)
	}
}

// Nothing is dropped on a doubt either: what is gone from there may be where the folder
// it was in is.
func TestStaleEntries_ADoubtOnWhatMovedDropsNothing(t *testing.T) {
	s := newSite(t, "code/api/cmd", "code/api/notes")
	s.open(t, "code/api", "code/api/cmd", "code/api/notes")
	s.rm(t, "code/api/notes")
	s.mv(t, "code/api", "code/ferry")
	synctest.Test(t, func(t *testing.T) {
		project.StickResolvesForTest(t, func(path string) bool { return path == s.at("code/api/cmd") })
		s.assertStale(t)
	})
}

// What was last seen of a folder outlasts a look that can't find it.
func TestFollow_AFolderPutBackFromATrashIsFollowed(t *testing.T) {
	s := newSite(t, "code/api", "code/web")
	s.open(t, "code/api", "code/web")
	s.mv(t, "code/api", "home/.Trash/api")
	s.mv(t, "code/web", "code/ferry")
	s.follow(t)
	s.assertStale(t, "code/api")

	s.mv(t, "home/.Trash/api", "code/quay")
	s.assertStale(t)
	s.follow(t)

	s.assertStored(t, map[string]string{"code/quay": "quay", "code/ferry": "ferry"})
}

func TestLookOffVolumes_AsksNothingOfADiskInVolumes(t *testing.T) {
	// The test's own directory may be on a disk in /Volumes.
	dir, err := os.MkdirTemp("/tmp", "pd-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	s := newSiteIn(t, dir, "code/api")
	s.open(t, "code/api")
	const onDisk = "/Volumes/Portal Test Disk/code/kiln"
	content := strings.Replace(s.content(t), `"projects": {`, fmt.Sprintf(`"projects": {%q: {"name": "kiln"},`, onDisk), 1)
	if err := os.WriteFile(s.file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	s.mv(t, "code/api", "code/ferry")
	var asked atomic.Bool
	project.WatchResolvesForTest(t, func(path string) {
		if strings.HasPrefix(path, "/Volumes/") {
			asked.Store(true)
		}
	})

	look, err := s.store.LookOffVolumes()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.Follow(look, nil, "internal"); err != nil {
		t.Fatal(err)
	}
	if _, err := look.Keys([]string{s.at("code/api"), onDisk, "", "../kiln"}); err != nil {
		t.Errorf("Keys = %v", err)
	}
	if asked.Load() {
		t.Error("a folder in /Volumes was asked about")
	}
	if got := s.stored(t); len(got) != 2 || got["code/ferry"] != "ferry" {
		t.Errorf("projects = %q, want ferry followed, and kiln as it was", got)
	}

	if _, err := s.store.Look(); err != nil {
		t.Fatal(err)
	}
	if !asked.Load() {
		t.Error("Look left out a folder in /Volumes")
	}
}

// A session's or an alias's folder that doesn't answer may be in one that has moved.
func TestLookKeys_SaysWhichPathIsWhichOrNothing(t *testing.T) {
	s := newSite(t, "code/api")
	s.open(t, "code/api")
	s.mv(t, "code/api", "code/ferry")
	synctest.Test(t, func(t *testing.T) {
		look, err := s.store.Look()
		if err != nil {
			t.Fatal(err)
		}
		project.StickResolvesForTest(t, func(path string) bool { return strings.HasPrefix(path, "/mnt/gone") })
		if _, err := look.Keys([]string{s.at("code/api"), "/mnt/gone/api"}); !errors.Is(err, project.ErrUnsure) {
			t.Errorf("Keys = %v, want ErrUnsure", err)
		}
		key, err := look.Keys([]string{s.at("code/api")})
		if err != nil {
			t.Fatal(err)
		}
		if to, _ := look.To(s.at("code/api"), key); to != s.at("code/ferry") {
			t.Errorf("To = %q, want ferry", to)
		}
	})
}

// By its spelling alone a session's folder could be missed, and once projects.json has
// moved on nothing would say that it went too.
func TestFollower_AFolderThatDoesNotAnswerPutsItAllOff(t *testing.T) {
	for name, saved := range map[string]struct{ session, alias string }{
		"a session's": {"link/api", "code/api"},
		"an alias's":  {"code/api", "link/api"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, "code/api")
			if err := os.Symlink(s.at("code"), s.at("link")); err != nil {
				t.Fatal(err)
			}
			s.open(t, "code/api")
			aliases, state := filepath.Join(t.TempDir(), "aliases"), t.TempDir()
			f := follow.Follower{Projects: s.store, Aliases: alias.NewStore(aliases), StateDir: state}
			write := func(path, content string) {
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write(aliases, "a="+s.at(saved.alias)+"\n")
			write(sessionindex.Path(state), fmt.Sprintf(`{"version":2,"sessions":[{"name":"api","dir":%q}]}`, s.at(saved.session)))
			s.mv(t, "code/api", "code/ferry")
			before := s.content(t)

			synctest.Test(t, func(t *testing.T) {
				project.StickResolvesForTest(t, func(path string) bool { return path == s.at("link/api") })
				if _, err := f.Follow(t.Context()); !errors.Is(err, project.ErrUnsure) {
					t.Errorf("Follow = %v, want ErrUnsure", err)
				}
			})
			if after := s.content(t); after != before {
				t.Errorf("projects.json = %s, want it as it was, %s", after, before)
			}

			if _, err := f.Follow(t.Context()); err != nil {
				t.Fatal(err)
			}
			idx, err := sessionindex.Read(state)
			if err != nil {
				t.Fatal(err)
			}
			line, err := os.ReadFile(aliases)
			if err != nil {
				t.Fatal(err)
			}
			if e, _ := idx.Lookup("api"); e.Dir != s.at("code/ferry") || string(line) != "a="+s.at("code/ferry")+"\n" {
				t.Errorf("dir = %q and aliases %q, want both in ferry once the disk answers", e.Dir, line)
			}
			s.assertStored(t, map[string]string{"code/ferry": "ferry"})
		})
	}
}

// The sessions haven't followed, so it is no ErrRest, which says that they have.
func TestFollower_ADoubtOnWhatMovedIsSaid(t *testing.T) {
	s := newSite(t, "code/api/cmd")
	s.open(t, "code/api", "code/api/cmd")
	f := follow.Follower{Projects: s.store, Aliases: alias.NewStore(filepath.Join(t.TempDir(), "aliases")), StateDir: t.TempDir()}
	s.mv(t, "code/api", "code/ferry")
	synctest.Test(t, func(t *testing.T) {
		project.StickResolvesForTest(t, func(path string) bool { return path == s.at("code/api/cmd") })
		if _, err := f.Follow(t.Context()); !errors.Is(err, project.ErrUnsure) || errors.Is(err, follow.ErrRest) {
			t.Errorf("Follow = %v, want ErrUnsure alone", err)
		}
	})
}

func TestMovesTo(t *testing.T) {
	s := newSite(t, "code/api/docs")
	s.open(t, "code/api")
	s.mv(t, "code/api", "code/ferry")
	look, err := s.store.Look()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", s.base)
	t.Chdir(s.at("code/ferry"))
	for _, tt := range []struct{ name, path, want string }{
		{"the folder itself", s.at("code/api"), "code/ferry"},
		{"one under it", s.at("code/api/docs/old"), "code/ferry/docs/old"},
		{"by a path from the home directory", "~/code/api/docs", "code/ferry/docs"},
		{"by a path not as it is cleaned", s.at("code") + "/./api/", "code/ferry"},
		{"one that only starts as its name does", s.at("code/api-old"), ""},
		{"the folder it was in", s.at("code"), ""},
		{"no path at all", "", ""},
		{"a path from wherever Portal is run", "../api", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			to, moved := look.To(tt.path, project.Keys([]string{tt.path}))
			if s.short(to) != tt.want || moved != (tt.want != "") {
				t.Errorf("To(%q) = %q, %v; want %q", tt.path, to, moved, tt.want)
			}
		})
	}

	t.Run("one typed in another case, where the disk takes it for the same", func(t *testing.T) {
		s.needsAnyCase(t)
		path := s.at("code/API/docs")
		if to, _ := look.To(path, project.Keys([]string{path})); to != s.at("code/ferry/docs") {
			t.Errorf("To(%q) = %q, want it under ferry", path, to)
		}
	})
}
