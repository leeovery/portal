package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/alias"
	"github.com/leeovery/portal/internal/backend/zmx"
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

// tryFollow is Follow, but in a state directory that belongs to another zmx directory,
// where every write is refused: a bootstrap follows before it has made that check.
func tryFollow(ctx context.Context, f follow.Follower) (project.Look, error) {
	if err := zmxDirOwner(f.StateDir, zmx.DirFor(os.Environ())).Check(); err != nil {
		return project.Look{}, err
	}
	aliases, err := aliasFilePath()
	if err != nil {
		return project.Look{}, err
	}
	f.Aliases = alias.NewStore(aliases)
	return f.Follow(ctx)
}

// warnUnfollowed logs err, why the folders weren't followed, where there is one. One cut
// short as Portal ends says nothing of the folders.
func warnUnfollowed(ctx context.Context, err error) {
	if err == nil || ctx.Err() != nil {
		return
	}
	attrs := []any{"op", "move", "error", err, "via", "internal"}
	if fileutil.IsWriteFailure(err) {
		attrs = append(attrs, "error_class", fileutil.ClassifyWriteError(err))
	}
	projectsLogger.Warn("move", attrs...)
}

// followFoldersIn is followFolders for a restorer over the state directory dir, and why a
// folder that isn't there may have moved, unseen or with the sessions saved yet to follow.
// It is nil, for none, where projects.json can't be located.
func followFoldersIn(dir string) func(ctx context.Context) (doubt func(folder string) error) {
	projects, err := loadProjectStore()
	if err != nil {
		return nil
	}
	return func(ctx context.Context) func(string) error {
		folders, err := tryFollow(ctx, follow.Follower{Projects: projects, StateDir: dir})
		warnUnfollowed(ctx, err)
		if err != nil && !errors.Is(err, follow.ErrRest) {
			return func(string) error { return err }
		}
		return folders.Doubt
	}
}

// movedTo is where the folder that was at a path is now, once what Portal keeps has
// followed it there, and whether it has moved. A folder is only once found to have, so
// each look goes on answering for the paths asked of after it.
func movedTo(ctx context.Context) func(path string) (string, bool) {
	var looks []project.Look
	return func(path string) (string, bool) {
		for _, folders := range looks {
			if now := folders.Now(path); now != path {
				return now, true
			}
		}
		projects, err := loadFollowedProjects(ctx)
		if err != nil {
			return "", false
		}
		folders := projects.follow()
		looks = append(looks, folders)
		now := folders.Now(path)
		return now, now != path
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

// reasonOf is err in words that are the same each time it happens: a write that fails
// names a temporary file, which is another every time.
func reasonOf(err error) string {
	if err == nil {
		return ""
	}
	words := strings.Fields(err.Error())
	return strings.Join(slices.DeleteFunc(words, func(word string) bool {
		return fileutil.IsAtomicTemp(filepath.Base(strings.TrimSuffix(word, ":")))
	}), " ")
}

// followedProjects is projects.json for what changes it at somebody's word. The folders
// that have moved are followed before one they name is stored, else it would go with
// whatever was last known at that path, and before a project is taken for a new one, or
// for one that has gone. What is stored already, as a link or a project picked in a list
// is, needs none of that: it goes where its folder does.
type followedProjects struct {
	*project.Store
	// follow is where the folders are, as followFolders found, nowhere new where it couldn't.
	follow func() project.Look
}

func loadFollowedProjects(ctx context.Context) (followedProjects, error) {
	store, err := loadProjectStore()
	if err != nil {
		return followedProjects{}, err
	}
	return followedProjects{Store: store, follow: func() project.Look {
		dir, err := state.Dir()
		if err != nil {
			return project.Look{}
		}
		return followFolders(ctx, dir, store)
	}}, nil
}

// meant is the folder somebody means by path, the folders followed.
func (p followedProjects) meant(path string) string { return p.follow().Meant(path) }

// Upsert is the store's. A file that can't be read is its own to meet.
func (p followedProjects) Upsert(path, name, via string) (string, error) {
	if known, err := p.Knows(path); err == nil && !known {
		p.follow()
	}
	return p.Store.Upsert(path, name, via)
}

func (p followedProjects) LinkFolder(group, folder, via string) (project.GroupChange, error) {
	return p.Store.LinkFolder(group, p.meant(folder), via)
}

// MoveFolder is the store's, for a folder linked to from already or, with none, one to
// link.
func (p followedProjects) MoveFolder(folder, from, to, via string) (bool, error) {
	if from == "" {
		folder = p.meant(folder)
	}
	return p.Store.MoveFolder(folder, from, to, via)
}

// ReplaceFolder is the store's, folder being as MoveFolder has it. was is linked already,
// so it may have gone elsewhere as the folders were followed.
func (p followedProjects) ReplaceFolder(was, folder, from, group, via string) (bool, error) {
	if from == "" {
		folders := p.follow()
		was, folder = folders.Now(was), folders.Meant(folder)
	}
	return p.Store.ReplaceFolder(was, folder, from, group, via)
}

func (p followedProjects) CleanStale() ([]project.Project, error) {
	p.follow()
	return p.Store.CleanStale()
}
