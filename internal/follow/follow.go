// Package follow has what Portal keeps of a folder go with it when it is renamed or
// moved: a project, its aliases, the sessions made in it, and a folder linked to a
// group.
package follow

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/leeovery/portal/internal/alias"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/sessionindex"
)

// via is the surface a follower's writes record.
const via = "internal"

// tries is how many looks one Follow takes at projects.json, each changed by another
// before what it found could be stored.
const tries = 3

// ErrRest is a Follow that has the projects and the sessions where their folders are, and
// something else yet to go with them, which the next sees to.
var ErrRest = errors.New("not everything has followed the folders that moved")

// Follower follows the folders of Projects. Every look at the disk it makes is bounded,
// and none is made under a lock.
type Follower struct {
	Projects *project.Store
	Aliases  *alias.Store
	// StateDir is the directory sessions.json is in.
	StateDir string
	// OffVolumes leaves the folders on a disk in /Volumes where they are.
	OffVolumes bool
}

// Follow looks for the folders that have moved, and has what is kept of each stored
// where it is now. The look is what the projects went by, for where anything else is,
// with nothing moved in it where none did. A doubt moves nothing, and what is cut short
// is finished by the next: ErrRest, where that is no session.
func (f Follower) Follow(ctx context.Context) (project.Look, error) {
	for range tries {
		look, err := f.follow(ctx)
		if !errors.Is(err, project.ErrChanged) {
			return look, err
		}
	}
	return project.Look{}, project.ErrChanged
}

func (f Follower) follow(ctx context.Context) (project.Look, error) {
	look, err := f.look()
	if err != nil {
		return project.Look{}, err
	}
	todo, err := f.errands(look)
	if err != nil {
		return project.Look{}, err
	}
	if ctx.Err() != nil {
		return project.Look{}, context.Cause(ctx)
	}
	left := todo.encode()
	if err := f.Projects.Follow(look, left, via); err != nil {
		return project.Look{}, err
	}
	sessions, rest := f.sessions(todo), f.aliases(todo)
	if sessions == nil && rest == nil {
		rest = f.Projects.Settle(left)
	}
	if rest != nil {
		rest = fmt.Errorf("%w: %w", ErrRest, rest)
	}
	return look, cmp.Or(sessions, look.Unsure(), rest)
}

func (f Follower) look() (project.Look, error) {
	if f.OffVolumes {
		return f.Projects.LookOffVolumes()
	}
	return f.Projects.Look()
}

func (f Follower) sessions(todo errands) error {
	if len(todo.Sessions) == 0 {
		return nil
	}
	_, err := sessionindex.Update(f.StateDir, via, func(idx *sessionindex.Index) error {
		idx.Relocate(todo.session)
		return nil
	})
	return err
}

func (f Follower) aliases(todo errands) error {
	if len(todo.Aliases) == 0 {
		return nil
	}
	return f.Aliases.Relocate(func(a alias.Alias) string { return todo.alias(a.Name, a.Path) }, via)
}
