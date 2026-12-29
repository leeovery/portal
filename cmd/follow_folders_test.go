package cmd

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/portal/cmd/bootstrap"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

// movable is a folder, api, that is a project called Billing, in the group quay and
// aliased as a, and projects.json, the aliases and the state directory as every surface
// finds them.
type movable struct {
	base     string
	projects *project.Store
	aliases  string
	stateDir string
}

func stageMovable(t *testing.T) movable {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("Portal finds a folder that has moved on macOS alone")
	}
	// The daemon leaves /Volumes out, and the test's own directory may be there.
	dir, err := os.MkdirTemp("/tmp", "pd-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	base, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := movable{base: base, aliases: filepath.Join(t.TempDir(), "aliases"), stateDir: isolateStateDir(t)}
	projects := filepath.Join(t.TempDir(), "projects.json")
	t.Setenv("PORTAL_PROJECTS_FILE", projects)
	t.Setenv("PORTAL_ALIASES_FILE", m.aliases)
	m.projects = project.NewStore(projects)
	if err := os.Mkdir(m.at("api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.aliases, []byte("a="+m.at("api")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.projects.Upsert(m.at("api"), "Billing", "cli"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.projects.SetGroup(m.at("api"), "quay", "cli"); err != nil {
		t.Fatal(err)
	}
	return m
}

func (m movable) at(folder string) string { return filepath.Join(m.base, folder) }

func (m movable) mv(t *testing.T, from, to string) {
	t.Helper()
	if err := os.Rename(m.at(from), m.at(to)); err != nil {
		t.Fatal(err)
	}
}

func (m movable) mkdir(t *testing.T, folder string) {
	t.Helper()
	if err := os.MkdirAll(m.at(folder), 0o755); err != nil {
		t.Fatal(err)
	}
}

// replaced has Billing's folder leave api for ferry, and that of web, a project too, take
// its place.
func (m movable) replaced(t *testing.T) {
	t.Helper()
	m.mkdir(t, "web")
	if _, err := m.projects.Upsert(m.at("web"), "web", "cli"); err != nil {
		t.Fatal(err)
	}
	m.mv(t, "api", "ferry")
	m.mv(t, "web", "api")
}

func (m movable) assertAt(t *testing.T, folder string) {
	t.Helper()
	c, err := m.projects.Load()
	if err != nil || len(c.Projects) != 1 || c.Projects[0].Path != m.at(folder) || c.Projects[0].Name != "Billing" || c.Projects[0].Group != "quay" {
		t.Errorf("projects = %+v, %v; want Billing alone, in quay, at %s", c.Projects, err, folder)
	}
	if got, want := string(readFileBytes(t, m.aliases)), "a="+m.at(folder)+"\n"; got != want {
		t.Errorf("aliases = %q, want %q", got, want)
	}
}

func TestDaemonFollowsFoldersEachMinute(t *testing.T) {
	m := stageMovable(t)
	m.mv(t, "api", "ferry")
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() { defer close(ended); followingFolders(m.stateDir, m.projects)(ctx) }()

		synctest.Sleep(followEvery - time.Second)
		m.assertAt(t, "api")
		synctest.Sleep(time.Second)
		m.assertAt(t, "ferry")

		m.mv(t, "ferry", "boats")
		synctest.Sleep(followEvery)
		m.assertAt(t, "boats")

		cancel()
		<-ended
	})
}

// A file nobody has mended is the same news each minute.
func TestDaemonSaysOnceWhyItCannotFollow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	write := func(t *testing.T, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(t, "{")
	sink := logtest.Install(t)
	said := func() int {
		return len(sink.Records().Matching("projects", "move").AtExactLevel(slog.LevelWarn))
	}
	synctest.Test(t, func(t *testing.T) {
		go followingFolders(t.TempDir(), project.NewStore(path))(t.Context())
		synctest.Sleep(10 * followEvery)
		if got := said(); got != 1 {
			t.Errorf("said %d times in ten minutes, want once", got)
		}

		write(t, `{"version":2,"projects":{},"groups":[]}`)
		synctest.Sleep(followEvery)
		write(t, "{")
		synctest.Sleep(3 * followEvery)
		if got := said(); got != 2 {
			t.Errorf("said %d times, want once more for a file broken again", got)
		}
	})
}

// Each alias is an errand of its own, and none can be run until the file can be written.
func TestDaemonSaysOnceThatItCannotWriteTheAliases(t *testing.T) {
	m := stageMovable(t)
	if err := os.WriteFile(m.aliases, []byte("a="+m.at("api")+"\nb="+m.at("api")+"\nc="+m.at("api")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.mv(t, "api", "ferry")
	mend := closeDir(t, filepath.Dir(m.aliases))
	sink := logtest.Install(t)
	synctest.Test(t, func(t *testing.T) {
		go followingFolders(m.stateDir, m.projects)(t.Context())
		synctest.Sleep(10 * followEvery)
		rec := sink.Records().AtOrAboveLevel(slog.LevelWarn).Only(t, "why the aliases haven't followed")
		logtest.AssertWriteFailure(t, rec, "write-failed-temp-create", fileutil.ErrWriteTempCreate)

		mend()
		synctest.Sleep(followEvery)
	})
	if got, want := string(readFileBytes(t, m.aliases)), "a="+m.at("ferry")+"\nb="+m.at("ferry")+"\nc="+m.at("ferry")+"\n"; got != want {
		t.Errorf("aliases = %q, want %q once they can be written", got, want)
	}
}

// closeDir has nothing written in dir, until mend.
func closeDir(t *testing.T, dir string) (mend func()) {
	t.Helper()
	mend = func() { _ = os.Chmod(dir, 0o700) }
	t.Cleanup(mend)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	return mend
}

// As it starts, the daemon records the project of each session saved with none, and one
// whose folder has only moved is of the project that did, not of the folder it left.
func TestDaemonFollowsFoldersBeforeItRecordsProjects(t *testing.T) {
	m := stageMovable(t)
	saveIndex(t, m.stateDir, sessionindex.Entry{Name: "work", Dir: m.at("api"), CreatedAt: savedBeforeBoot})
	m.mv(t, "api", "ferry")
	deps, _ := newTestDaemon(t, &fakeSaver{})
	deps.RecordProjects = newDaemonDeps(m.stateDir, backendtest.New(), nil, nil).RecordProjects
	stop := make(chan os.Signal, 1)
	deps.Signals = stop
	loop := startLoop(t, deps)

	awaitProject(t, m.stateDir, "work", m.at("ferry"))

	if e := savedEntry(t, m.stateDir, "work"); e.Dir != m.at("ferry") {
		t.Errorf("entry = %+v, want it in ferry", e)
	}
	m.assertAt(t, "ferry")
	stop <- os.Interrupt
	if err := loop.awaitReturn(t, 10*time.Second); err != nil {
		t.Errorf("runLoop = %v", err)
	}
}

// Asked each minute, a share's disk would never sleep, so only what looks now and then
// asks after a folder in /Volumes. The startup disk is in there too, by a link.
func TestDaemonAsksNothingEachMinuteOfADiskInVolumes(t *testing.T) {
	m := stageMovable(t)
	volumes, err := filepath.Glob("/Volumes/*")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(volumes, func(volume string) bool { to, _ := os.Readlink(volume); return to == "/" })
	if i < 0 {
		t.Skip("the startup disk isn't in /Volumes")
	}
	projects := os.Getenv("PORTAL_PROJECTS_FILE")
	content := fmt.Sprintf(`{"version":2,"projects":{%q:{"name":"api"}},"groups":[]}`, volumes[i]+m.at("api"))
	if err := os.WriteFile(projects, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	synctest.Test(t, func(t *testing.T) {
		go followingFolders(m.stateDir, m.projects)(t.Context())
		synctest.Sleep(3 * followEvery)
	})
	if got := string(readFileBytes(t, projects)); got != content {
		t.Errorf("projects.json = %s, want nothing seen there", got)
	}

	followFolders(t.Context(), m.stateDir, m.projects)
	if got := string(readFileBytes(t, projects)); !strings.Contains(got, `"born"`) {
		t.Errorf("projects.json = %s, want the folder there seen", got)
	}
}

func TestDaemonIsGivenFoldersToFollow(t *testing.T) {
	m := stageMovable(t)
	m.mv(t, "api", "ferry")
	follows := newDaemonDeps(m.stateDir, backendtest.New(), nil, nil).FollowFolders
	synctest.Test(t, func(t *testing.T) {
		go follows(t.Context())
		synctest.Sleep(followEvery)
		m.assertAt(t, "ferry")
	})
}

// Renamed, then opened before the daemon has looked, a session starts in its folder, and
// not at home, nor in another folder that has taken its place.
func TestASleepingSessionStartsWhereItsFolderHasMovedTo(t *testing.T) {
	for name, wake := range map[string]func(ctx context.Context) error{
		"opened":            func(ctx context.Context) error { _, err := bringBack(ctx, "work"); return err },
		"by portal start":   func(ctx context.Context) error { _, err := bringBackUnopened(ctx, "work"); return err },
		"opened by its row": func(ctx context.Context) error { return bringBackShown(ctx, tui.Session{Name: "work", Asleep: true}) },
	} {
		for leaving, move := range map[string]func(t *testing.T, m movable){
			"nothing in its place": func(t *testing.T, m movable) { m.mv(t, "api", "ferry") },
			"another in its place": func(t *testing.T, m movable) { m.replaced(t) },
		} {
			t.Run(name+", with "+leaving, func(t *testing.T) {
				w := newKeptWorld(t)
				withBackendDeps(t, BackendDeps{Backend: envBackend{Fake: w.fake, env: attachEnv}})
				m := stageMovable(t)
				w.saved.Dir, w.saved.Project, w.saved.Cwd = m.at("api"), m.at("api"), m.at("api")
				saveIndex(t, m.stateDir, w.saved)
				move(t, m)

				if err := wake(t.Context()); err != nil {
					t.Fatalf("bring back: %v", err)
				}

				creates := w.fake.CallsTo(backendtest.OpCreate)
				if len(creates) != 1 || creates[0].Dir != m.at("ferry") {
					t.Errorf("Create calls = %+v, want one, in %s", creates, m.at("ferry"))
				}
				if e := savedEntry(t, m.stateDir, "work"); e.Dir != m.at("ferry") || e.Project != m.at("ferry") || e.Cwd != m.at("ferry") {
					t.Errorf("entry = %+v, want it all in ferry", e)
				}
			})
		}
	}
}

// Its folder can't be told from one that moved, whether nothing at all could be followed
// or the disk said nothing of that one.
func TestASleepingSessionWhoseFolderMayHaveMovedUnseenStaysAsleep(t *testing.T) {
	for name, hide := range map[string]func(t *testing.T, m movable){
		"nothing can be followed": func(t *testing.T, m movable) {
			m.mv(t, "code/web", "code/ferry")
			if err := os.WriteFile(os.Getenv("PORTAL_PROJECTS_FILE"), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"the disk won't say where it is": func(t *testing.T, m movable) {
			if err := os.Chmod(m.at("code"), 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(m.at("code"), 0o700) })
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newKeptWorld(t)
			withBackendDeps(t, BackendDeps{Backend: envBackend{Fake: w.fake, env: attachEnv}})
			m := stageMovable(t)
			m.mkdir(t, "code/web")
			if _, err := m.projects.Upsert(m.at("code/web"), "web", "cli"); err != nil {
				t.Fatal(err)
			}
			w.saved.Dir, w.saved.Cwd = m.at("code/web"), m.at("code/web")
			saveIndex(t, m.stateDir, w.saved)
			hide(t, m)

			_, err := bringBack(t.Context(), "work")

			if want := "its folder, " + m.at("code/web") + ", isn't there, and Portal can't tell whether it has moved: "; err == nil || !strings.HasPrefix(err.Error(), want) {
				t.Errorf("bring back = %v, want %q and why", err, want)
			}
			if creates := w.fake.CallsTo(backendtest.OpCreate); len(creates) != 0 {
				t.Errorf("Create calls = %+v, want none", creates)
			}
			if e := savedEntry(t, m.stateDir, "work"); e != w.saved {
				t.Errorf("entry = %+v, want it as it was, %+v", e, w.saved)
			}
		})
	}
}

// Whatever else is still to follow, a session's own folder has been looked for, and one
// that is nowhere sends it home.
func TestASleepingSessionWaitsForNoAliasToFollow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	w := newKeptWorld(t)
	withBackendDeps(t, BackendDeps{Backend: envBackend{Fake: w.fake, env: attachEnv}})
	m := stageMovable(t)
	w.saved.Dir, w.saved.Cwd = m.at("gone"), m.at("gone")
	saveIndex(t, m.stateDir, w.saved)
	m.mv(t, "api", "ferry")
	closeDir(t, filepath.Dir(m.aliases))

	if _, err := bringBack(t.Context(), "work"); err != nil {
		t.Fatalf("bring back: %v", err)
	}

	if creates := w.fake.CallsTo(backendtest.OpCreate); len(creates) != 1 || creates[0].Dir != home {
		t.Errorf("Create calls = %+v, want one, in %s", creates, home)
	}
}

func TestABootstrapLooksWhereAnEagerSessionsFolderHasMovedTo(t *testing.T) {
	productionGate(t, false, false)
	m := stageMovable(t)
	withFuncSeam(t, &bootstrapExe, func() (string, error) { return keptExe, nil })
	setPrefsFile(t, `{"resume_mode":"eager"}`)
	hooksFile := filepath.Join(t.TempDir(), "hooks.json")
	t.Setenv("PORTAL_HOOKS_FILE", hooksFile)
	if err := os.WriteFile(hooksFile, []byte(`{"work":{"on-resume":"make watch"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	saveIndex(t, m.stateDir, sessionindex.Entry{Name: "work", Dir: m.at("api"), Project: m.at("api"), CreatedAt: savedBeforeBoot})
	m.mv(t, "api", "ferry")
	production, err := newProductionBootstrap()
	if err != nil {
		t.Fatal(err)
	}
	runner, err := production.runner()
	if err != nil {
		t.Fatal(err)
	}

	look := runner.(bootstrap.Locked).LookAhead

	if err := state.RecordZmxDir(m.stateDir, zmx.CanonicalDir(t.TempDir())); err != nil {
		t.Fatal(err)
	}
	look(t.Context())
	if e := savedEntry(t, m.stateDir, "work"); e.Dir != m.at("api") {
		t.Errorf("entry = %+v, want nothing written in a state directory of another zmx directory's", e)
	}
	m.assertAt(t, "api")

	if err := state.RecordZmxDir(m.stateDir, zmx.CanonicalDir(zmx.DirFor(os.Environ()))); err != nil {
		t.Fatal(err)
	}
	look(t.Context())
	if e := savedEntry(t, m.stateDir, "work"); e.Dir != m.at("ferry") {
		t.Errorf("entry = %+v, want it in ferry before the lock is taken", e)
	}
}

// Known by its old place, the folder a session is started in is that project moved,
// never a second one.
func TestASessionStartedInAProjectsNewPlaceIsThatProjects(t *testing.T) {
	fake, rec := stageAttach(t)
	stageMint(t, fake, time.Date(2026, 11, 3, 9, 30, 0, 0, time.UTC))
	m := stageMovable(t)
	m.mv(t, "api", "ferry")

	if err := openPath(contextCommand(), m.at("ferry"), nil); err != nil {
		t.Fatalf("openPath: %v", err)
	}

	if name := rec.onlyRun(t).Session; !strings.HasPrefix(name, "Billing-") {
		t.Errorf("session = %q, want it named after Billing", name)
	}
	m.assertAt(t, "ferry")
}

func TestAProjectStoredWhereASessionStartsIsLookedForNoFurther(t *testing.T) {
	m := stageMovable(t)
	if err := os.Mkdir(m.at("web"), 0o755); err != nil {
		t.Fatal(err)
	}
	followed := 0
	store := followedProjects{Store: m.projects, follow: func() project.Look { followed++; return project.Look{} }}

	for _, folder := range []string{"api", "web", "web"} {
		if _, err := store.Upsert(m.at(folder), folder, "cli"); err != nil {
			t.Fatal(err)
		}
	}
	if followed != 1 {
		t.Errorf("followed %d times, want once, for web while it was new", followed)
	}

	if err := os.WriteFile(os.Getenv("PORTAL_PROJECTS_FILE"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Upsert(m.at("docs"), "docs", "cli"); err == nil || followed != 1 {
		t.Errorf("Upsert = %v, having followed %d times; want its own failure alone", err, followed)
	}
}

// Another project's folder has just left the place a session is started in.
func TestASessionStartedInAnotherProjectsOldPlaceIsOfTheOneThereNow(t *testing.T) {
	fake, rec := stageAttach(t)
	stageMint(t, fake, time.Date(2026, 11, 3, 9, 30, 0, 0, time.UTC))
	m := stageMovable(t)
	if err := os.Mkdir(m.at("web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := m.projects.Upsert(m.at("web"), "web", "cli"); err != nil {
		t.Fatal(err)
	}
	m.mv(t, "web", "web-old")
	m.mv(t, "api", "web")

	if err := openPath(contextCommand(), m.at("web"), nil); err != nil {
		t.Fatalf("openPath: %v", err)
	}

	if name := rec.onlyRun(t).Session; !strings.HasPrefix(name, "Billing-") {
		t.Errorf("session = %q, want it named after Billing", name)
	}
	c, err := m.projects.Load()
	if err != nil || len(c.Projects) != 2 {
		t.Fatalf("projects = %+v, %v; want two still", c.Projects, err)
	}
	for _, p := range c.Projects {
		if want := map[string]string{m.at("web"): "Billing", m.at("web-old"): "web-old"}[p.Path]; p.Name != want {
			t.Errorf("%s = %q, want %q", p.Path, p.Name, want)
		}
	}
}

// Named by an alias or a path before the daemon has looked, a folder that has moved is
// found where it is.
func TestATargetWhoseFolderHasMovedIsWhereItIsNow(t *testing.T) {
	targets := map[string][]string{"an alias": {"a"}, "an alias, pinned": {"-a", "a"}, "a path": {"{api}"}, "a path, pinned": {"-p", "{api}"}}
	for name, target := range targets {
		stage := func(t *testing.T) (movable, []string) {
			m := stageMovable(t)
			m.mv(t, "api", "ferry")
			var args []string
			for _, arg := range target {
				args = append(args, strings.Replace(arg, "{api}", m.at("api"), 1))
			}
			return m, args
		}
		t.Run("open: "+name, func(t *testing.T) {
			withBackendDeps(t, BackendDeps{Backend: backendtest.New()})
			withBootstrapDeps(t, BootstrapDeps{})
			m, args := stage(t)
			minted := ""
			withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, dir string, _ []string) error { minted = dir; return nil })

			if err := runOpen(args...); err != nil {
				t.Fatalf("open: %v", err)
			}
			if minted != m.at("ferry") {
				t.Errorf("opened %q, want ferry", minted)
			}
			m.assertAt(t, "ferry")
		})
		t.Run("start: "+name, func(t *testing.T) {
			w := newStartWorld(t)
			m, args := stage(t)
			openDeps.AliasLookup = &testAliasLookup{aliases: map[string]string{"a": m.at("api")}}
			openDeps.DirValidator = &testDirValidator{existing: map[string]bool{m.at("ferry"): true}}

			lines, err := w.start(t, args...)

			if err != nil || len(lines) != 1 || lines[0][1] != m.at("ferry") {
				t.Errorf("start = %q, %v; want one session, in ferry", lines, err)
			}
			m.assertAt(t, "ferry")
		})
	}

	t.Run("one that has gone is not found", func(t *testing.T) {
		withBackendDeps(t, BackendDeps{Backend: backendtest.New()})
		withBootstrapDeps(t, BootstrapDeps{})
		m := stageMovable(t)
		if err := os.Remove(m.at("api")); err != nil {
			t.Fatal(err)
		}
		if err := runOpen("a"); err == nil || err.Error() != "Directory not found: "+m.at("api") {
			t.Errorf("open = %v, want its folder not found", err)
		}
	})
}

// The first follows them all, and the disk has nothing to say of the second after that.
func TestEveryTargetOnALineWhoseFolderHasMovedIsFound(t *testing.T) {
	for name, targets := range map[string][]string{
		"aliases": {"-a", "x", "-a", "y"}, "bare aliases": {"x", "y"}, "paths": {"-p", "{x}", "-p", "{y}"}, "bare paths": {"{x}", "{y}"},
	} {
		stage := func(t *testing.T) (m movable, args []string) {
			m = stageMovable(t)
			for _, folder := range []string{"old/x", "old/y"} {
				m.mkdir(t, folder)
				if _, err := m.projects.Upsert(m.at(folder), filepath.Base(folder), "cli"); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(m.aliases, []byte("x="+m.at("old/x")+"\ny="+m.at("old/y")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			m.mv(t, "old", "new")
			for _, arg := range targets {
				args = append(args, strings.NewReplacer("{x}", m.at("old/x"), "{y}", m.at("old/y")).Replace(arg))
			}
			return m, args
		}
		t.Run("open: "+name, func(t *testing.T) {
			withBackendDeps(t, BackendDeps{Backend: backendtest.New()})
			withBootstrapDeps(t, BootstrapDeps{})
			m, args := stage(t)
			withFuncSeam(t, &openRawArgs, func() []string { return append([]string{"portal", "open"}, args...) })
			var opened []string
			withFuncSeam(t, &runOpenBurstFunc, func(_ *cobra.Command, _ []spawn.Surface, results []resolver.QueryResult, _ []string) error {
				for _, result := range results {
					opened = append(opened, result.(*resolver.PathResult).Path)
				}
				return nil
			})

			if err := runOpen(args...); err != nil {
				t.Fatalf("open: %v", err)
			}
			if want := []string{m.at("new/x"), m.at("new/y")}; !slices.Equal(opened, want) {
				t.Errorf("opened %q, want %q", opened, want)
			}
		})
		t.Run("start: "+name, func(t *testing.T) {
			w := newStartWorld(t)
			m, args := stage(t)
			openDeps.AliasLookup = &testAliasLookup{aliases: map[string]string{"x": m.at("old/x"), "y": m.at("old/y")}}
			openDeps.DirValidator = &testDirValidator{existing: map[string]bool{m.at("new/x"): true, m.at("new/y"): true}}

			lines, err := w.start(t, args...)

			if err != nil || len(lines) != 2 || lines[0][1] != m.at("new/x") || lines[1][1] != m.at("new/y") {
				t.Errorf("start = %q, %v; want a session in each", lines, err)
			}
		})
	}
}

// group is the group of the project at folder, or that folder is linked to.
func (m movable) group(t *testing.T, folder string) string {
	t.Helper()
	c, err := m.projects.Load()
	if err != nil {
		t.Fatal(err)
	}
	return project.NewIndex(c).Group(m.at(folder))
}

// linkedDocks has docks linked to harbour, a group of its own.
func (m movable) linkedDocks(t *testing.T) {
	t.Helper()
	m.mkdir(t, "docks")
	if _, err := m.projects.LinkFolder("harbour", m.at("docks"), "cli"); err != nil {
		t.Fatal(err)
	}
}

func (m movable) assertGroups(t *testing.T, want map[string]string) {
	t.Helper()
	followFolders(t.Context(), m.stateDir, m.projects)
	for folder, group := range want {
		if got := m.group(t, folder); got != group {
			t.Errorf("%s is in %q, want %q", folder, got, group)
		}
	}
}

func (m movable) assertAliases(t *testing.T, want string) {
	t.Helper()
	followFolders(t.Context(), m.stateDir, m.projects)
	if got, want := string(readFileBytes(t, m.aliases)), strings.NewReplacer("{", m.base+"/", "}", "").Replace(want); got != want {
		t.Errorf("aliases = %q, want %q", got, want)
	}
}

func pickerProjects(t *testing.T) followedProjects {
	t.Helper()
	store, err := loadFollowedProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func runAlias(args ...string) error {
	resetRootCmd()
	rootCmd.SetArgs(append([]string{"alias"}, args...))
	return rootCmd.Execute()
}

// namings are the ways a folder is named to be stored, each of which has api in harbour.
var namings = map[string]func(t *testing.T, m movable) error{
	"linked":         func(t *testing.T, m movable) error { _, err := runGroup(t, "link", "harbour", m.at("api")); return err },
	"put in a group": func(t *testing.T, m movable) error { _, err := runGroup(t, "add", "harbour", m.at("api")); return err },
	"linked by the card": func(t *testing.T, m movable) error {
		_, err := pickerProjects(t).MoveFolder(m.at("api"), "", "harbour", "tui")
		return err
	},
	"linked by the card in place of another": func(t *testing.T, m movable) error {
		_, err := pickerProjects(t).ReplaceFolder(m.at("docks"), m.at("api"), "", "harbour", "tui")
		return err
	},
}

// Another folder has taken the place of the one Portal last knew at the path, and it has
// yet to look: named now, the one there is meant.
func TestAFolderNamedIsTheOneThereNow(t *testing.T) {
	for name, store := range namings {
		t.Run(name, func(t *testing.T) {
			m := stageMovable(t)
			m.linkedDocks(t)
			m.replaced(t)
			if err := store(t, m); err != nil {
				t.Fatal(err)
			}
			m.assertGroups(t, map[string]string{"api": "harbour", "ferry": "quay"})
		})
	}
	t.Run("given an alias", func(t *testing.T) {
		m := stageMovable(t)
		m.replaced(t)
		if err := runAlias("set", "w", m.at("api")); err != nil {
			t.Fatal(err)
		}
		m.assertAliases(t, "a={ferry}\nw={api}\n")
	})
}

// With nothing at the path, the folder that was there is meant, wherever that has gone.
func TestAFolderNamedByThePathItLeftIsWhereItIsNow(t *testing.T) {
	m := stageMovable(t)
	m.mv(t, "api", "ferry")
	if err := runAlias("set", "w", m.at("api")); err != nil {
		t.Fatal(err)
	}
	m.assertAliases(t, "a={ferry}\nw={ferry}\n")

	for name, store := range map[string]func(t *testing.T, m movable) error{
		"put in a group":     namings["put in a group"],
		"linked by the card": namings["linked by the card"],
	} {
		t.Run(name, func(t *testing.T) {
			m := stageMovable(t)
			m.linkedDocks(t)
			if _, err := m.projects.ClearGroup(m.at("api"), "cli"); err != nil {
				t.Fatal(err)
			}
			m.mv(t, "api", "ferry")
			if err := store(t, m); err != nil {
				t.Fatal(err)
			}
			m.assertGroups(t, map[string]string{"ferry": "harbour"})
		})
	}

	t.Run("linked in place of one that has moved too", func(t *testing.T) {
		m := stageMovable(t)
		m.linkedDocks(t)
		m.mkdir(t, "docks/pier")
		m.mv(t, "docks", "piers")
		m.mv(t, "api", "ferry")
		if _, err := pickerProjects(t).ReplaceFolder(m.at("docks"), m.at("api"), "", "harbour", "tui"); err != nil {
			t.Fatal(err)
		}
		m.assertGroups(t, map[string]string{"piers/pier": ""})
		if c, err := m.projects.Load(); err != nil || !slices.Equal(c.Groups[0].Folders, []string{m.at("ferry")}) {
			t.Errorf("groups = %+v, %v; want harbour linked to ferry alone", c.Groups, err)
		}
	})
}

// What names a project or a link there is already, and not a folder, goes where its own
// folder has.
func TestWhatIsStoredAlreadyGoesWithItsFolder(t *testing.T) {
	for name, store := range map[string]func(store followedProjects, m movable) error{
		"a project put in a group": func(store followedProjects, m movable) error {
			_, err := store.SetExistingGroup(m.at("api"), "harbour", "tui")
			return err
		},
		"a linked folder moved to a group": func(store followedProjects, m movable) error {
			_, err := store.MoveFolder(m.at("api"), "work", "harbour", "tui")
			return err
		},
		"a linked folder put in place of another": func(store followedProjects, m movable) error {
			_, err := store.ReplaceFolder(m.at("docks"), m.at("api"), "work", "harbour", "tui")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := stageMovable(t)
			m.linkedDocks(t)
			if _, err := m.projects.ClearGroup(m.at("api"), "cli"); err != nil {
				t.Fatal(err)
			}
			if _, err := m.projects.LinkFolder("work", m.at("api"), "cli"); err != nil {
				t.Fatal(err)
			}
			m.replaced(t)
			if err := store(pickerProjects(t), m); err != nil {
				t.Fatal(err)
			}
			m.assertGroups(t, map[string]string{"api": "", "ferry": "harbour"})
		})
	}
}

func TestAFolderNamedIsStoredWhereNoneCanBeFollowed(t *testing.T) {
	stage := func(t *testing.T) movable {
		m := stageMovable(t)
		m.linkedDocks(t)
		if err := os.Remove(m.aliases); err != nil {
			t.Fatal(err)
		}
		m.mkdir(t, "web")
		m.mv(t, "docks", "piers")
		return m
	}
	t.Run("linked", func(t *testing.T) {
		m := stage(t)
		if err := os.Mkdir(m.aliases, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := runGroup(t, "link", "harbour", m.at("web")); err != nil {
			t.Fatal(err)
		}
		if got := m.group(t, "web"); got != "harbour" {
			t.Errorf("web is in %q, want harbour", got)
		}
	})
	t.Run("given an alias", func(t *testing.T) {
		m := stage(t)
		if err := os.WriteFile(os.Getenv("PORTAL_PROJECTS_FILE"), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := runAlias("set", "w", m.at("web")); err != nil {
			t.Fatal(err)
		}
		if got, want := string(readFileBytes(t, m.aliases)), "w="+m.at("web")+"\n"; got != want {
			t.Errorf("aliases = %q, want %q", got, want)
		}
	})
}

// The picker prunes as it opens.
func TestAPruneFollowsAProjectFirst(t *testing.T) {
	m := stageMovable(t)
	m.mv(t, "api", "ferry")
	store, err := loadFollowedProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if removed, err := store.CleanStale(); err != nil || len(removed) != 0 {
		t.Errorf("CleanStale = %+v, %v; want nothing removed", removed, err)
	}

	m.assertAt(t, "ferry")
}

func TestDoctorFollowsOnlyWhenItFixes(t *testing.T) {
	m := stageMovable(t)
	seedValidSessionsJSON(t, m.stateDir, 1)
	healthy := func(t *testing.T) *DoctorDeps {
		return withHealthyRuntime(t, &DoctorDeps{StateDir: m.stateDir, ProjectStore: m.projects})
	}
	m.mv(t, "api", "ferry")
	projects := os.Getenv("PORTAL_PROJECTS_FILE")
	before := readFileBytes(t, projects)

	out, _, err := runDoctorWith(t, healthy(t))
	if err != nil || !strings.Contains(out.String(), "✓ stale projects: no stale projects") {
		t.Errorf("doctor = %v, want a folder that has moved to be no fault:\n%s", err, out)
	}
	if after := readFileBytes(t, projects); !bytes.Equal(after, before) {
		t.Errorf("projects.json = %s, want doctor to change nothing", after)
	}

	out, _, err = runDoctorWith(t, healthy(t), "--fix")
	if err != nil || strings.Contains(out.String(), "Pruned stale project") {
		t.Errorf("doctor --fix = %v, want nothing pruned:\n%s", err, out)
	}
	m.assertAt(t, "ferry")
}
