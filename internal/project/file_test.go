package project_test

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/project"
)

// tagged is a projects.json from before groups, its projects in no order and
// its tags as they could be left: in several cases, repeated, blank, unprintable
// and more than one to a project.
const tagged = `{"projects":[
	{"path":"/code/kiln","name":"kiln","last_used":"2026-02-01T00:00:00Z","tags":["Client","work"]},
	{"path":"/code/atelier","name":"atelier","last_used":"2026-03-01T00:00:00+02:00","tags":["  ","WORK","work"]},
	{"path":"/code/lumen","name":"lumen","last_used":"2026-01-01T00:00:00Z"},
	{"path":"/code/tessera","name":"tessera","last_used":"2026-01-01T00:00:00Z","tags":["side\tjobs","client"]},
	{"path":"/code/orchard","last_used":"2026-01-02T00:00:00Z","tags":null}
]}`

func groupNames(c project.Catalog) []string {
	var names []string
	for _, g := range c.Groups {
		names = append(names, g.Name)
	}
	return names
}

func ownGroups(c project.Catalog) map[string]string {
	own := map[string]string{}
	for _, p := range c.Projects {
		own[p.Path] = p.Group
	}
	return own
}

func TestLoad_ReadsTagsAsGroups(t *testing.T) {
	store, _ := stageProjects(t, tagged)

	c := mustLoad(t, store)

	if got, want := groupNames(c), []string{"Client", "side jobs", "work"}; !reflect.DeepEqual(got, want) {
		t.Errorf("groups = %q, want each tag once, whatever its case: %q", got, want)
	}
	want := map[string]string{
		"/code/kiln": "Client", "/code/atelier": "work", "/code/lumen": "", "/code/tessera": "side jobs", "/code/orchard": "",
	}
	if got := ownGroups(c); !reflect.DeepEqual(got, want) {
		t.Errorf("own groups = %v, want each project's first tag: %v", got, want)
	}
}

// Whatever writes the file first, what it doesn't touch reads as it did before.
func TestFirstWriteStoresWhatTheReadAnswered(t *testing.T) {
	untouched := func(c project.Catalog) project.Catalog {
		var kept []project.Project
		for _, p := range c.Projects {
			if p.Path != "/code/lumen" {
				p.LastUsed = p.LastUsed.UTC()
				kept = append(kept, p)
			}
		}
		c.Projects = kept
		return c
	}
	writes := map[string]func(*project.Store) error{
		"Upsert":   func(s *project.Store) error { _, err := s.Upsert("/code/lumen", "lumen", "internal"); return err },
		"Rename":   func(s *project.Store) error { return s.Rename("/code/lumen", "Lumen", "cli") },
		"Remove":   func(s *project.Store) error { return s.Remove("/code/lumen", "cli") },
		"SetGroup": func(s *project.Store) error { _, err := s.SetGroup("/code/lumen", "work", "cli"); return err },
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			store, path := stageProjects(t, tagged)
			before := mustLoad(t, store)

			if err := write(store); err != nil {
				t.Fatal(err)
			}

			if got, want := untouched(mustLoad(t, store)), untouched(before); !reflect.DeepEqual(got, want) {
				t.Errorf("after the write = %+v\nbefore it = %+v", got, want)
			}
			written, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(written), "tags") {
				t.Errorf("the file still speaks of tags: %s", written)
			}
		})
	}
}

func TestFirstWriteLogsTheTagsAProjectLeaves(t *testing.T) {
	store, _ := stageProjects(t, tagged)
	sink := logtest.Install(t)

	if err := store.Remove("/code/lumen", "cli"); err != nil {
		t.Fatal(err)
	}

	details := map[string]string{}
	for _, rec := range sink.Records().Matching("projects", "migrate").AtExactLevel(slog.LevelInfo) {
		detail := ""
		if rec.HasAttr("detail") {
			detail = rec.AttrString(t, "detail")
		}
		details[rec.AttrString(t, "path")+" in "+rec.AttrString(t, "value")] = detail
	}
	want := map[string]string{
		"/code/kiln in Client":       "its other tags are groups it isn't in: work",
		"/code/atelier in work":      "",
		"/code/tessera in side jobs": "its other tags are groups it isn't in: Client",
	}
	if !reflect.DeepEqual(details, want) {
		t.Errorf("migrate records = %v, want %v", details, want)
	}

	sink = logtest.Install(t)
	if err := store.Remove("/code/orchard", "cli"); err != nil {
		t.Fatal(err)
	}
	if again := sink.Records().Matching("projects", "migrate"); len(again) != 0 {
		t.Errorf("a second write logged the change again: %+v", again)
	}
}

func TestLoad_FoldsAPathListedTwice(t *testing.T) {
	store, _ := stageProjects(t, `{"projects":[
		{"path":"/code/api","name":"API","last_used":"2026-01-01T00:00:00Z"},
		{"path":"/code/api","name":"api","last_used":"2026-02-01T00:00:00Z","tags":["work"]}
	]}`)

	got := mustLoad(t, store).Projects

	want := []project.Project{{Path: "/code/api", Name: "API", LastUsed: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), Group: "work"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("projects = %+v, want one with what both held, %+v", got, want)
	}
}

const grouped = `{"version":2,
	"projects":{
		"/code/kiln":{"name":"kiln","last_used":"2026-02-01T00:00:00Z","group":"HARBOUR"},
		"/code/lumen":{"name":"lumen","last_used":"2026-03-01T00:00:00Z","group":"typed in"},
		"/code/atelier":{"name":"atelier","last_used":"2026-01-01T00:00:00Z"}
	},
	"groups":[
		{"name":"personal","folders":["/code"],"hidden":true},
		{"name":"harbour","folders":["/Volumes/away/harbour"]},
		{"name":"Harbour","folders":["/srv/harbour"]}
	]}`

func TestLoad_ReadsGroups(t *testing.T) {
	store, _ := stageProjects(t, grouped)

	c := mustLoad(t, store)

	wantGroups := []project.Group{
		{Name: "harbour", Folders: []string{"/Volumes/away/harbour", "/srv/harbour"}},
		{Name: "personal", Folders: []string{"/code"}, Hidden: true},
		{Name: "typed in"},
	}
	if !reflect.DeepEqual(c.Groups, wantGroups) {
		t.Errorf("groups = %+v, want %+v", c.Groups, wantGroups)
	}
	wantOwn := map[string]string{"/code/kiln": "harbour", "/code/lumen": "typed in", "/code/atelier": ""}
	if got := ownGroups(c); !reflect.DeepEqual(got, wantOwn) {
		t.Errorf("own groups = %v, want %v", got, wantOwn)
	}
}

func TestWritesKeepEveryGroup(t *testing.T) {
	store, _ := stageProjects(t, grouped)
	before := mustLoad(t, store).Groups

	if _, err := store.Upsert("/code/new", "new", "internal"); err != nil {
		t.Fatal(err)
	}

	if got := mustLoad(t, store).Groups; !reflect.DeepEqual(got, before) {
		t.Errorf("groups after a mint = %+v, want %+v", got, before)
	}
}

// A Portal from before groups decodes projects into a list. Were it able to
// read this file, its next mint or hourly clean would write it back without
// the groups.
func TestAnOlderPortalRefusesTheFileRatherThanLoseItsGroups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	store := project.NewStore(path)
	if err := store.Remove("/code/none", "cli"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var older struct {
		Projects []struct {
			Path string `json:"path"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(data, &older); err == nil {
		t.Errorf("an older Portal reads %s, even with no project in it", data)
	}
}
