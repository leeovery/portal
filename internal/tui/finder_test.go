package tui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
		{Name: "quiet", Label: "Neap tide", Project: boats, NotAnswering: true},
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
		"spring": {"tide"}, "neap": {"quiet"}, "EB": {"ebb"}, "~/link": {"tide"}, "worktree": {"ebb"},
		"harbour": {"docs", "ebb", "quiet", "tide"}, "coast": {"ebb", "quiet", "tide"}, "Coast/harb": {"ebb", "quiet", "tide"},
		"gull": {"nest"}, " quiet ": {"quiet"}, "zzz": nil, "  ": nil,
	} {
		var shown []string
		found, settled := foundNames(t, finder, term, sessions)
		if !settled {
			t.Errorf("%q is left in doubt, though every folder answered", term)
		}
		for _, row := range (sought{text: strings.TrimSpace(term), whole: true}).find(m.sessionList.all) {
			shown = append(shown, row.Session.Name)
		}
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

// foundNames is the names of the sessions finder finds by term, in order.
func foundNames(t *testing.T, finder Finder, term string, sessions []Session) ([]string, bool) {
	t.Helper()
	found, settled := finder.Find(t.Context(), term, sessions)
	var names []string
	for _, s := range found {
		names = append(names, s.Name)
	}
	slices.Sort(names)
	return names, settled
}

// A folder on a disk that has gone away never answers. Each is asked on its own,
// so it costs the others nothing, and while one is still to answer the count is in
// doubt.
func TestFinder_WaitsNoLongerThanItIsGiven(t *testing.T) {
	const boats, link, away = "/srv/boats", "/srv/link", "/mnt/away"
	sessions := []Session{{Name: "tide", Dir: link}, {Name: "docs", Dir: "/srv/harbour-docs"}}
	catalog := project.Catalog{
		Projects: []project.Project{{Path: boats, Name: "harbour"}},
		Groups:   []project.Group{{Name: "Coast", Folders: []string{boats}}},
	}
	key := func(dir string) string {
		switch dir {
		case link:
			return boats
		case away:
			<-t.Context().Done()
		}
		return dir
	}
	for name, stuck := range map[string]Session{
		"a cwd git never answers of":    {Name: "nest", Cwd: t.TempDir()},
		"a folder that never answers":   {Name: "nest", Dir: away},
		"a project's that never does":   {Name: "nest", Project: away, Dir: "/srv/nest"},
		"with every folder answered of": {},
	} {
		t.Run(name, func(t *testing.T) {
			listed := sessions
			if stuck.Name != "" {
				listed = append(slices.Clone(sessions), stuck)
			}
			finder := Finder{Catalog: catalog, DirRunner: slowGit{t.Context().Done()}, DirKey: key, Within: 100 * time.Millisecond}
			for term, want := range map[string][]string{
				"docs": {"docs"}, "harbour": {"docs", "tide"}, "coast": {"tide"}, "srv/link": {"tide"},
			} {
				found, settled := foundNames(t, finder, term, listed)
				if !slices.Equal(found, want) || settled != (stuck.Name == "") {
					t.Errorf("%q finds %q, settled %v; want %q, and in doubt only while a folder is to answer", term, found, settled, want)
				}
			}
		})
	}
}
