package tui

import "github.com/leeovery/portal/internal/project"

// setProjects gives m projects in the groups set on them alone.
func (m *Model) setProjects(projects []project.Project) {
	m.setCatalog(project.Catalog{Projects: projects})
}
