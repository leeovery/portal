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
// can't be done now is logged, and done by the next.
func followFolders(ctx context.Context, dir string, projects *project.Store) {
	warnUnfollowed(ctx, tryFollow(ctx, dir, projects))
}

func tryFollow(ctx context.Context, dir string, projects *project.Store) error {
	aliases, err := aliasFilePath()
	if err != nil {
		return err
	}
	return follow.Follower{Projects: projects, Aliases: alias.NewStore(aliases), StateDir: dir}.Follow(ctx)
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

// followEvery is how far apart the daemon looks for folders that have moved.
const followEvery = time.Minute

// followingFolders is followFolders time and again, every followEvery, until its
// context is done. A reason it fails for that is the last one's is logged no more: a
// file nobody mends stays so for days.
func followingFolders(dir string, projects *project.Store) func(ctx context.Context) {
	if projects == nil {
		return nil
	}
	return func(ctx context.Context) {
		tick := time.NewTicker(followEvery)
		defer tick.Stop()
		last := ""
		for {
			err := tryFollow(ctx, dir, projects)
			if why := reasonOf(err); why != last {
				warnUnfollowed(ctx, err)
				last = why
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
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
	if held, err := p.Holds(path); err == nil && !held {
		p.follow()
	}
	return p.Store.Upsert(path, name, via)
}

func (p followedProjects) CleanStale() ([]project.Project, error) {
	p.follow()
	return p.Store.CleanStale()
}
