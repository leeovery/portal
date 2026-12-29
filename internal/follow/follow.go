// Package follow has what Portal keeps of a folder go with it when it is renamed or
// moved: a project, its aliases, the sessions made in it, and a folder linked to a
// group.
package follow

import (
	"context"
	"slices"

	"github.com/leeovery/portal/internal/alias"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/sessionindex"
)

// via is the surface a follower's writes record.
const via = "internal"

// Follower follows the folders of Projects. Every look at the disk it makes is bounded,
// and none is made under a lock.
type Follower struct {
	Projects *project.Store
	Aliases  *alias.Store
	// StateDir is the directory sessions.json is in.
	StateDir string
}

// Follow looks for the folders that have moved, and has what is kept of each stored
// where it is now. projects.json, which says where each was, is written last, so one cut
// short anywhere is done again by the next, and what was done already is left as it is.
func (f Follower) Follow(ctx context.Context) error {
	look, err := f.Projects.Look()
	if err != nil {
		return err
	}
	for _, step := range []func(project.Look) error{f.sessions, f.aliases, f.projects} {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if err := step(look); err != nil {
			return err
		}
	}
	return nil
}

func (f Follower) sessions(look project.Look) error {
	if len(look.Moves) == 0 {
		return nil
	}
	idx, err := sessionindex.Read(f.StateDir)
	if err != nil {
		return err
	}
	var dirs []string
	for _, e := range idx.Entries() {
		dirs = append(dirs, e.Dir, e.Project, e.Cwd)
	}
	key := project.Keys(dirs)
	now := func(dir string) (string, bool) { return look.Moves.To(dir, key) }
	if !slices.ContainsFunc(dirs, func(dir string) bool { _, moved := now(dir); return moved }) {
		return nil
	}
	_, err = sessionindex.Update(f.StateDir, via, func(idx *sessionindex.Index) error {
		idx.Relocate(now)
		return nil
	})
	return err
}

// home is an alias's own word for the home directory.
const home = "~"

func (f Follower) aliases(look project.Look) error {
	if len(look.Moves) == 0 {
		return nil
	}
	kept, err := f.Aliases.Load()
	if err != nil {
		return err
	}
	paths := []string{home}
	for _, path := range kept {
		paths = append(paths, path)
	}
	key := project.Keys(paths)
	return f.Aliases.Relocate(func(path string) (string, bool) {
		to, moved := look.Moves.To(path, key)
		if resolver.ExpandTilde(path) != path {
			to = resolver.AbbreviateHome(key(home), to)
		}
		return to, moved
	}, via)
}

func (f Follower) projects(look project.Look) error { return f.Projects.Follow(look, via) }
