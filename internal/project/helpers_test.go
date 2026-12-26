package project_test

import (
	"testing"

	"github.com/leeovery/portal/internal/project"
)

func loadProjects(store *project.Store) ([]project.Project, error) {
	c, err := store.Load()
	return c.Projects, err
}

func mustLoad(t *testing.T, store *project.Store) project.Catalog {
	t.Helper()
	c, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return c
}
