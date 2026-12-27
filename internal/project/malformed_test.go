package project_test

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/project"
)

// trailingComma is a projects.json one keystroke from valid.
const trailingComma = `{"version":2,"projects":{"/code/portal":{"name":"Portal","last_used":"2026-01-22T10:30:00Z"},}}`

// unversioned is a projects.json that says no version.
const unversioned = `{"projects":[{"path":"/code/portal","name":"Portal"}]}`

// anotherVersions is a projects.json of a version this Portal doesn't read.
const anotherVersions = `{"version":3,"projects":{"/code/portal":{"name":"Portal"}},"clients":["Harbour"]}`

func stageProjects(t *testing.T, content string) (*project.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "projects.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("stage projects.json: %v", err)
	}
	return project.NewStore(path), path
}

func TestMutationsRefuseAFileThatDoesNotParse(t *testing.T) {
	cases := []struct {
		name string
		op   string
		run  func(s *project.Store) error
	}{
		{"Upsert", "set", func(s *project.Store) error { _, err := s.Upsert("/code/new", "new", "internal"); return err }},
		{"Rename", "modify", func(s *project.Store) error { return s.Rename("/code/portal", "Other", "cli") }},
		{"Remove", "rm", func(s *project.Store) error { return s.Remove("/code/portal", "cli") }},
		{"LinkFolder", "link", func(s *project.Store) error { _, err := s.LinkFolder("harbour", "/code", "cli"); return err }},
		{"UnlinkFolder", "unlink", func(s *project.Store) error { _, err := s.UnlinkFolder("/code", "cli"); return err }},
		{"SetGroup", "set-group", func(s *project.Store) error { _, err := s.SetGroup("/code/portal", "harbour", "cli"); return err }},
		{"SetExistingGroup", "set-group", func(s *project.Store) error {
			_, err := s.SetExistingGroup("/code/portal", "harbour", "tui")
			return err
		}},
		{"SetNewGroup", "set-group", func(s *project.Store) error {
			_, err := s.SetNewGroup("/code/portal", "harbour", "tui")
			return err
		}},
		{"ClearGroup", "clear-group", func(s *project.Store) error { _, err := s.ClearGroup("/code/portal", "cli"); return err }},
		{"MoveFolder", "link", func(s *project.Store) error { _, err := s.MoveFolder("/code", "", "work", "cli"); return err }},
		{"ReplaceFolder", "link", func(s *project.Store) error {
			_, err := s.ReplaceFolder("/code", "/srv", "", "work", "cli")
			return err
		}},
		{"AddGroup", "add-group", func(s *project.Store) error { return s.AddGroup("harbour", "tui") }},
		{"RenameGroup", "rename-group", func(s *project.Store) error { _, err := s.RenameGroup("work", "harbour", "cli"); return err }},
		{"HideGroup", "hide-group", func(s *project.Store) error { return s.HideGroup("work", true, "tui") }},
		{"ShowEveryGroup", "show-group", func(s *project.Store) error { return s.ShowEveryGroup("tui") }},
		{"DeleteGroup", "rm-group", func(s *project.Store) error { _, err := s.DeleteGroup("work", "cli"); return err }},
	}
	for _, content := range []string{trailingComma, "", `["not", "an", "object"]`, unversioned, anotherVersions, `{"version":2,"projects":[]}`} {
		for _, tc := range cases {
			t.Run(tc.name+" over "+content, func(t *testing.T) {
				store, path := stageProjects(t, content)
				sink := logtest.Install(t)

				if err := tc.run(store); !errors.Is(err, project.ErrMalformed) {
					t.Errorf("err = %v, want ErrMalformed", err)
				}
				got, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("read back: %v", err)
				}
				if string(got) != content {
					t.Errorf("file = %q, want it untouched, %q", got, content)
				}
				rec := sink.Records().Only(t, "log record")
				if rec.Level != slog.LevelWarn || rec.AttrString(t, "op") != tc.op {
					t.Errorf("record = %+v, want a WARN of op %q", rec, tc.op)
				}
			})
		}
	}
}

func TestCleanStaleRefusesAFileThatDoesNotParse(t *testing.T) {
	store, path := stageProjects(t, trailingComma)
	if _, err := store.CleanStale(); !errors.Is(err, project.ErrMalformed) {
		t.Errorf("err = %v, want ErrMalformed", err)
	}
	if got, _ := os.ReadFile(path); string(got) != trailingComma {
		t.Errorf("file = %q, want it untouched", got)
	}
}

func TestReadsReportAFileThatDoesNotParse(t *testing.T) {
	store, _ := stageProjects(t, trailingComma)
	if _, err := store.Load(); !errors.Is(err, project.ErrMalformed) {
		t.Errorf("Load err = %v, want ErrMalformed", err)
	}
	if _, err := store.StaleEntries(); !errors.Is(err, project.ErrMalformed) {
		t.Errorf("StaleEntries err = %v, want ErrMalformed", err)
	}
}

func TestUpsertNamesTheProject(t *testing.T) {
	const stored = `{"version":2,"projects":{"/code/portal":{"name":"Portal","last_used":"2026-01-22T10:30:00Z"}}}`

	t.Run("a new project goes by the name given", func(t *testing.T) {
		store, _ := stageProjects(t, stored)
		if name, err := store.Upsert("/code/api", "api", "internal"); name != "api" || err != nil {
			t.Errorf("Upsert = %q, %v, want api", name, err)
		}
	})

	t.Run("a project stored with no name takes the one given", func(t *testing.T) {
		store, _ := stageProjects(t, `{"version":2,"projects":{"/code/portal":{}}}`)
		if name, err := store.Upsert("/code/portal", "portal", "internal"); name != "portal" || err != nil {
			t.Errorf("Upsert = %q, %v, want portal", name, err)
		}
	})

	t.Run("a file it can't read leaves the name given", func(t *testing.T) {
		store, _ := stageProjects(t, trailingComma)
		if name, err := store.Upsert("/code/portal", "portal", "internal"); name != "portal" || err == nil {
			t.Errorf("Upsert = %q, %v, want portal and an error", name, err)
		}
	})

	t.Run("a write that fails still says the stored name", func(t *testing.T) {
		store, path := stageProjects(t, stored)
		closeDir(t, path)
		if name, err := store.Upsert("/code/portal", "portal", "internal"); name != "Portal" || !errors.Is(err, fs.ErrPermission) {
			t.Errorf("Upsert = %q, %v, want Portal and a permission error", name, err)
		}
	})

	t.Run("a lock it can't take still says the stored name", func(t *testing.T) {
		store, path := stageProjects(t, stored)
		if err := os.Mkdir(path+".lock", 0o700); err != nil {
			t.Fatal(err)
		}
		if name, err := store.Upsert("/code/portal", "portal", "internal"); name != "Portal" || err == nil {
			t.Errorf("Upsert = %q, %v, want Portal and an error", name, err)
		}
	})
}

func TestLoad_SaysWhyItRefusesAVersion(t *testing.T) {
	for content, want := range map[string]string{
		unversioned:                   "it has no version, and this Portal reads version 2",
		anotherVersions:               "it is version 3, and this Portal reads version 2",
		`{"version":1,"projects":{}}`: "it is version 1, and this Portal reads version 2",
	} {
		store, _ := stageProjects(t, content)
		if _, err := store.Load(); !errors.Is(err, project.ErrMalformed) || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("Load of %s = %v, want ErrMalformed ending %q", content, err, want)
		}
	}
}
