package project_test

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/project"
)

// The folders are in no real place, so each is its own canonical key.
const clients = `{"version":2,
	"projects":{
		"/work/harbour/api":{"name":"api","last_used":"2026-01-01T00:00:00Z"},
		"/work/harbour/web":{"name":"web","last_used":"2026-01-02T00:00:00Z","group":"personal"},
		"/work/ferry/app":{"name":"app","last_used":"2026-01-03T00:00:00Z"},
		"/home/user/notes":{"name":"notes","last_used":"2026-01-04T00:00:00Z","group":"personal"}
	},
	"groups":[
		{"name":"Harbour","folders":["/work/harbour"]},
		{"name":"personal"}
	]}`

func TestLinkFolder(t *testing.T) {
	tests := []struct {
		name, group, folder string
		want                project.GroupChange
		wantFolders         map[string][]string
	}{
		{
			"a new group is made, with the projects under the folder", "ferry", "/work/ferry",
			project.GroupChange{Group: "ferry", Made: true, Changed: true, Projects: 1},
			map[string][]string{"Harbour": {"/work/harbour"}, "personal": nil, "ferry": {"/work/ferry"}},
		},
		{
			"a name is trimmed, and any case finds the group", " HARBOUR ", "/work/ferry",
			project.GroupChange{Group: "Harbour", Changed: true, Projects: 2},
			map[string][]string{"Harbour": {"/work/harbour", "/work/ferry"}, "personal": nil},
		},
		{
			"a folder linked to another group moves", "ferry", "/work/harbour/",
			project.GroupChange{Group: "ferry", Made: true, Was: "Harbour", Changed: true, Projects: 1},
			map[string][]string{"Harbour": {}, "personal": nil, "ferry": {"/work/harbour"}},
		},
		{
			"a folder linked to it already changes nothing", "harbour", "/work/harbour",
			project.GroupChange{Group: "Harbour", Was: "Harbour", Projects: 1},
			map[string][]string{"Harbour": {"/work/harbour"}, "personal": nil},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, _ := stageProjects(t, clients)

			got, err := store.LinkFolder(tt.group, tt.folder, "cli")

			if err != nil || got != tt.want {
				t.Errorf("LinkFolder(%q, %q) = %+v, %v; want %+v", tt.group, tt.folder, got, err, tt.want)
			}
			folders := map[string][]string{}
			for _, g := range mustLoad(t, store).Groups {
				folders[g.Name] = g.Folders
			}
			for group, want := range tt.wantFolders {
				if !slices.Equal(folders[group], want) {
					t.Errorf("%s's folders = %q, want %q", group, folders[group], want)
				}
			}
			if len(folders) != len(tt.wantFolders) {
				t.Errorf("groups = %v, want %v", folders, tt.wantFolders)
			}
		})
	}
}

func TestLinkFolder_StoresTheRealFolder(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "harbour")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "current")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	store := project.NewStore(filepath.Join(base, "projects.json"))

	if _, err := store.LinkFolder("harbour", link, "cli"); err != nil {
		t.Fatal(err)
	}

	want := []project.Group{{Name: "harbour", Folders: []string{project.CanonicalDirKey(real)}}}
	if got := mustLoad(t, store).Groups; !reflect.DeepEqual(got, want) {
		t.Errorf("groups = %+v, want %+v", got, want)
	}
}

func TestUnlinkFolder(t *testing.T) {
	store, _ := stageProjects(t, clients)

	got, err := store.UnlinkFolder("/work/harbour", "cli")

	if want := (project.GroupChange{Group: "Harbour", Was: "Harbour", Changed: true}); err != nil || got != want {
		t.Errorf("UnlinkFolder = %+v, %v; want %+v", got, err, want)
	}
	c := mustLoad(t, store)
	if names := groupNames(c); !slices.Equal(names, []string{"Harbour", "personal"}) {
		t.Errorf("groups = %q, want the group kept", names)
	}
	if group := project.NewIndex(c).Group("/work/harbour/api"); group != "" {
		t.Errorf("a project under the folder is still in %q", group)
	}
}

func TestSetGroup(t *testing.T) {
	tests := []struct {
		name, path, group string
		want              project.GroupChange
	}{
		{"into a group there is", "/work/ferry/app", "harbour", project.GroupChange{Group: "Harbour", Changed: true, Projects: 2}},
		{"into a new one", "/work/ferry/app", "ferry", project.GroupChange{Group: "ferry", Made: true, Changed: true, Projects: 1}},
		{"from one to another", "/home/user/notes", "Harbour", project.GroupChange{Group: "Harbour", Was: "personal", Changed: true, Projects: 2}},
		{"into the one its folder gives it", "/work/harbour/api", "Harbour", project.GroupChange{Group: "Harbour", Changed: true, Projects: 1}},
		{"into its own already", "/home/user/notes", "Personal", project.GroupChange{Group: "personal", Was: "personal", Projects: 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, _ := stageProjects(t, clients)
			got, err := store.SetGroup(tt.path, tt.group, "cli")
			if err != nil || got != tt.want {
				t.Errorf("SetGroup(%q, %q) = %+v, %v; want %+v", tt.path, tt.group, got, err, tt.want)
			}
			if own := ownGroups(mustLoad(t, store))[tt.path]; own != tt.want.Group {
				t.Errorf("its own group = %q, want %q", own, tt.want.Group)
			}
		})
	}
}

func TestSetExistingGroupPutsTheProjectInIt(t *testing.T) {
	store, _ := stageProjects(t, clients)
	want := project.GroupChange{Group: "Harbour", Changed: true, Projects: 2}
	if got, err := store.SetExistingGroup("/work/ferry/app", "harbour", "tui"); err != nil || got != want {
		t.Errorf("SetExistingGroup = %+v, %v; want %+v", got, err, want)
	}
	if own := ownGroups(mustLoad(t, store))["/work/ferry/app"]; own != "Harbour" {
		t.Errorf("its own group = %q, want Harbour", own)
	}
}

func TestSetNewGroupMakesTheGroup(t *testing.T) {
	store, _ := stageProjects(t, clients)
	want := project.GroupChange{Group: "ferry", Made: true, Changed: true, Projects: 1}
	if got, err := store.SetNewGroup("/work/ferry/app", " ferry", "tui"); err != nil || got != want {
		t.Errorf("SetNewGroup = %+v, %v; want %+v", got, err, want)
	}
	if own := ownGroups(mustLoad(t, store))["/work/ferry/app"]; own != "ferry" {
		t.Errorf("its own group = %q, want ferry", own)
	}
}

func TestClearGroup(t *testing.T) {
	tests := []struct {
		name, path string
		want       project.GroupChange
	}{
		{"leaves the project in its folder's group", "/work/harbour/web", project.GroupChange{Group: "personal", Was: "personal", Now: "Harbour", Changed: true, Projects: 1}},
		{"or in none", "/home/user/notes", project.GroupChange{Group: "personal", Was: "personal", Changed: true, Projects: 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, _ := stageProjects(t, clients)
			got, err := store.ClearGroup(tt.path, "cli")
			if err != nil || got != tt.want {
				t.Errorf("ClearGroup(%q) = %+v, %v; want %+v", tt.path, got, err, tt.want)
			}
		})
	}
}

func TestRenameGroup(t *testing.T) {
	tests := []struct {
		name, group, to string
		want            project.GroupChange
	}{
		{"carries its projects", "personal", " home ", project.GroupChange{Group: "home", Was: "personal", Changed: true, Projects: 2}},
		{"carries its folders", "harbour", "quay", project.GroupChange{Group: "quay", Was: "Harbour", Changed: true, Projects: 1}},
		{"may change its case alone", "harbour", "harbour", project.GroupChange{Group: "harbour", Was: "Harbour", Changed: true, Projects: 1}},
		{"to its own name changes nothing", "Harbour", "Harbour", project.GroupChange{Group: "Harbour", Was: "Harbour", Projects: 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, _ := stageProjects(t, clients)
			got, err := store.RenameGroup(tt.group, tt.to, "cli")
			if err != nil || got != tt.want {
				t.Errorf("RenameGroup(%q, %q) = %+v, %v; want %+v", tt.group, tt.to, got, err, tt.want)
			}
			if names := groupNames(mustLoad(t, store)); len(names) != 2 || !slices.Contains(names, tt.want.Group) {
				t.Errorf("groups = %q, want two, one %q", names, tt.want.Group)
			}
		})
	}
}

func TestDeleteGroup(t *testing.T) {
	store, _ := stageProjects(t, clients)

	personal, err := store.DeleteGroup("PERSONAL", "cli")
	if want := (project.GroupChange{Group: "personal", Was: "personal", Changed: true, Projects: 2}); err != nil || personal != want {
		t.Errorf("DeleteGroup(PERSONAL) = %+v, %v; want %+v", personal, err, want)
	}
	if _, err := store.DeleteGroup("harbour", "cli"); err != nil {
		t.Fatal(err)
	}

	c := mustLoad(t, store)
	if len(c.Groups) != 0 {
		t.Errorf("groups = %+v, want none", c.Groups)
	}
	if len(c.Projects) != 4 {
		t.Errorf("projects = %+v, want all four kept", c.Projects)
	}
	idx := project.NewIndex(c)
	for _, p := range c.Projects {
		if group := idx.Group(p.Path); group != "" {
			t.Errorf("%s is still in %q", p.Path, group)
		}
	}
}

func TestGroupChangesRefused(t *testing.T) {
	tests := []struct {
		name string
		run  func(*project.Store) error
		is   error
		want string
	}{
		{"a name with a tab", func(s *project.Store) error { _, err := s.LinkFolder("a\tb", "/work", "cli"); return err }, project.ErrGroupName, project.ErrGroupName.Error()},
		{"a name with a newline", func(s *project.Store) error { _, err := s.SetGroup("/work/ferry/app", "a\nb", "cli"); return err }, project.ErrGroupName, project.ErrGroupName.Error()},
		{"a blank name", func(s *project.Store) error { _, err := s.RenameGroup("harbour", "  ", "cli"); return err }, project.ErrGroupName, project.ErrGroupName.Error()},
		{"renaming onto another group, in any case", func(s *project.Store) error { _, err := s.RenameGroup("harbour", "PERSONAL", "cli"); return err }, nil, "there is a group called personal already"},
		{"renaming a group there isn't", func(s *project.Store) error { _, err := s.RenameGroup("quay", "dock", "cli"); return err }, nil, `no group is called "quay"`},
		{"deleting a group there isn't", func(s *project.Store) error { _, err := s.DeleteGroup("quay", "cli"); return err }, nil, `no group is called "quay"`},
		{"making a group there is, in any case", func(s *project.Store) error { return s.AddGroup("harbour", "cli") }, nil, "there is a group called Harbour already"},
		{"making a group for a project of a name there is, in any case", func(s *project.Store) error {
			_, err := s.SetNewGroup("/work/ferry/app", "harbour", "tui")
			return err
		}, nil, "there is a group called Harbour already"},
		{"putting a project in a group that has gone, which it doesn't make again", func(s *project.Store) error {
			_, err := s.SetExistingGroup("/work/ferry/app", "quay", "tui")
			return err
		}, nil, "quay has gone already"},
		{"making a group with no name", func(s *project.Store) error { return s.AddGroup(" ", "cli") }, project.ErrGroupName, project.ErrGroupName.Error()},
		{"moving a folder linked elsewhere since", func(s *project.Store) error {
			_, err := s.MoveFolder("/work/harbour", "", "personal", "tui")
			return err
		}, nil, "/work/harbour is linked to Harbour now"},
		{"moving a folder unlinked since", func(s *project.Store) error {
			_, err := s.MoveFolder("/work", "Harbour", "personal", "tui")
			return err
		}, nil, "/work is linked to no group now"},
		{"moving a folder to a group there isn't, which it doesn't make", func(s *project.Store) error { _, err := s.MoveFolder("/work", "", "quay", "tui"); return err }, nil, `no group is called "quay"`},
		{"unlinking a folder no group has", func(s *project.Store) error { _, err := s.UnlinkFolder("/work", "cli"); return err }, nil, "/work is linked to no group: the folders linked are /work/harbour"},
		{"grouping a project there isn't", func(s *project.Store) error { _, err := s.SetGroup("/work/none", "quay", "cli"); return err }, project.ErrProjectNotFound, "project not found"},
		{"ungrouping a project there isn't", func(s *project.Store) error { _, err := s.ClearGroup("/work/none", "cli"); return err }, project.ErrProjectNotFound, "project not found"},
		{"ungrouping a project whose group is its folder's", func(s *project.Store) error { _, err := s.ClearGroup("/work/harbour/api", "cli"); return err }, project.ErrNoOwnGroup, "api has no group of its own"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, path := stageProjects(t, clients)
			sink := logtest.Install(t)

			err := tt.run(store)

			if err == nil || err.Error() != tt.want {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
			if tt.is != nil && !errors.Is(err, tt.is) {
				t.Errorf("err = %v, want it to match %v", err, tt.is)
			}
			if got, _ := os.ReadFile(path); string(got) != clients {
				t.Errorf("a refused change wrote the file: %s", got)
			}
			if recs := sink.Records(); len(recs) != 0 {
				t.Errorf("a refused change logged %+v", recs)
			}
		})
	}
}

func TestMoveFolder(t *testing.T) {
	for name, tt := range map[string]struct {
		folder, from, to string
		changed          bool
		folders          []string
		op, value        string
	}{
		"links one":                           {"/work/ferry/", "", "HARBOUR", true, []string{"/work/harbour", "/work/ferry"}, "link", "HARBOUR"},
		"unlinks one":                         {"/work/harbour", "harbour", "", true, nil, "unlink", "harbour"},
		"leaves one linked there already":     {"/work/harbour", "", "Harbour", false, []string{"/work/harbour"}, "", ""},
		"leaves one linked to none unlinking": {"/work/ferry", "Harbour", "", false, []string{"/work/harbour"}, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			store, _ := stageProjects(t, clients)
			sink := logtest.Install(t)
			changed, err := store.MoveFolder(tt.folder, tt.from, tt.to, "tui")
			if err != nil || changed != tt.changed {
				t.Errorf("MoveFolder(%q, %q, %q) = %v, %v; want %v", tt.folder, tt.from, tt.to, changed, err, tt.changed)
			}
			if got := mustLoad(t, store).Groups[0].Folders; !slices.Equal(got, tt.folders) {
				t.Errorf("Harbour's folders = %q, want %q", got, tt.folders)
			}
			if !tt.changed {
				if recs := sink.Records(); len(recs) != 0 {
					t.Errorf("a change of nothing logged %+v", recs)
				}
				return
			}
			rec := sink.Records().Only(t, "the change's record")
			if op, value := rec.AttrString(t, "op"), rec.AttrString(t, "value"); op != tt.op || value != tt.value {
				t.Errorf("record = op %q value %q, want %q of %q", op, value, tt.op, tt.value)
			}
		})
	}
}

func TestReplaceFolder(t *testing.T) {
	for name, tt := range map[string]struct {
		was, folder, from string
		changed           bool
		folders           []string
		refused           string
		op, detail        string
	}{
		"links one in place of the other": {"/work/harbour", "/work/ferry", "", true, []string{"/work/dock", "/work/ferry"}, "", "link", "in place of /work/harbour"},
		"one another group's until then":  {"/work/harbour", "/work/notes", "personal", true, []string{"/work/dock", "/work/notes"}, "", "link", "in place of /work/harbour, was personal"},
		"one linked there already":        {"/work/harbour", "/work/dock", "", true, []string{"/work/dock"}, "", "unlink", ""},
		"one for itself":                  {"/work/harbour", "/work/harbour/", "", false, []string{"/work/harbour", "/work/dock"}, "", "", ""},
		"one unlinked since":              {"/work/gone", "/work/ferry", "", true, []string{"/work/harbour", "/work/dock", "/work/ferry"}, "", "link", "in place of /work/gone"},
		"one another group's since":       {"/work/notes", "/work/ferry", "", false, []string{"/work/harbour", "/work/dock"}, "/work/notes is linked to personal now", "", ""},
		"by one another group's since":    {"/work/harbour", "/work/notes", "", false, []string{"/work/harbour", "/work/dock"}, "/work/notes is linked to personal now", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			store, _ := stageProjects(t, clients)
			for group, folder := range map[string]string{"Harbour": "/work/dock", "personal": "/work/notes"} {
				if _, err := store.LinkFolder(group, folder, "cli"); err != nil {
					t.Fatal(err)
				}
			}
			sink := logtest.Install(t)
			changed, err := store.ReplaceFolder(tt.was, tt.folder, tt.from, "Harbour", "tui")
			if said := fmt.Sprint(err); changed != tt.changed || tt.refused == "" && err != nil || tt.refused != "" && said != tt.refused {
				t.Errorf("ReplaceFolder = %v, %v; want %v, %q", changed, err, tt.changed, tt.refused)
			}
			if got := mustLoad(t, store).Groups[0].Folders; !slices.Equal(got, tt.folders) {
				t.Errorf("Harbour's folders = %q, want %q", got, tt.folders)
			}
			if !tt.changed {
				if recs := sink.Records(); len(recs) != 0 {
					t.Errorf("a change of nothing logged %+v", recs)
				}
				return
			}
			rec := sink.Records().Only(t, "the change's record")
			if rec.AttrString(t, "op") != tt.op || rec.AttrString(t, "value") != "Harbour" || tt.detail != "" && rec.AttrString(t, "detail") != tt.detail {
				t.Errorf("record = %+v, want %s of Harbour, %q", rec, tt.op, tt.detail)
			}
		})
	}
}

// GroupKey is SameGroup's, of every letter: a group has one key by whatever case it
// is spelled in, and no two groups share one.
func TestGroupKeyIsSameGroupsOwnFolding(t *testing.T) {
	keys := map[string]rune{}
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		key := project.GroupKey(string(r))
		if other, taken := keys[key]; taken && !project.SameGroup(string(other), string(r)) {
			t.Errorf("%q and %q are two groups' and have one key, %q", other, r, key)
		}
		keys[key] = r
		if folded := string(unicode.SimpleFold(r)); project.GroupKey(folded) != key {
			t.Errorf("%q and %q are one group's, of the keys %q and %q", r, folded, key, project.GroupKey(folded))
		}
	}
	if got := project.GroupKey("Harbour & Co"); got != "harbour & co" {
		t.Errorf("the key is %q, want it in small letters, as folds are kept", got)
	}
}

func TestGroupChangesAreLogged(t *testing.T) {
	store, _ := stageProjects(t, clients)
	sink := logtest.Install(t)

	if _, err := store.LinkFolder("ferry", "/work/harbour", "cli"); err != nil {
		t.Fatal(err)
	}

	rec := sink.Records().Only(t, "the change's record")
	logtest.AssertRecord(t, rec, logtest.RecordWant{Level: slog.LevelInfo, Msg: "link", Component: "projects", Op: "link", Via: "cli"})
	for attr, want := range map[string]string{"path": "/work/harbour", "value": "ferry", "detail": "was Harbour"} {
		if got := rec.AttrString(t, attr); got != want {
			t.Errorf("%s = %q, want %q", attr, got, want)
		}
	}
}
