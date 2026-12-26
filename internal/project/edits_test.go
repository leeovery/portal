package project_test

import (
	"reflect"
	"testing"

	"github.com/leeovery/portal/internal/project"
)

// What is shown of a change before it is stored is what the store then makes of it.
func TestAChangeShownIsWhatIsStored(t *testing.T) {
	const stored = `{"version":2,"projects":{"/code/api":{"name":"api","group":"harbour"},"/code/web":{"name":"web"}},"groups":[{"name":"harbour","folders":["/code/harbour"]},{"name":"lumen","hidden":true}]}`
	key := project.SpelledDirKey
	for name, tt := range map[string]struct {
		show  func(project.Catalog) project.Catalog
		store func(*project.Store) error
	}{
		"a rename": {
			func(c project.Catalog) project.Catalog { return c.Renamed("/code/api", "apis") },
			func(s *project.Store) error { return s.Rename("/code/api", "apis", "cli") },
		},
		"a group set, in another case": {
			func(c project.Catalog) project.Catalog { return c.Grouped("/code/web", "Lumen", key) },
			func(s *project.Store) error { _, err := s.SetGroup("/code/web", "Lumen", "cli"); return err },
		},
		"a new group set": {
			func(c project.Catalog) project.Catalog { return c.Grouped("/code/web", "acme", key) },
			func(s *project.Store) error { _, err := s.SetGroup("/code/web", "acme", "cli"); return err },
		},
		"a group cleared": {
			func(c project.Catalog) project.Catalog { return c.Grouped("/code/api", "", key) },
			func(s *project.Store) error { _, err := s.ClearGroup("/code/api", "cli"); return err },
		},
		"a project removed": {
			func(c project.Catalog) project.Catalog { return c.Removed("/code/api") },
			func(s *project.Store) error { return s.Remove("/code/api", "cli") },
		},
		"a group hidden": {
			func(c project.Catalog) project.Catalog { return c.GroupHidden("Harbour", true) },
			func(s *project.Store) error { return s.HideGroup("Harbour", true, "cli") },
		},
		"every group shown": {
			func(c project.Catalog) project.Catalog { return c.EveryGroupShown() },
			func(s *project.Store) error { return s.ShowEveryGroup("cli") },
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, _ := stageProjects(t, stored)
			was := mustLoad(t, store)
			shown := tt.show(was)
			if !reflect.DeepEqual(was, mustLoad(t, store)) {
				t.Error("showing it changed the catalog it is shown over")
			}
			if again := tt.show(shown); !reflect.DeepEqual(again, shown) {
				t.Errorf("made twice it is\n%+v, want\n%+v", again, shown)
			}
			if err := tt.store(store); err != nil {
				t.Fatal(err)
			}
			if got := mustLoad(t, store); !reflect.DeepEqual(shown, got) || reflect.DeepEqual(was, got) {
				t.Errorf("shown as\n%+v, stored as\n%+v", shown, got)
			}
		})
	}
	t.Run("one of a project there isn't changes nothing", func(t *testing.T) {
		store, _ := stageProjects(t, stored)
		was := mustLoad(t, store)
		if got := was.Renamed("/none", "x").Grouped("/none", "x", key).Removed("/none").GroupHidden("none", true); !reflect.DeepEqual(got, was) {
			t.Errorf("it is\n%+v, want\n%+v", got, was)
		}
	})
}
