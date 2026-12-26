package project

import (
	"os"
	"path/filepath"

	"github.com/leeovery/portal/internal/resolver"
)

// CanonicalDirKey reduces a directory path to the canonical lookup key: the
// path the disk spells it by, its symlinks resolved and, where the volume
// ignores case, its case the stored one. Every path compared against a stored
// Project.Path or a linked folder must be reduced this way or a session
// silently drops out of its group. A path that isn't there keeps the key it had
// while it was, as far as what is left of it says: the parts still there are
// reduced, and the rest is as given. It reads the disk, which a dead mount can
// hold without limit, so it is never called under projects.json.lock.
// resolver.NormalisePath is not used: it deliberately does not evaluate
// symlinks.
func CanonicalDirKey(path string) string {
	spelled := SpelledDirKey(path)
	if !filepath.IsAbs(spelled) {
		return spelled
	}
	return realPath(spelled, maxLinks)
}

// SpelledDirKey is path's key as far as its spelling alone tells, reading no
// disk, for a caller that can't wait for CanonicalDirKey: the same where path
// follows no symlink and is cased as the disk has it.
func SpelledDirKey(path string) string {
	expanded := resolver.ExpandTilde(path)
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return filepath.Clean(expanded)
	}
	return abs
}

// maxLinks bounds the symlinks followed to what isn't there, as the disk bounds
// its own.
const maxLinks = 40

var evalSymlinks = filepath.EvalSymlinks

// realPath is abs as the disk spells it, following a symlink to what has gone,
// which the disk itself won't resolve, up to links times.
func realPath(abs string, links int) string {
	if resolved, err := evalSymlinks(abs); err == nil {
		return filepath.Clean(asSpelledOnDisk(resolved))
	}
	parent := filepath.Dir(abs)
	if parent == abs {
		return abs
	}
	target, err := os.Readlink(abs)
	if err != nil || links == 0 {
		return filepath.Join(realPath(parent, links), filepath.Base(abs))
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(realPath(parent, links), target)
	}
	return realPath(filepath.Clean(target), links-1)
}

// OnePerFolder is projects with one kept for each folder, the first, however
// many spellings it is stored under.
func OnePerFolder(projects []Project) []Project {
	seen := map[string]bool{}
	var kept []Project
	for _, p := range projects {
		if key := CanonicalDirKey(p.Path); !seen[key] {
			seen[key] = true
			kept = append(kept, p)
		}
	}
	return kept
}

// sameFolder is key, a canonical path, and those of stored that are it by
// another spelling.
func sameFolder(key string, stored []string) map[string]bool {
	same := map[string]bool{key: true}
	for _, path := range stored {
		if CanonicalDirKey(path) == key {
			same[path] = true
		}
	}
	return same
}
