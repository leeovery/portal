package session

import (
	"errors"
	"io/fs"
	"strings"

	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
)

// GroupingDir derives the directory a session with no recorded one groups
// under: the project its working directory is in, or that directory itself when
// git gives no answer, reduced to the project store's canonical key. ok is
// false when there is none to derive: an empty cwd, or one gone from disk.
func GroupingDir(cwd string, runner resolver.CommandRunner) (string, bool) {
	// An empty path would be read as Portal's own directory.
	if strings.TrimSpace(cwd) == "" {
		return "", false
	}
	dir, err := resolver.ResolveProject(cwd, runner)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false
	}
	if err != nil {
		dir = cwd
	}
	return project.CanonicalDirKey(dir), true
}
