package project_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/project"
	"golang.org/x/sys/unix"
)

// Each writer has a store of its own, so each takes the lock through a
// descriptor of its own, as another process would.
func TestWritersAtOnceLoseNothing(t *testing.T) {
	const writers = 40
	// More writers than a machine sees at once: the bound is not what's tested.
	project.SetLockTimeoutForTest(t, 2*time.Minute)
	path := filepath.Join(t.TempDir(), "projects.json")
	gone := filepath.Join(t.TempDir(), "gone")
	seed := project.NewStore(path)
	for i := range writers {
		if _, err := seed.Upsert(filepath.Join(gone, fmt.Sprint("stale-", i)), "stale", "internal"); err != nil {
			t.Fatal(err)
		}
	}
	live := t.TempDir()

	var wg sync.WaitGroup
	for i := range writers {
		dir := filepath.Join(live, fmt.Sprint("project-", i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			store := project.NewStore(path)
			if _, err := store.Upsert(dir, "p", "internal"); err != nil {
				t.Errorf("Upsert: %v", err)
			}
			if _, err := store.SetGroup(dir, fmt.Sprint("own-", i), "cli"); err != nil {
				t.Errorf("SetGroup: %v", err)
			}
		})
		wg.Go(func() {
			if _, err := project.NewStore(path).LinkFolder(fmt.Sprint("linked-", i), filepath.Join(gone, fmt.Sprint("folder-", i)), "cli"); err != nil {
				t.Errorf("LinkFolder: %v", err)
			}
		})
		wg.Go(func() {
			if _, err := project.NewStore(path).CleanStale(); err != nil {
				t.Errorf("CleanStale: %v", err)
			}
		})
	}
	wg.Wait()

	c := mustLoad(t, project.NewStore(path))
	own := ownGroups(c)
	links := map[string][]string{}
	for _, g := range c.Groups {
		links[g.Name] = g.Folders
	}
	for i := range writers {
		dir := filepath.Join(live, fmt.Sprint("project-", i))
		if got, want := own[dir], fmt.Sprint("own-", i); got != want {
			t.Errorf("%s's own group = %q, want %q", filepath.Base(dir), got, want)
		}
		want := []string{project.CanonicalDirKey(filepath.Join(gone, fmt.Sprint("folder-", i)))}
		if got := links[fmt.Sprint("linked-", i)]; !reflect.DeepEqual(got, want) {
			t.Errorf("linked-%d's folders = %q, want %q", i, got, want)
		}
	}
	if len(c.Projects) != writers {
		t.Errorf("%d projects, want the %d whose folders are there", len(c.Projects), writers)
	}
}

func holdProjectsLock(t *testing.T, path string) *os.File {
	t.Helper()
	f, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestAChangeWaitsForAnothers(t *testing.T) {
	store, path := stageProjects(t, clients)
	held := holdProjectsLock(t, path)

	done := make(chan error, 1)
	go func() {
		_, err := store.LinkFolder("ferry", "/work/ferry", "cli")
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("LinkFolder = %v while another held the lock", err)
	case <-time.After(50 * time.Millisecond):
	}
	// Written by the holder, so the change must read it, not what was there
	// when it was asked for.
	if err := os.WriteFile(path, []byte(`{"version":2,"projects":{},"groups":[{"name":"quay"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = held.Close()

	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, want := groupNames(mustLoad(t, store)), []string{"ferry", "quay"}; !reflect.DeepEqual(got, want) {
		t.Errorf("groups = %q, want %q", got, want)
	}
}

func TestAChangeGivesUpOnAStuckHolder(t *testing.T) {
	store, path := stageProjects(t, clients)
	project.SetLockTimeoutForTest(t, 20*time.Millisecond)
	holdProjectsLock(t, path)
	sink := logtest.Install(t)

	_, err := store.SetGroup("/work/ferry/app", "ferry", "cli")

	if want := "another Portal is changing projects.json; try again"; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
	if got, _ := os.ReadFile(path); string(got) != clients {
		t.Errorf("the file was written without the lock: %s", got)
	}
	if rec := sink.Records().Only(t, "the failure's record"); rec.AttrString(t, "op") != "set-group" || rec.HasAttr("error_class") {
		t.Errorf("record = %+v, want set-group's, naming no write phase", rec)
	}
}

func TestReadsTakeNoLockAndMakeNone(t *testing.T) {
	store, path := stageProjects(t, clients)
	if _, err := store.StaleEntries(); err != nil {
		t.Fatal(err)
	}
	mustLoad(t, store)
	if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
		t.Errorf("stat the lock file = %v, want none made by a read", err)
	}

	project.SetLockTimeoutForTest(t, 0)
	holdProjectsLock(t, path)
	if _, err := store.Load(); err != nil {
		t.Errorf("Load beside a writer = %v", err)
	}
}

func TestCleanStaleKeepsGroupsAndLinks(t *testing.T) {
	base := t.TempDir()
	away := filepath.Join(base, "away")
	store := project.NewStore(filepath.Join(base, "projects.json"))
	if _, err := store.Upsert(filepath.Join(away, "api"), "api", "internal"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetGroup(filepath.Join(away, "api"), "personal", "cli"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LinkFolder("harbour", away, "cli"); err != nil {
		t.Fatal(err)
	}
	before := mustLoad(t, store).Groups

	removed, err := store.CleanStale()

	if err != nil || len(removed) != 1 {
		t.Fatalf("CleanStale = %+v, %v; want the one project removed", removed, err)
	}
	if got := mustLoad(t, store).Groups; !reflect.DeepEqual(got, before) {
		t.Errorf("groups = %+v, want %+v", got, before)
	}
}

// The clean looks for each directory before it takes the lock, so a project
// made again and used meanwhile is no longer the one it found gone.
func TestCleanStaleKeepsAProjectUsedWhileItWaited(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "projects.json")
	dir := filepath.Join(base, "api")
	if _, err := project.NewStore(path).Upsert(dir, "api", "internal"); err != nil {
		t.Fatal(err)
	}
	held := holdProjectsLock(t, path)

	cleaned := make(chan []project.Project, 1)
	go func() {
		removed, err := project.NewStore(path).CleanStale()
		if err != nil {
			t.Errorf("CleanStale: %v", err)
		}
		cleaned <- removed
	}()
	time.Sleep(50 * time.Millisecond)
	used := `{"version":2,"projects":{` + fmt.Sprintf("%q", dir) + `:{"name":"api","last_used":"2030-01-01T00:00:00Z"}},"groups":[]}`
	if err := os.WriteFile(path, []byte(used), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = held.Close()

	if removed := <-cleaned; len(removed) != 0 {
		t.Errorf("CleanStale removed %+v, used since it looked", removed)
	}
	if got, _ := loadProjects(project.NewStore(path)); len(got) != 1 {
		t.Errorf("projects = %+v, want the one kept", got)
	}
}

// Unplugging a disk takes its folders away for now, and a project pruned
// meanwhile would lose the name and the group set on it.
func TestCleanStaleKeepsAProjectWhoseVolumeIsAway(t *testing.T) {
	const away = "/Volumes/portal-test-not-mounted/api"
	base := t.TempDir()
	gone, link := filepath.Join(base, "gone"), filepath.Join(base, "current")
	if err := os.Symlink(away, link); err != nil {
		t.Fatal(err)
	}
	store, _ := stageProjects(t, fmt.Sprintf(`{"version":2,"projects":{
		%q:{"name":"api","group":"work"},%q:{"name":"linked"},%q:{"name":"gone"}
	},"groups":[{"name":"work"}]}`, away, link, gone))

	removed, err := store.CleanStale()

	if err != nil || !slices.Equal(pathsOf(removed), []string{gone}) {
		t.Errorf("CleanStale removed %+v, %v; want the folder that has gone alone", removed, err)
	}
	left := mustLoad(t, store)
	if group := project.NewIndex(left).Group(away); len(left.Projects) != 2 || group != "work" {
		t.Errorf("projects = %+v, api's group %q; want both on the volume kept, with their group", left.Projects, group)
	}
}
