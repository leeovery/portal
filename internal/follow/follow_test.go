package follow_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/leeovery/portal/internal/alias"
	"github.com/leeovery/portal/internal/follow"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/sessionindex"
)

// kept is all Portal keeps, each file in a directory of its own, and a home directory
// with the folders it is of.
type kept struct {
	home                       string
	follower                   follow.Follower
	projects, aliases, session string
}

func newKept(t *testing.T, folders ...string) kept {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("Portal finds a folder that has moved on macOS alone")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	k := kept{home: home, projects: filepath.Join(t.TempDir(), "projects.json"), aliases: filepath.Join(t.TempDir(), "aliases")}
	k.follower = follow.Follower{Projects: project.NewStore(k.projects), Aliases: alias.NewStore(k.aliases), StateDir: t.TempDir()}
	k.session = sessionindex.Path(k.follower.StateDir)
	for _, folder := range folders {
		if err := os.MkdirAll(k.at(folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return k
}

func (k kept) at(folder string) string { return filepath.Join(k.home, folder) }

func (k kept) open(t *testing.T, folder string) {
	t.Helper()
	if _, err := k.follower.Projects.Upsert(k.at(folder), project.DefaultName(folder), "internal"); err != nil {
		t.Fatal(err)
	}
}

func (k kept) mv(t *testing.T, from, to string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(k.at(to)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(k.at(from), k.at(to)); err != nil {
		t.Fatal(err)
	}
}

func (k kept) saveAliases(t *testing.T, lines ...string) {
	t.Helper()
	write(t, k.aliases, strings.Join(lines, "\n")+"\n")
}

// saveSessions saves each session by its name, made in and last working in the folders
// given, of the project given.
func (k kept) saveSessions(t *testing.T, entries ...sessionindex.Entry) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"version": sessionindex.SchemaVersion, "sessions": entries})
	if err != nil {
		t.Fatal(err)
	}
	write(t, k.session, string(data))
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// contents is each file Portal keeps, whole, by its path.
func (k kept) contents(t *testing.T) map[string]string {
	t.Helper()
	contents := map[string]string{}
	for _, path := range []string{k.projects, k.aliases, k.session} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		contents[path] = string(data)
	}
	return contents
}

func (k kept) entry(t *testing.T, name string) sessionindex.Entry {
	t.Helper()
	idx, err := sessionindex.Read(k.follower.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	e, ok := idx.Lookup(name)
	if !ok {
		t.Fatalf("no entry for %s", name)
	}
	return e
}

func (k kept) assertProject(t *testing.T, folder, name string) {
	t.Helper()
	c, err := k.follower.Projects.Load()
	if err != nil || len(c.Projects) != 1 || c.Projects[0].Path != k.at(folder) || c.Projects[0].Name != name {
		t.Errorf("projects = %+v, %v; want %s alone, at %s", c.Projects, err, name, folder)
	}
}

func (k kept) assertAliases(t *testing.T, lines ...string) {
	t.Helper()
	data, err := os.ReadFile(k.aliases)
	if want := strings.Join(lines, "\n") + "\n"; err != nil || string(data) != want {
		t.Errorf("aliases = %q, %v; want %q", data, err, want)
	}
}

func (k kept) assertFolders(t *testing.T, name, dir, projectDir, cwd string) {
	t.Helper()
	if e := k.entry(t, name); e.Dir != dir || e.Project != projectDir || e.Cwd != cwd {
		t.Errorf("%s = made in %q, of %q, last in %q; want %q, %q and %q", name, e.Dir, e.Project, e.Cwd, dir, projectDir, cwd)
	}
}

func TestFollow_TheSessionsAndAliasesGoWithTheProject(t *testing.T) {
	k := newKept(t, "code/api/.trees/fix", "code/web")
	k.open(t, "code/api")
	k.saveSessions(t,
		sessionindex.Entry{Name: "running", Dir: k.at("code/api"), Project: k.at("code/api"), Cwd: k.at("code/api/cmd")},
		sessionindex.Entry{Name: "asleep", Dir: k.at("code/api/.trees/fix"), Project: k.at("code/api"), Cwd: k.at("code/api/.trees/fix"), Owed: true},
		sessionindex.Entry{Name: "worktree", Dir: k.at("trees/fix"), Project: k.at("code/api"), Cwd: k.at("trees/fix")},
		sessionindex.Entry{Name: "other", Dir: k.at("code/web"), Project: k.at("code/web"), Cwd: k.at("code/web")},
	)
	k.saveAliases(t, "# mine", "a=~/code/api", "docs="+k.at("code/api/docs"), "w=~/code/web", "old=~/code/api-old")

	k.mv(t, "code/api", "clients/ferry")
	k.follow(t, false)

	k.assertProject(t, "clients/ferry", "ferry")
	k.assertAliases(t, "# mine", "a=~/clients/ferry", "docs="+k.at("clients/ferry/docs"), "w=~/code/web", "old=~/code/api-old")
	k.assertFolders(t, "running", k.at("clients/ferry"), k.at("clients/ferry"), k.at("clients/ferry/cmd"))
	k.assertFolders(t, "asleep", k.at("clients/ferry/.trees/fix"), k.at("clients/ferry"), k.at("clients/ferry/.trees/fix"))
	k.assertFolders(t, "worktree", k.at("trees/fix"), k.at("clients/ferry"), k.at("trees/fix"))
	k.assertFolders(t, "other", k.at("code/web"), k.at("code/web"), k.at("code/web"))

	k.assertSettled(t)
}

func TestFollow_AnAliasIsWrittenAsItWas(t *testing.T) {
	for _, tt := range []struct{ name, home, was, to, want string }{
		{"from the home directory, one still in it", "me", "~/api", "me/ferry", "~/ferry"},
		{"from the home directory, one that has left it", "me", "~/api", "code/ferry", "{base}/code/ferry"},
		{"whole, one still in it", "me", "{base}/me/api", "me/ferry", "{base}/me/ferry"},
		{"from a home directory reached by a link", "link", "~/api", "me/ferry", "~/ferry"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			k := newKept(t, "me/api", "code")
			if err := os.Symlink(k.at("me"), k.at("link")); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HOME", k.at(tt.home))
			k.open(t, "me/api")
			k.saveAliases(t, "a="+strings.Replace(tt.was, "{base}", k.home, 1))

			k.mv(t, "me/api", tt.to)
			k.follow(t, false)

			k.assertAliases(t, "a="+strings.Replace(tt.want, "{base}", k.home, 1))
		})
	}
}

// Paths are told apart as the disk tells them, however each was written.
func TestFollow_WhatIsSpelledAnotherWayGoesToo(t *testing.T) {
	k := newKept(t, "disk/code/api/cmd")
	if err := os.Symlink(k.at("disk/code"), k.at("code")); err != nil {
		t.Fatal(err)
	}
	k.open(t, "code/api")
	k.saveSessions(t, sessionindex.Entry{Name: "api", Dir: k.at("code/api"), Project: k.at("disk/code/api"), Cwd: k.at("disk/code/api/cmd")})
	k.saveAliases(t, "a=~/disk/code/api", "b=~/code/api/")

	k.mv(t, "disk/code/api", "disk/code/ferry")
	k.follow(t, false)

	k.assertFolders(t, "api", k.at("disk/code/ferry"), k.at("disk/code/ferry"), k.at("disk/code/ferry/cmd"))
	k.assertAliases(t, "a=~/disk/code/ferry", "b=~/disk/code/ferry")
}

// closed has nothing written in the directory of file, until mend.
func closed(t *testing.T, file string) (mend func()) {
	t.Helper()
	dir := filepath.Dir(file)
	mend = func() { _ = os.Chmod(dir, 0o700) }
	t.Cleanup(mend)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	return mend
}

// follow is one Follow, which is to fail where it says so.
func (k kept) follow(t *testing.T, fails bool) {
	t.Helper()
	if _, err := k.follower.Follow(t.Context()); (err != nil) != fails {
		t.Fatalf("Follow = %v, want it to fail: %v", err, fails)
	}
}

// Whatever a Follow is cut short by, the next finishes it, wherever the folder has got to
// by then.
func TestFollow_CutShortItIsFinishedByTheNext(t *testing.T) {
	staged := func(t *testing.T) kept {
		k := newKept(t, "code/api")
		k.open(t, "code/api")
		k.saveSessions(t, sessionindex.Entry{Name: "api", Dir: k.at("code/api"), Project: k.at("code/api"), Cwd: k.at("code/api")})
		k.saveAliases(t, "a=~/code/api")
		k.mv(t, "code/api", "code/ferry")
		return k
	}
	assertAt := func(t *testing.T, k kept, session, alias, projects string) {
		t.Helper()
		k.assertFolders(t, "api", k.at(session), k.at(session), k.at(session))
		k.assertAliases(t, "a=~/"+alias)
		k.assertProject(t, projects, filepath.Base(projects))
	}
	for _, tt := range []struct {
		name string
		cut  func(t *testing.T, k kept) (mend func())
		// sessions, aliases and projects are where each is left.
		sessions, aliases, projects string
		// rest is whether what is left is no session.
		rest bool
	}{
		{"the sessions can't be read", func(t *testing.T, k kept) func() {
			was := k.contents(t)[k.session]
			write(t, k.session, "{")
			return func() { write(t, k.session, was) }
		}, "code/api", "code/api", "code/api", false},
		{"the projects can't be written", func(t *testing.T, k kept) func() { return closed(t, k.projects) }, "code/api", "code/api", "code/api", false},
		{"the sessions can't be written", func(t *testing.T, k kept) func() { return closed(t, k.session) }, "code/api", "code/ferry", "code/ferry", false},
		{"the aliases can't be written", func(t *testing.T, k kept) func() { return closed(t, k.aliases) }, "code/ferry", "code/api", "code/ferry", true},
		{"neither the sessions nor the aliases can be written", func(t *testing.T, k kept) func() {
			sessions, aliases := closed(t, k.session), closed(t, k.aliases)
			return func() { sessions(); aliases() }
		}, "code/api", "code/api", "code/ferry", false},
	} {
		for then, now := range map[string]string{"its folder stays there": "code/ferry", "its folder moves on": "clients/quay"} {
			t.Run(tt.name+", and "+then, func(t *testing.T) {
				k := staged(t)
				mend := tt.cut(t, k)

				for range 2 {
					if _, err := k.follower.Follow(t.Context()); err == nil || errors.Is(err, follow.ErrRest) != tt.rest {
						t.Errorf("Follow = %v, want it to fail, and as ErrRest: %v", err, tt.rest)
					}
				}

				mend()
				assertAt(t, k, tt.sessions, tt.aliases, tt.projects)
				if stale, err := k.follower.Projects.StaleEntries(); err != nil || len(stale) != 0 {
					t.Errorf("stale = %+v, %v; want none", stale, err)
				}
				if now != "code/ferry" {
					k.mv(t, "code/ferry", now)
				}
				k.follow(t, false)
				assertAt(t, k, now, now, now)
				k.assertSettled(t)
			})
		}
	}

	t.Run("its folder moves on while the aliases still can't be written", func(t *testing.T) {
		k := staged(t)
		mend := closed(t, k.aliases)
		k.follow(t, true)
		k.mv(t, "code/ferry", "clients/quay")
		k.follow(t, true)
		assertAt(t, k, "clients/quay", "code/api", "clients/quay")
		mend()
		k.follow(t, false)
		assertAt(t, k, "clients/quay", "clients/quay", "clients/quay")
	})

	t.Run("all is done, but projects.json can't be written to say so", func(t *testing.T) {
		k := staged(t)
		sessions, aliases := closed(t, k.session), closed(t, k.aliases)
		k.follow(t, true)
		sessions()
		aliases()
		mend := closed(t, k.projects)
		if _, err := k.follower.Follow(t.Context()); !errors.Is(err, follow.ErrRest) {
			t.Errorf("Follow = %v, want ErrRest", err)
		}
		assertAt(t, k, "code/ferry", "code/ferry", "code/ferry")
		mend()
		k.follow(t, false)
		k.assertSettled(t)
	})

	t.Run("Portal is ending", func(t *testing.T) {
		k := staged(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := k.follower.Follow(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("Follow = %v, want its context's end", err)
		}
		assertAt(t, k, "code/api", "code/api", "code/api")
	})
}

// assertSettled holds that another Follow finds nothing left to do.
func (k kept) assertSettled(t *testing.T) {
	t.Helper()
	left := k.contents(t)
	k.follow(t, false)
	if again := k.contents(t); !maps.Equal(again, left) {
		t.Errorf("a second look left %q, want what the first did, %q", again, left)
	}
	if strings.Contains(left[k.projects], "following") {
		t.Errorf("projects.json = %s, want nothing left to do", left[k.projects])
	}
}

// Where two folders changed places, a session of one is where the other's was, and to
// move it a second time would send it back.
func TestFollow_FoldersThatChangedPlacesTakeTheirOwnWithThem(t *testing.T) {
	staged := func(t *testing.T) kept {
		k := newKept(t, "code/api/cmd", "code/web/cmd")
		k.open(t, "code/api")
		k.open(t, "code/web")
		k.saveSessions(t,
			sessionindex.Entry{Name: "api", Dir: k.at("code/api"), Project: k.at("code/api"), Cwd: k.at("code/api/cmd")},
			sessionindex.Entry{Name: "web", Dir: k.at("code/web"), Project: k.at("code/web"), Cwd: k.at("code/web/cmd")},
			sessionindex.Entry{Name: "both", Dir: k.at("code/web"), Project: k.at("code/web"), Cwd: k.at("code/api")},
		)
		k.saveAliases(t, "a=~/code/api", "w="+k.at("code/web/cmd"))
		k.mv(t, "code/web", "code/tmp")
		k.mv(t, "code/api", "code/web")
		k.mv(t, "code/tmp", "code/api")
		return k
	}
	assertSessions := func(t *testing.T, k kept) {
		t.Helper()
		k.assertFolders(t, "api", k.at("code/web"), k.at("code/web"), k.at("code/web/cmd"))
		k.assertFolders(t, "web", k.at("code/api"), k.at("code/api"), k.at("code/api/cmd"))
		k.assertFolders(t, "both", k.at("code/api"), k.at("code/api"), k.at("code/web"))
	}

	t.Run("in one go", func(t *testing.T) {
		k := staged(t)
		k.follow(t, false)
		assertSessions(t, k)
		k.assertAliases(t, "a=~/code/web", "w="+k.at("code/api/cmd"))
		k.assertSettled(t)
	})

	t.Run("cut short between the sessions and the aliases, time and again", func(t *testing.T) {
		k := staged(t)
		mend := closed(t, k.aliases)
		for range 3 {
			k.follow(t, true)
			assertSessions(t, k)
		}
		mend()
		k.follow(t, false)
		assertSessions(t, k)
		k.assertAliases(t, "a=~/code/web", "w="+k.at("code/api/cmd"))
		k.assertSettled(t)
	})

	t.Run("cut short before the aliases, one of them set again since", func(t *testing.T) {
		k := staged(t)
		mend := closed(t, k.aliases)
		k.follow(t, true)
		mend()
		k.saveAliases(t, "a=~/clients", "w="+k.at("code/web/cmd"))
		k.follow(t, false)
		k.assertAliases(t, "a=~/clients", "w="+k.at("code/api/cmd"))
	})
}

// The daemon looks as an open does.
func TestFollow_ManyAtOnceDoAsOne(t *testing.T) {
	k := newKept(t, "code/api", "code/web")
	k.open(t, "code/api")
	k.open(t, "code/web")
	k.saveSessions(t,
		sessionindex.Entry{Name: "api", Dir: k.at("code/api"), Project: k.at("code/api")},
		sessionindex.Entry{Name: "web", Dir: k.at("code/web"), Project: k.at("code/web")},
	)
	k.saveAliases(t, "a=~/code/api", "w=~/code/web")
	k.mv(t, "code/web", "code/tmp")
	k.mv(t, "code/api", "code/web")
	k.mv(t, "code/tmp", "code/api")

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			f := k.follower
			f.Aliases = alias.NewStore(k.aliases)
			if _, err := f.Follow(t.Context()); err != nil && !errors.Is(err, project.ErrChanged) {
				t.Errorf("Follow: %v", err)
			}
		})
	}
	wg.Wait()

	k.follow(t, false)
	k.assertFolders(t, "api", k.at("code/web"), k.at("code/web"), "")
	k.assertFolders(t, "web", k.at("code/api"), k.at("code/api"), "")
	k.assertAliases(t, "a=~/code/web", "w=~/code/api")
	k.assertSettled(t)
}

// What another changed between the look and the lock is looked at again. The aliases,
// read between the two, are a pipe here, which holds the first look up.
func TestFollow_LooksAgainAtWhatChangedMeanwhile(t *testing.T) {
	k := newKept(t, "code/api", "code/web")
	k.open(t, "code/api")
	k.saveSessions(t)
	if err := syscall.Mkfifo(k.aliases, 0o600); err != nil {
		t.Fatal(err)
	}
	k.mv(t, "code/api", "code/ferry")
	followed := make(chan error, 1)
	go func() { _, err := k.follower.Follow(t.Context()); followed <- err }()
	pipe, err := os.OpenFile(k.aliases, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	k.open(t, "code/web")
	k.mv(t, "code/ferry", "code/quay")
	if err := os.Remove(k.aliases); err != nil {
		t.Fatal(err)
	}
	k.saveAliases(t, "a=~/code/api")
	if err := pipe.Close(); err != nil {
		t.Fatal(err)
	}

	if err := <-followed; err != nil {
		t.Fatalf("Follow: %v", err)
	}
	k.assertAliases(t, "a=~/code/quay")
	if c, err := k.follower.Projects.Load(); err != nil || len(c.Projects) != 2 || c.Projects[1].Path != k.at("code/quay") {
		t.Errorf("projects = %+v, %v; want web, and api where it got to, quay", c.Projects, err)
	}
}

// With nothing moved, only what each folder is, is kept.
func TestFollow_WithNothingMovedReadsNoSessionAndNoAlias(t *testing.T) {
	k := newKept(t, "code/api")
	write(t, k.projects, `{"version":2,"projects":{"`+k.at("code/api")+`":{"name":"api"}},"groups":[]}`)
	write(t, k.session, "{")
	if err := os.Mkdir(k.aliases, 0o700); err != nil {
		t.Fatal(err)
	}

	k.follow(t, false)

	if data, err := os.ReadFile(k.projects); err != nil || !strings.Contains(string(data), `"born"`) {
		t.Errorf("projects.json = %s, %v; want the folder it saw kept", data, err)
	}
}

func TestFollow_SaysWhyTheProjectsCannotBeRead(t *testing.T) {
	k := newKept(t)
	write(t, k.projects, `{"version":3}`)
	if _, err := k.follower.Follow(t.Context()); !errors.Is(err, project.ErrMalformed) {
		t.Errorf("Follow = %v, want ErrMalformed", err)
	}
}

// What was left makes no sense where another wrote it, and stops nothing.
func TestFollow_ForgetsWhatWasLeftThatMakesNoSense(t *testing.T) {
	for _, left := range []string{`7`, `null`, `"x"`, `{"sessions":[]}`, `{"sessions":{"gone":{"was":{"dir":"/a"},"now":{"dir":"/b"}}}}`} {
		t.Run(left, func(t *testing.T) {
			k := newKept(t, "code/api")
			k.open(t, "code/api")
			k.saveSessions(t, sessionindex.Entry{Name: "api", Dir: k.at("code/api")})
			k.saveAliases(t, "a=~/code/api")
			write(t, k.projects, strings.Replace(k.contents(t)[k.projects], `"version": 2,`, `"version": 2, "following": `+left+`,`, 1))
			k.mv(t, "code/api", "code/ferry")

			k.follow(t, false)

			k.assertProject(t, "code/ferry", "ferry")
			k.assertFolders(t, "api", k.at("code/ferry"), "", "")
			k.assertSettled(t)
		})
	}
}
