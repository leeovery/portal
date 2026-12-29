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
	if err := k.follower.Follow(t.Context()); err != nil {
		t.Fatalf("Follow: %v", err)
	}

	k.assertProject(t, "clients/ferry", "ferry")
	k.assertAliases(t, "# mine", "a=~/clients/ferry", "docs="+k.at("clients/ferry/docs"), "w=~/code/web", "old=~/code/api-old")
	k.assertFolders(t, "running", k.at("clients/ferry"), k.at("clients/ferry"), k.at("clients/ferry/cmd"))
	k.assertFolders(t, "asleep", k.at("clients/ferry/.trees/fix"), k.at("clients/ferry"), k.at("clients/ferry/.trees/fix"))
	k.assertFolders(t, "worktree", k.at("trees/fix"), k.at("clients/ferry"), k.at("trees/fix"))
	k.assertFolders(t, "other", k.at("code/web"), k.at("code/web"), k.at("code/web"))

	left := k.contents(t)
	if err := k.follower.Follow(t.Context()); err != nil {
		t.Fatalf("a second Follow: %v", err)
	}
	if again := k.contents(t); !maps.Equal(again, left) {
		t.Errorf("a second look left %q, want what the first did, %q", again, left)
	}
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
			if err := k.follower.Follow(t.Context()); err != nil {
				t.Fatalf("Follow: %v", err)
			}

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
	if err := k.follower.Follow(t.Context()); err != nil {
		t.Fatalf("Follow: %v", err)
	}

	k.assertFolders(t, "api", k.at("disk/code/ferry"), k.at("disk/code/ferry"), k.at("disk/code/ferry/cmd"))
	k.assertAliases(t, "a=~/disk/code/ferry", "b=~/disk/code/ferry")
}

// projects.json alone says where each folder was, so it is written last.
func TestFollow_CutShortItIsFinishedByTheNext(t *testing.T) {
	staged := func(t *testing.T) kept {
		k := newKept(t, "code/api")
		k.open(t, "code/api")
		k.saveSessions(t, sessionindex.Entry{Name: "api", Dir: k.at("code/api"), Project: k.at("code/api"), Cwd: k.at("code/api")})
		k.saveAliases(t, "a=~/code/api")
		k.mv(t, "code/api", "code/ferry")
		return k
	}
	const nothing, sessions, both = "nothing", "the sessions", "the sessions and the aliases"
	assertDone := func(t *testing.T, k kept, done string) {
		t.Helper()
		dir, line := "code/api", "a=~/code/api"
		if done != nothing {
			dir = "code/ferry"
		}
		if done == both {
			line = "a=~/code/ferry"
		}
		k.assertFolders(t, "api", k.at(dir), k.at(dir), k.at(dir))
		k.assertAliases(t, line)
		k.assertProject(t, "code/api", "api")
	}
	closed := func(file func(k kept) string) func(t *testing.T, k kept) (mend func()) {
		return func(t *testing.T, k kept) func() {
			dir := filepath.Dir(file(k))
			reopen := func() { _ = os.Chmod(dir, 0o700) }
			t.Cleanup(reopen)
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			return reopen
		}
	}
	for _, tt := range []struct {
		name string
		cut  func(t *testing.T, k kept) (mend func())
		done string
	}{
		{"the sessions can't be read", func(t *testing.T, k kept) func() {
			was := k.contents(t)[k.session]
			write(t, k.session, "{")
			return func() { write(t, k.session, was) }
		}, nothing},
		{"the sessions can't be written", closed(func(k kept) string { return k.session }), nothing},
		{"the aliases can't be written", closed(func(k kept) string { return k.aliases }), sessions},
		{"the projects can't be written", closed(func(k kept) string { return k.projects }), both},
	} {
		t.Run(tt.name, func(t *testing.T) {
			k := staged(t)
			mend := tt.cut(t, k)

			if err := k.follower.Follow(t.Context()); err == nil {
				t.Fatal("Follow = nil, want what stopped it")
			}

			mend()
			assertDone(t, k, tt.done)
			if stale, err := k.follower.Projects.StaleEntries(); err != nil || len(stale) != 0 {
				t.Errorf("stale = %+v, %v; want none, api having yet to be followed", stale, err)
			}
			if err := k.follower.Follow(t.Context()); err != nil {
				t.Fatalf("the next Follow: %v", err)
			}
			k.assertFolders(t, "api", k.at("code/ferry"), k.at("code/ferry"), k.at("code/ferry"))
			k.assertAliases(t, "a=~/code/ferry")
			k.assertProject(t, "code/ferry", "ferry")
		})
	}

	t.Run("Portal is ending", func(t *testing.T) {
		k := staged(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := k.follower.Follow(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("Follow = %v, want its context's end", err)
		}
		assertDone(t, k, nothing)
	})
}

// With nothing moved, only what each folder is, is kept.
func TestFollow_WithNothingMovedReadsNoSessionAndNoAlias(t *testing.T) {
	k := newKept(t, "code/api")
	write(t, k.projects, `{"version":2,"projects":{"`+k.at("code/api")+`":{"name":"api"}},"groups":[]}`)
	write(t, k.session, "{")
	if err := os.Mkdir(k.aliases, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := k.follower.Follow(t.Context()); err != nil {
		t.Errorf("Follow = %v, want neither file read", err)
	}

	if data, err := os.ReadFile(k.projects); err != nil || !strings.Contains(string(data), `"born"`) {
		t.Errorf("projects.json = %s, %v; want the folder it saw kept", data, err)
	}
}

func TestFollow_SaysWhyTheProjectsCannotBeRead(t *testing.T) {
	k := newKept(t)
	write(t, k.projects, `{"version":3}`)
	if err := k.follower.Follow(t.Context()); !errors.Is(err, project.ErrMalformed) {
		t.Errorf("Follow = %v, want ErrMalformed", err)
	}
}
