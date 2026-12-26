package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/leeovery/portal/internal/project"
)

// groupWorld is a projects.json of its own under a home holding
// ~/code/harbour/{api,web} and ~/code/lumen, all three saved projects.
func groupWorld(t *testing.T) (home string, store *project.Store) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	path := filepath.Join(t.TempDir(), "projects.json")
	t.Setenv("PORTAL_PROJECTS_FILE", path)
	store = project.NewStore(path)
	for _, dir := range []string{"lumen", "harbour/web", "harbour/api"} {
		saveProject(t, store, filepath.Join(home, "code", dir))
	}
	return home, store
}

func saveProject(t *testing.T, store *project.Store, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Upsert(dir, filepath.Base(dir), "cli"); err != nil {
		t.Fatal(err)
	}
}

func runGroup(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	resetRootCmd()
	rootCmd.SetOut(&out)
	rootCmd.SetArgs(append([]string{"group"}, args...))
	err := Execute()
	return out.String(), err
}

func mustGroup(t *testing.T, args ...string) string {
	t.Helper()
	out, err := runGroup(t, args...)
	if err != nil {
		t.Fatalf("group %q: %v", args, err)
	}
	return out
}

func TestGroup_SaysWhatChangedInOneLine(t *testing.T) {
	home, _ := groupWorld(t)
	code := filepath.Join(home, "code")
	t.Chdir(code)
	for _, step := range []struct{ args, want string }{
		{"link harbour harbour", "harbour is new, with 2 projects"},
		{"link HARBOUR ~/code/harbour/", "~/code/harbour is linked to harbour already"},
		{"link harbour .", "~/code is linked to harbour now, which has 3 projects"},
		{"link work ~/code", "work is new, with 1 project"},
		{"link harbour ~/code", "~/code is linked to harbour now, which has 3 projects"},
		{"unlink .", "~/code is linked to no group now; harbour has 2 projects"},
		{"add work lumen", "lumen is in work now, which has 1 project"},
		{"add work Lumen", "lumen is in work already"},
		{"add personal ~/code/harbour/api", "personal is new, with 1 project"},
		{"remove ./harbour/api", "api is in harbour now, by its folder"},
		{"remove lumen", "lumen is in no group now"},
		{"rename harbour Quay", "harbour is called Quay now"},
		{"rename quay Quay", "Quay is called that already"},
		{"delete Quay", "Quay is deleted, and its 2 projects stayed"},
		{"delete work", "work is deleted, and had no projects"},
	} {
		if got := mustGroup(t, strings.Fields(step.args)...); got != step.want+"\n" {
			t.Errorf("group %s said %q, want %q", step.args, got, step.want)
		}
	}
}

func TestGroup_RefusesWithoutChangingAnything(t *testing.T) {
	home, store := groupWorld(t)
	mustGroup(t, "link", "harbour", filepath.Join(home, "code/harbour"))
	mustGroup(t, "add", "work", "lumen")
	saveProject(t, store, filepath.Join(home, "old/lumen"))
	// An empty path read as this directory would find a project, and a link.
	t.Chdir(filepath.Join(home, "code/harbour"))
	before, err := os.ReadFile(os.Getenv("PORTAL_PROJECTS_FILE"))
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		args  []string
		want  string
		usage bool
	}{
		{args: []string{"link", "harbour", filepath.Join(home, "nowhere")}, want: "Directory not found"},
		{args: []string{"link", "two\tcolumns", home}, want: "group name refused", usage: true},
		{args: []string{"link", " ", home}, want: "<group> is empty", usage: true},
		{args: []string{"link", "oops", ""}, want: "<folder> is empty", usage: true},
		{args: []string{"unlink", ""}, want: "<folder> is empty", usage: true},
		{args: []string{"add", "oops", ""}, want: "<project> is empty", usage: true},
		{args: []string{"remove", ""}, want: "<project> is empty", usage: true},
		{args: []string{"unlink", home}, want: "is linked to no group"},
		{args: []string{"add", "work", "nobody"}, want: `no project is called "nobody"`},
		{args: []string{"add", "work", "lumen"}, want: "2 projects are called lumen: give the path of one, ~/"},
		{args: []string{"add", "a\nb", "api"}, want: "group name refused", usage: true},
		{args: []string{"remove", "api"}, want: "api has no group of its own"},
		{args: []string{"rename", "nobody", "x"}, want: `no group is called "nobody"`},
		{args: []string{"rename", "harbour", "WORK"}, want: "there is a group called work already"},
		{args: []string{"rename", "harbour", "a\nb"}, want: "group name refused", usage: true},
		{args: []string{"delete", "nobody"}, want: `no group is called "nobody"`},
		{args: []string{"link", "harbour"}, want: "accepts 2 arg(s)", usage: true},
	} {
		t.Run(fmt.Sprintf("%q", tt.args), func(t *testing.T) {
			out, err := runGroup(t, tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if _, usage := errors.AsType[*UsageError](err); usage != tt.usage {
				t.Errorf("a usage error %v, want %v", usage, tt.usage)
			}
			if strings.Contains(out, " is ") {
				t.Errorf("printed %q beside its error", out)
			}
		})
	}

	if after, err := os.ReadFile(os.Getenv("PORTAL_PROJECTS_FILE")); err != nil || !bytes.Equal(after, before) {
		t.Errorf("projects.json = %s, %v; want it untouched:\n%s", after, err, before)
	}
}

func TestGroup_TakesOneFolderSavedUnderTwoSpellingsAsOneProject(t *testing.T) {
	home, store := groupWorld(t)
	link := filepath.Join(home, "current")
	if err := os.Symlink(filepath.Join(home, "code/lumen"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Upsert(link, "lumen", "cli"); err != nil {
		t.Fatal(err)
	}
	for _, named := range []string{"lumen", link, "~/code/lumen"} {
		if said := mustGroup(t, "add", "work", named); !strings.HasSuffix(said, " 1 project\n") {
			t.Errorf("add by %s said %q, want one project counted", named, said)
		}
		if listed := mustGroup(t, "list"); strings.Count(listed, "\tlumen\t") != 1 {
			t.Errorf("list = %q, want lumen on one line", listed)
		}
		catalog, err := store.Load()
		if err != nil {
			t.Fatal(err)
		}
		if idx := project.NewIndex(catalog); idx.Group(link) != "work" || idx.Group(filepath.Join(home, "code/lumen")) != "work" {
			t.Errorf("add by %s left the folder's spellings in %q and %q", named, idx.Group(link), idx.Group(filepath.Join(home, "code/lumen")))
		}
		mustGroup(t, "remove", named)
		if _, err := runGroup(t, "remove", "lumen"); err == nil {
			t.Errorf("remove by %s left a spelling in the group", named)
		}
	}
}

// Scripts read the list, so its columns are fixed.
func TestGroupList_IsTabSeparatedWithNoHeader(t *testing.T) {
	home, store := groupWorld(t)
	code := filepath.Join(home, "code")
	mustGroup(t, "link", "harbour", filepath.Join(code, "harbour"))
	mustGroup(t, "add", "Work", "web")
	mustGroup(t, "add", "alpha", "lumen")
	mustGroup(t, "remove", "lumen")
	if err := store.Rename(filepath.Join(code, "harbour/web"), "two\tcolumns", "cli"); err != nil {
		t.Fatal(err)
	}

	got := strings.Split(strings.TrimSuffix(mustGroup(t, "list"), "\n"), "\n")

	groups := []string{"group\talpha", "group\tharbour", "folder\tharbour\t" + code + "/harbour", "group\tWork"}
	if len(got) != 7 || !slices.Equal(got[:4], groups) {
		t.Fatalf("list = %q, want 7 lines, first the groups by name, each with its folders", got)
	}
	projects := got[4:]
	slices.Sort(projects)
	if want := []string{
		"project\t\tlumen\t" + code + "/lumen",
		"project\tWork\ttwo columns\t" + code + "/harbour/web",
		"project\tharbour\tapi\t" + code + "/harbour/api",
	}; !slices.Equal(projects, want) {
		t.Errorf("projects = %q, want %q", projects, want)
	}
}

func TestTabbed_BlanksWhatWouldActOnATerminalOrBreakTheLine(t *testing.T) {
	const want = "a b c d\te\tf g h\n"
	if got := tabbed("a\tb\nc\rd", "e", "f\x1bg\u202eh"); got != want {
		t.Errorf("tabbed = %q, want %q", got, want)
	}
}

func TestGroupList_WithNothingSavedPrintsNothing(t *testing.T) {
	t.Setenv("PORTAL_PROJECTS_FILE", filepath.Join(t.TempDir(), "projects.json"))
	if got := mustGroup(t, "list"); got != "" {
		t.Errorf("list = %q, want nothing", got)
	}
}

func TestGroup_LeavesAFileItCannotReadAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	t.Setenv("PORTAL_PROJECTS_FILE", path)
	const broken = `{"projects":[},`
	if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"list"}, {"link", "harbour", t.TempDir()}, {"add", "work", "api"}, {"delete", "work"}} {
		if _, err := runGroup(t, args...); !errors.Is(err, project.ErrMalformed) {
			t.Errorf("group %q = %v, want ErrMalformed", args, err)
		}
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != broken {
		t.Errorf("projects.json = %q, %v; want it left alone", got, err)
	}
}

// Agents group as they go, beside the picker and the daemon.
func TestGroup_ManyWritersLoseNothing(t *testing.T) {
	home, store := groupWorld(t)
	const writers = 8
	var wg sync.WaitGroup
	for i := range writers {
		folder := filepath.Join(home, fmt.Sprint("team", i))
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			own := project.NewStore(os.Getenv("PORTAL_PROJECTS_FILE"))
			if _, err := own.LinkFolder(fmt.Sprint("team", i), folder, "cli"); err != nil {
				t.Errorf("link: %v", err)
			}
		})
		wg.Go(func() {
			if _, err := store.Upsert(filepath.Join(folder, "app"), "app", "tui"); err != nil {
				t.Errorf("upsert: %v", err)
			}
		})
	}
	wg.Wait()

	catalog, err := store.Load()
	if err != nil || len(catalog.Groups) != writers || len(catalog.Projects) != writers+3 {
		t.Errorf("%d groups and %d projects, %v; want %d and %d", len(catalog.Groups), len(catalog.Projects), err, writers, writers+3)
	}
}
