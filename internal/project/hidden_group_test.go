package project_test

import (
	"maps"
	"testing"

	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/project"
)

const twoGroups = `{"version":2,"projects":{"/code/api":{"name":"api","group":"harbour"}},"groups":[{"name":"harbour","folders":["/code/harbour"]},{"name":"lumen","hidden":true}]}`

func hiddenGroups(t *testing.T, s *project.Store) map[string]bool {
	t.Helper()
	c, err := s.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	hidden := map[string]bool{}
	for _, g := range c.Groups {
		hidden[g.Name] = g.Hidden
	}
	return hidden
}

func TestHideGroup(t *testing.T) {
	store, _ := stageProjects(t, twoGroups)
	sink := logtest.Install(t)

	if err := store.HideGroup("Harbour", true, "tui"); err != nil {
		t.Fatalf("HideGroup: %v", err)
	}

	if got, want := hiddenGroups(t, store), (map[string]bool{"harbour": true, "lumen": true}); !maps.Equal(got, want) {
		t.Errorf("hidden = %v, want %v", got, want)
	}
	c, _ := store.Load()
	if got := project.NewIndex(c).Group("/code/api"); got != "harbour" {
		t.Errorf("api's group = %q, want it still harbour", got)
	}
	rec := sink.Records().Only(t, "log record")
	if op, value := rec.AttrString(t, "op"), rec.AttrString(t, "value"); op != "hide-group" || value != "harbour" {
		t.Errorf("record = op %q value %q, want hide-group of harbour", op, value)
	}
}

func TestHideGroupAlreadySoWritesNothing(t *testing.T) {
	store, _ := stageProjects(t, twoGroups)
	sink := logtest.Install(t)
	if err := store.HideGroup("lumen", true, "tui"); err != nil {
		t.Fatalf("HideGroup: %v", err)
	}
	if got := sink.Records(); len(got) != 0 {
		t.Errorf("logged %v, want nothing", got)
	}
}

func TestHideGroupRefusesOneThatHasGone(t *testing.T) {
	store, _ := stageProjects(t, twoGroups)
	if err := store.HideGroup("orchard", true, "tui"); err == nil {
		t.Error("HideGroup of a group there is none of gave no error")
	}
}

func TestShowEveryGroup(t *testing.T) {
	store, _ := stageProjects(t, twoGroups)
	if err := store.HideGroup("harbour", true, "tui"); err != nil {
		t.Fatalf("HideGroup: %v", err)
	}
	if err := store.ShowEveryGroup("tui"); err != nil {
		t.Fatalf("ShowEveryGroup: %v", err)
	}
	if got, want := hiddenGroups(t, store), (map[string]bool{"harbour": false, "lumen": false}); !maps.Equal(got, want) {
		t.Errorf("hidden = %v, want %v", got, want)
	}
}
