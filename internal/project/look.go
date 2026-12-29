package project

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/portal/internal/resolver"
)

// ErrUnsure is a disk that hasn't said where a folder is, which what has moved turns
// on. Nothing is followed on a guess: the next look asks again.
var ErrUnsure = errors.New("a disk hasn't said where a folder is")

// Look is where the folders projects.json holds are, as the disk says.
type Look struct {
	stored Catalog
	sights map[string]sight
	moves  moves
	unsure bool
}

// sight is what the disk says of the folder stored at one path.
type sight struct {
	// key is the path's CanonicalDirKey.
	key  string
	fate fate
	// here is the folder there, the zero one for none, or for one brought there from
	// another path Portal knows it by.
	here folderID
	// now is where a moved folder is, and anyCase that its volume finds a name typed in
	// any case.
	now     string
	anyCase bool
}

// fate is what became of the folder stored at a path.
type fate int

const (
	// unsure is a disk that says too little to tell.
	unsure fate = iota
	// stays is there still, or another made in its place.
	stays
	moved
	// gone is nowhere to be found, and replaced is that with one brought to its place.
	gone
	replaced
)

// Look asks the disk where each project's folder is, and each folder linked to a
// group. It changes nothing.
func (s *Store) Look() (Look, error) {
	return s.lookAt(func(string) bool { return true })
}

// LookOffVolumes is Look leaving out the folders on a disk in /Volumes, which one that
// looks time and again would never let sleep.
func (s *Store) LookOffVolumes() (Look, error) {
	return s.lookAt(func(path string) bool { return VolumeSpelled(path) == "" })
}

func (s *Store) lookAt(wanted func(path string) bool) (Look, error) {
	c, err := s.Load()
	if err != nil {
		return Look{}, err
	}
	return c.look(slices.DeleteFunc(c.paths(), func(path string) bool { return !wanted(path) })), nil
}

// lookWith is Look with others looked at too, for a change to take before it takes the
// lock. A file that can't be read is the change's own to meet.
func (s *Store) lookWith(others ...string) Look {
	c, _ := s.Load()
	return c.look(append(c.paths(), others...))
}

func (c Catalog) look(paths []string) Look {
	l := Look{stored: c, sights: askEach(paths, c.sightOf)}
	l.moves = movesIn(l.sights)
	l.unsure = slices.ContainsFunc(c.paths(), func(path string) bool {
		return l.sights[path].fate == unsure && l.moves.touch(l.key(path))
	})
	if l.unsure {
		l.moves = nil
	}
	return l
}

// sightOf is what the disk says of the folder c stores at path.
func (c Catalog) sightOf(path string) sight {
	s := sight{key: CanonicalDirKey(path)}
	last := c.seen[path]
	here, err := folderAt(path)
	there := err == nil || errors.Is(err, errNoFolder)
	switch {
	case there && (here.is(last) || !c.brought(s.key)):
		s.fate, s.here = stays, here
		// The disk answers to its old name still, where only its case has changed.
		if spelled := inDiskCase(path, s.key); spelled != path {
			s.fate, s.now = moved, spelled
		}
	case there:
		s.fate, s.now = trace(last, s.key, replaced)
	case errors.Is(err, fs.ErrNotExist) && awayUnder(volumesDir, s.key) == "":
		s.fate, s.now = trace(last, s.key, gone)
	}
	s.anyCase = s.fate == moved && ignoresCase(s.now)
	return s
}

// trace is what became of the folder last seen at key, which isn't there now, and
// where it is if it moved. One that is nowhere is nowhere's fate.
func trace(last folderID, key string, nowhere fate) (fate, string) {
	now, err := whereNow(last, key)
	switch {
	case err == nil:
		return moved, now
	case errors.Is(err, fs.ErrNotExist):
		return nowhere, ""
	}
	return unsure, ""
}

// brought reports whether what is at key, a CanonicalDirKey, came there in a folder c
// knows by another path, one that no longer leads to it. What was at key until then has
// moved as well, where a folder made in its place would be the one it is stored for.
func (c Catalog) brought(key string) bool {
	for dir := key; ; dir = filepath.Dir(dir) {
		here, _ := folderAt(dir)
		for path, last := range c.seen {
			if !here.is(last) {
				continue
			}
			if there, err := folderAt(path); err != nil || !there.is(here) {
				return true
			}
		}
		if dir == filepath.Dir(dir) {
			return false
		}
	}
}

// inDiskCase is key, path's CanonicalDirKey, where only case tells the two apart, and
// path itself otherwise.
func inDiskCase(path, key string) string {
	if strings.EqualFold(path, key) {
		return key
	}
	return path
}

// Keys is Keys of paths, but ErrUnsure where the disk didn't answer for one that may be
// in a folder that has moved. One on a volume in /Volumes that none of those was on
// can't be, and isn't asked about.
func (l Look) Keys(paths []string) (func(path string) string, error) {
	paths = slices.DeleteFunc(slices.Clone(paths), func(path string) bool {
		volume := VolumeSpelled(path)
		return volume != "" && !slices.ContainsFunc(l.moves, func(m move) bool { return m.to != "" && VolumeSpelled(m.from) == volume })
	})
	keys := askEach(paths, CanonicalDirKey)
	for _, path := range paths {
		if _, answered := keys[path]; !answered {
			return nil, ErrUnsure
		}
	}
	return keyedBy(keys), nil
}

// key is path's CanonicalDirKey, as Keys has it.
func (l Look) key(path string) string {
	if s, seen := l.sights[path]; seen {
		return s.key
	}
	return SpelledDirKey(path)
}

// folder is the folder at key, a CanonicalDirKey of something looked at.
func (l Look) folder(key string) folderID {
	for _, s := range l.sights {
		if s.key == key {
			return s.here
		}
	}
	return folderID{}
}

// To is where path is now, for one at or under a folder that has moved, and whether it
// is. key is asked for path's CanonicalDirKey, and nothing is read of the disk besides.
func (l Look) To(path string, key func(path string) string) (string, bool) {
	if len(l.moves) == 0 || !filepath.IsAbs(resolver.ExpandTilde(path)) {
		return "", false
	}
	return l.moves.to(key(path))
}

// Now is where what was at path is, path itself where that is in no folder that has
// moved, or the disk doesn't say.
func (l Look) Now(path string) string {
	if !l.Moved() {
		return path
	}
	key, err := l.Keys([]string{path})
	if err != nil {
		return path
	}
	if to, moved := l.To(path, key); moved {
		return to
	}
	return path
}

// Meant is the folder somebody means by path once the folders have been followed: what
// is there now or, with nothing there, what was, wherever that has moved to.
func (l Look) Meant(path string) string {
	now := l.Now(path)
	if now == path {
		return path
	}
	gone := askEach([]string{path}, func(path string) bool { _, err := os.Stat(path); return errors.Is(err, fs.ErrNotExist) })
	if gone[path] {
		return now
	}
	return path
}

// newTo is where path is stored from now on, for one at or under a folder that has
// moved, and whether that is anywhere new.
func (l Look) newTo(path string) (string, bool) {
	to, moved := l.To(path, l.key)
	return to, moved && to != path
}

// Moved reports whether anything stored has moved.
func (l Look) Moved() bool {
	return slices.ContainsFunc(l.stored.paths(), func(path string) bool {
		_, moved := l.newTo(path)
		return moved
	})
}

// Unsure is ErrUnsure where the disk didn't say of a folder that what has moved turns
// on, and l has nothing move for it.
func (l Look) Unsure() error {
	if l.unsure {
		return ErrUnsure
	}
	return nil
}

// Doubt is ErrUnsure where the disk hasn't said what became of the folder at path, or of
// one above it: with nothing there, it may only have moved.
func (l Look) Doubt(path string) error {
	at, answered := askEach([]string{path}, CanonicalDirKey)[path]
	if !answered {
		return ErrUnsure
	}
	for _, stored := range l.stored.paths() {
		if _, under := (move{from: l.key(stored)}).holds(at); under && l.sights[stored].fate == unsure {
			return ErrUnsure
		}
	}
	return nil
}

// Left is what an earlier Follow left to be done, as it was given it.
func (l Look) Left() json.RawMessage { return l.stored.left }

// lost reports whether the project at path has gone for good, with nothing to follow.
func (l Look) lost(path string) bool {
	_, moved := l.newTo(path)
	return l.sights[path].fate == gone && !moved && !l.unsure
}

// learnt reports whether l saw a folder projects.json has yet to know.
func (l Look) learnt() bool {
	return slices.ContainsFunc(l.stored.paths(), func(path string) bool {
		here := l.sights[path].here
		return here.known() && !here.is(l.stored.seen[path])
	})
}
