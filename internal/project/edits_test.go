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
		"a group made": {
			func(c project.Catalog) project.Catalog { return c.GroupAdded(" Acme ") },
			func(s *project.Store) error { return s.AddGroup(" Acme ", "cli") },
		},
		"a group renamed, its projects and folders with it": {
			func(c project.Catalog) project.Catalog { return c.GroupRenamed("harbour", "quay") },
			func(s *project.Store) error { _, err := s.RenameGroup("harbour", "quay", "cli"); return err },
		},
		"a group renamed to another case of its name": {
			func(c project.Catalog) project.Catalog { return c.GroupRenamed("harbour", "Harbour") },
			func(s *project.Store) error { _, err := s.RenameGroup("harbour", "Harbour", "cli"); return err },
		},
		"a group deleted, its projects left": {
			func(c project.Catalog) project.Catalog { return c.GroupDeleted("Harbour") },
			func(s *project.Store) error { _, err := s.DeleteGroup("Harbour", "cli"); return err },
		},
		"a folder linked": {
			func(c project.Catalog) project.Catalog { return c.FolderMoved("/code/web/", "", "lumen", key) },
			func(s *project.Store) error { _, err := s.MoveFolder("/code/web/", "", "lumen", "cli"); return err },
		},
		"a folder moved from another group": {
			func(c project.Catalog) project.Catalog {
				return c.FolderMoved("/code/harbour", "harbour", "lumen", key)
			},
			func(s *project.Store) error {
				_, err := s.MoveFolder("/code/harbour", "harbour", "lumen", "cli")
				return err
			},
		},
		"a folder unlinked": {
			func(c project.Catalog) project.Catalog { return c.FolderMoved("/code/harbour", "harbour", "", key) },
			func(s *project.Store) error {
				_, err := s.MoveFolder("/code/harbour", "harbour", "", "cli")
				return err
			},
		},
		"a folder linked in place of another": {
			func(c project.Catalog) project.Catalog {
				return c.FolderReplaced("/code/harbour", "/code/web/", "", "harbour", key)
			},
			func(s *project.Store) error {
				_, err := s.ReplaceFolder("/code/harbour", "/code/web/", "", "harbour", "cli")
				return err
			},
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
	t.Run("one the store refuses changes nothing", func(t *testing.T) {
		store, _ := stageProjects(t, stored)
		was := mustLoad(t, store)
		for name, tt := range map[string]struct {
			shown project.Catalog
			store func() error
		}{
			"a group made under another's name":  {was.GroupAdded("LUMEN"), func() error { return store.AddGroup("LUMEN", "cli") }},
			"one made with no name":              {was.GroupAdded(" "), func() error { return store.AddGroup(" ", "cli") }},
			"one renamed as another is":          {was.GroupRenamed("harbour", "lumen"), func() error { _, err := store.RenameGroup("harbour", "lumen", "cli"); return err }},
			"one deleted that isn't there":       {was.GroupDeleted("quay"), func() error { _, err := store.DeleteGroup("quay", "cli"); return err }},
			"a folder linked to none there is":   {was.FolderMoved("/code/web", "", "quay", key), func() error { _, err := store.MoveFolder("/code/web", "", "quay", "cli"); return err }},
			"one linked elsewhere than was said": {was.FolderMoved("/code/harbour", "", "lumen", key), func() error { _, err := store.MoveFolder("/code/harbour", "", "lumen", "cli"); return err }},
			"one replaced that is another's now": {was.FolderReplaced("/code/harbour", "/code/web", "", "lumen", key), func() error {
				_, err := store.ReplaceFolder("/code/harbour", "/code/web", "", "lumen", "cli")
				return err
			}},
			"one unlinked from another's": {was.FolderMoved("/code/harbour", "lumen", "", key), func() error { _, err := store.MoveFolder("/code/harbour", "lumen", "", "cli"); return err }},
		} {
			if err := tt.store(); err == nil {
				t.Errorf("%s: the store took it", name)
			}
			if got := mustLoad(t, store); !reflect.DeepEqual(tt.shown, was) || !reflect.DeepEqual(got, was) {
				t.Errorf("%s: shown as\n%+v, stored as\n%+v, want\n%+v", name, tt.shown, got, was)
			}
		}
	})
	t.Run("one of a project there isn't changes nothing", func(t *testing.T) {
		store, _ := stageProjects(t, stored)
		was := mustLoad(t, store)
		if got := was.Renamed("/none", "x").Grouped("/none", "x", key).Removed("/none").GroupHidden("none", true); !reflect.DeepEqual(got, was) {
			t.Errorf("it is\n%+v, want\n%+v", got, was)
		}
	})
}
