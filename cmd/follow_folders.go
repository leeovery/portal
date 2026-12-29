package cmd

import (
	"context"
	"time"

	"github.com/leeovery/portal/internal/alias"
	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/follow"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/state"
)

var projectsLogger = log.For("projects")

// followFolders has what Portal keeps of the folders that have moved follow them: what
// projects holds, the aliases, and the sessions saved in the state directory dir. What
// can't be done now is logged, and done by the next. The look is Follow's.
func followFolders(ctx context.Context, dir string, projects *project.Store) project.Look {
	folders, err := tryFollow(ctx, follow.Follower{Projects: projects, StateDir: dir})
	warnUnfollowed(ctx, err)
	return folders
}

func tryFollow(ctx context.Context, f follow.Follower) (project.Look, error) {
	aliases, err := aliasFilePath()
	if err != nil {
		return project.Look{}, err
	}
	f.Aliases = alias.NewStore(aliases)
	return f.Follow(ctx)
}

// warnUnfollowed logs err, why the folders weren't followed, where there is one. A
// store logs a write of its own that fails, and one cut short as Portal ends says
// nothing of the folders.
func warnUnfollowed(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil && !fileutil.IsWriteFailure(err) {
		projectsLogger.Warn("move", "op", "move", "error", err, "via", "internal")
	}
}

// followFoldersIn is followFolders for a restorer over the state directory dir, nil,
// for none, where projects.json can't be located.
func followFoldersIn(dir string) func(ctx context.Context) {
	projects, err := loadProjectStore()
	if err != nil {
		return nil
	}
	return func(ctx context.Context) { followFolders(ctx, dir, projects) }
}

// movedTo is where the folder that was at a path is now, once what Portal keeps has
// followed it there, and whether it has moved.
func movedTo(ctx context.Context) func(path string) (string, bool) {
	return func(path string) (string, bool) {
		dir, err := state.Dir()
		if err != nil {
			return "", false
		}
		projects, err := loadProjectStore()
		if err != nil {
			return "", false
		}
		folders := followFolders(ctx, dir, projects)
		key, err := folders.Keys([]string{path})
		if err != nil {
			return "", false
		}
		return folders.To(path, key)
	}
}

// followEvery is how far apart the daemon looks for folders that have moved.
const followEvery = time.Minute

// followingFolders is followFolders time and again, every followEvery, until its
// context is done, but for the folders on a disk in /Volumes: asked each minute, a
// share's would never sleep. A reason it fails for that is the last one's is logged no
// more: a file nobody mends stays so for days.
func followingFolders(dir string, projects *project.Store) func(ctx context.Context) {
	if projects == nil {
		return nil
	}
	return func(ctx context.Context) {
		tick := time.NewTicker(followEvery)
		defer tick.Stop()
		last := ""
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			_, err := tryFollow(ctx, follow.Follower{Projects: projects, StateDir: dir, OffVolumes: true})
			if why := reasonOf(err); why != last {
				warnUnfollowed(ctx, err)
				last = why
			}
		}
	}
}

func reasonOf(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// followedProjects is projects.json for the picker and for what starts sessions. The
// folders that have moved are followed before one is taken for a new project's, or for
// one that has gone.
type followedProjects struct {
	*project.Store
	follow func()
}

func loadFollowedProjects(ctx context.Context) (followedProjects, error) {
	store, err := loadProjectStore()
	if err != nil {
		return followedProjects{}, err
	}
	return followedProjects{Store: store, follow: func() {
		if dir, err := state.Dir(); err == nil {
			followFolders(ctx, dir, store)
		}
	}}, nil
}

// Upsert is the store's. A file that can't be read is its own to meet.
func (p followedProjects) Upsert(path, name, via string) (string, error) {
	if known, err := p.Knows(path); err == nil && !known {
		p.follow()
	}
	return p.Store.Upsert(path, name, via)
}

func (p followedProjects) CleanStale() ([]project.Project, error) {
	p.follow()
	return p.Store.CleanStale()
}
