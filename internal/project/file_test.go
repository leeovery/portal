package project_test

import (
	"reflect"
	"testing"

	"github.com/leeovery/portal/internal/project"
)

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
