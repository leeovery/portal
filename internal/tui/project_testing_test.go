package tui

import "github.com/leeovery/portal/internal/project"

// noProjects is a project store with none in it.
type noProjects struct{}

func (noProjects) Load() (project.Catalog, error)         { return project.Catalog{}, nil }
func (noProjects) CleanStale() ([]project.Project, error) { return nil, nil }
func (noProjects) Remove(string, string) error            { return nil }

type stubAliasEditor struct{}

func (stubAliasEditor) Load() (map[string]string, error) { return map[string]string{}, nil }
func (stubAliasEditor) SetAndSave(_, _, _ string) error  { return nil }
func (stubAliasEditor) DeleteNaming(string, string, func(string) bool) (string, error) {
	return "", nil
}

// noGroupEdits is a project editor's half that nothing here asks for.
type noGroupEdits struct{}

func (noGroupEdits) SetExistingGroup(string, string, string) (project.GroupChange, error) {
	return project.GroupChange{}, nil
}
func (noGroupEdits) SetNewGroup(string, string, string) (project.GroupChange, error) {
	return project.GroupChange{}, nil
}
func (noGroupEdits) ClearGroup(string, string) (project.GroupChange, error) {
	return project.GroupChange{}, nil
}

type stubProjectEditor struct{ noGroupEdits }

func (stubProjectEditor) Rename(_, _, _ string) error { return nil }

type recordingCreator struct {
	dir     string
	command []string
}

func (c *recordingCreator) CreateFromDir(dir string, command []string) (string, error) {
	c.dir = dir
	c.command = command
	return "myapp-abc123", nil
}
