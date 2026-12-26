package tui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// noGit answers for no repository, so a cwd's project is the cwd.
type noGit struct{}

func (noGit) Run(string, ...string) (string, error) { return "", errors.New("no git here") }

// A search counts what the picker would show opened on it, so the two find the
// same sessions by whatever text: a link to a project's folder, and a session
// only its cwd places, included.
func TestFinder_FindsWhatThePickerDoes(t *testing.T) {
	root := t.TempDir()
	boats := filepath.Join(root, "boats")
	gull := filepath.Join(root, "gull")
	link := filepath.Join(root, "link")
	for _, dir := range []string{boats, gull} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(boats, link); err != nil {
		t.Fatal(err)
	}
	sessions := []Session{
		{Name: "tide", Label: "Spring tide", Dir: link},
		{Name: "ebb", Project: boats, Dir: "/srv/worktree", Asleep: true},
		{Name: "nest", Cwd: gull},
		{Name: "docs", Dir: filepath.Join(root, "harbour-docs")},
		{Name: "quiet", NotAnswering: true},
	}
	catalog := project.Catalog{
		Projects: []project.Project{{Path: boats, Name: "harbour"}},
		Groups:   []project.Group{{Name: "Coast", Folders: []string{boats}, Hidden: true}},
	}

	m := listModel(t, prefs.ModeByState, 120, 40, sessions, catalog)
	// listModel drops what the model asked the disk, so it asks afresh.
	m.home, m.dirRunner, m.dirKey, m.dirsAsked = root, noGit{}, project.CanonicalDirKey, nil
	for cmd := m.findUnplaced(); cmd != nil; {
		next, more := m.Update(cmd())
		m, cmd = next.(Model), more
	}
	finder := Finder{Home: root, Catalog: catalog, DirRunner: noGit{}, Within: time.Minute}

	for term, want := range map[string][]string{
		"spring": {"tide"}, "EB": {"ebb"}, "~/link": {"tide"}, "worktree": {"ebb"},
		"harbour": {"docs", "ebb", "tide"}, "coast": {"ebb", "tide"}, "Coast/harb": {"ebb", "tide"},
		"gull": {"nest"}, " quiet ": {"quiet"}, "zzz": nil, "  ": nil,
	} {
		var found, shown []string
		for _, s := range finder.Find(t.Context(), term, sessions) {
			found = append(found, s.Name)
		}
		for _, row := range findIn(m.sessionList.all, term) {
			shown = append(shown, row.Session.Name)
		}
		slices.Sort(found)
		slices.Sort(shown)
		if !slices.Equal(found, want) || !slices.Equal(shown, want) {
			t.Errorf("%q finds %q, and %q in the picker, want %q", term, found, shown, want)
		}
	}
}

// slowGit answers no question until the test ends.
type slowGit struct{ ended <-chan struct{} }

func (g slowGit) Run(string, ...string) (string, error) {
	<-g.ended
	return "", errors.New("the test ended")
}

func TestFinder_WaitsNoLongerThanItIsGiven(t *testing.T) {
	sessions := []Session{{Name: "nest", Cwd: t.TempDir()}, {Name: "docs", Dir: "/srv/docs"}}
	finder := Finder{DirRunner: slowGit{t.Context().Done()}, Within: 20 * time.Millisecond}
	if got := finder.Find(t.Context(), "docs", sessions); len(got) != 1 || got[0].Name != "docs" {
		t.Errorf("it finds %+v, want docs, by what is known without the disk", got)
	}
}
