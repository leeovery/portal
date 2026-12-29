package project

import (
	"errors"
	"io/fs"
	"strings"
)

// Look is where the folders projects.json holds are, as the disk says.
type Look struct {
	// Moves are those that are somewhere else now.
	Moves  Moves
	stored Catalog
	sights map[string]sight
}

// sight is what the disk says of one stored folder. One it gives no answer for has
// none, which changes nothing.
type sight struct {
	// key is its CanonicalDirKey.
	key string
	// here is the folder there, the zero one for none.
	here folderID
	// now is where the folder last seen there has moved to, empty where it hasn't,
	// and anyCase that its volume finds a name typed in any case.
	now     string
	anyCase bool
	// lost is that it has gone, and is nowhere to be found.
	lost bool
}

// Look asks the disk where each project's folder is, and each folder linked to a
// group. It changes nothing.
func (s *Store) Look() (Look, error) {
	c, err := s.Load()
	if err != nil {
		return Look{}, err
	}
	return c.look(), nil
}

// lookWith is Look with others looked at too, for a change to take before it takes the
// lock. A file that can't be read is the change's own to meet.
func (s *Store) lookWith(others ...string) Look {
	c, _ := s.Load()
	return c.look(others...)
}

func (c Catalog) look(others ...string) Look {
	sights := askEach(append(c.paths(), others...), func(path string) sight { return sightOf(path, c.seen[path]) })
	return Look{Moves: movesIn(sights), stored: c, sights: sights}
}

// sightOf is what the disk says of the folder stored at path, last being the one last
// seen there.
func sightOf(path string, last folderID) sight {
	s := sight{key: CanonicalDirKey(path)}
	here, err := folderAt(path)
	switch {
	case err == nil:
		s.here = here
		// The disk answers to its old name still, where only its case has changed.
		if spelled := inDiskCase(path, s.key); spelled != path {
			s.now = spelled
		}
	case errors.Is(err, fs.ErrNotExist) && awayUnder(volumesDir, s.key) == "":
		s.now, err = whereNow(last, s.key)
		s.lost = errors.Is(err, fs.ErrNotExist)
	}
	s.anyCase = s.now != "" && ignoresCase(s.now)
	return s
}

// inDiskCase is key, path's CanonicalDirKey, where only case tells the two apart, and
// path itself otherwise.
func inDiskCase(path, key string) string {
	if strings.EqualFold(path, key) {
		return key
	}
	return path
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

// newTo is where path is stored from now on, for one at or under a folder that has
// moved, and whether that is anywhere new.
func (l Look) newTo(path string) (string, bool) {
	to, moved := l.Moves.To(path, l.key)
	return to, moved && to != path
}

// lost reports whether the project at path has gone for good, with nothing to follow.
func (l Look) lost(path string) bool {
	_, moved := l.newTo(path)
	return l.sights[path].lost && !moved
}

// news reports whether projects.json has anything to learn from l.
func (l Look) news() bool {
	if len(l.Moves) > 0 {
		return true
	}
	for path, s := range l.sights {
		if s.here.known() && !s.here.is(l.stored.seen[path]) {
			return true
		}
	}
	return false
}
