package project

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// moves are what became of the folders stored, but for those nowhere to be found, the
// deepest first, so what is in two of them goes with the nearer.
type moves []move

// move is a folder that was at from and is at to now, each a CanonicalDirKey, or that
// is at from still, with no to.
type move struct {
	from, to string
	anyCase  bool
}

func movesIn(sights map[string]sight) moves {
	var in moves
	for _, s := range sights {
		if s.fate == stays || s.fate == moved {
			in = append(in, move{from: s.key, to: s.now, anyCase: s.anyCase})
		}
	}
	slices.SortFunc(in, func(a, b move) int {
		return cmp.Or(cmp.Compare(strings.Count(b.from, "/"), strings.Count(a.from, "/")), cmp.Compare(a.from, b.from), cmp.Compare(b.to, a.to))
	})
	return in
}

// to is where what is at key, a CanonicalDirKey, is now, and whether that is in a folder
// that has moved. Every path goes by where each folder was before any of them moved, so
// two that changed places, or one gone where another was, are each found.
func (m moves) to(key string) (string, bool) {
	for _, one := range m {
		if rest, under := one.holds(key); under {
			return filepath.Join(one.to, rest), one.to != ""
		}
	}
	return "", false
}

// touch reports whether any folder moved from or to key, or one it is in.
func (m moves) touch(key string) bool {
	return slices.ContainsFunc(m, func(one move) bool {
		_, from := one.holds(key)
		_, to := move{from: one.to, anyCase: one.anyCase}.holds(key)
		return one.to != "" && (from || to)
	})
}

// holds is what of path, a CanonicalDirKey, is under the folder that moved, empty for
// the folder itself, and whether it is under it.
func (m move) holds(path string) (rest string, under bool) {
	names, from := strings.Split(path, "/"), strings.Split(m.from, "/")
	if len(names) < len(from) || !slices.EqualFunc(names[:len(from)], from, m.sameName) {
		return "", false
	}
	return strings.Join(names[len(from):], "/"), true
}

// sameName reports whether two names are one on the volume of the folder that moved,
// whose old path the disk can't be asked to spell.
func (m move) sameName(a, b string) bool {
	return a == b || m.anyCase && strings.EqualFold(a, b)
}

// ErrChanged is a projects.json that isn't as a look found it, by the time that was to
// be followed.
var ErrChanged = errors.New("projects.json has changed since its folders were looked for")

// Follow stores each project and each linked folder that look found moved where it is
// now, and which folder it saw at each of the others, so that one can be followed too.
// left is what else is to go with them, by its caller's account: it is kept until
// Settle is told that it is done, so that whatever is cut short is finished later, by
// the moves as they were then. A file that changed since the look is ErrChanged, with
// nothing followed. It writes nothing where look found nothing new, and leaves a write
// that fails for its caller to log: the daemon tries again each minute.
func (s *Store) Follow(look Look, left json.RawMessage, via string) error {
	if !look.Moved() && !look.learnt() && bytes.Equal(left, look.Left()) {
		return nil
	}
	var made []change
	_, _, err := s.update(func(c *Catalog) (bool, error) {
		if !c.asLookedAt(look.stored) {
			return false, ErrChanged
		}
		made = c.follow(look)
		c.left = left
		return true, nil
	})
	if err != nil {
		return err
	}
	for _, m := range made {
		m.tell(via, nil)
	}
	return nil
}

// Settle forgets left, what a Follow left to be done, now that it is, but not what
// another has left since.
func (s *Store) Settle(left json.RawMessage) error {
	if len(left) == 0 {
		return nil
	}
	_, _, err := s.update(func(c *Catalog) (bool, error) {
		if !bytes.Equal(c.left, left) {
			return false, nil
		}
		c.left = nil
		return true, nil
	})
	return err
}

// asLookedAt reports whether c has what a look at was went by: the same folders last seen
// at the same paths, and the same left to be done.
func (c *Catalog) asLookedAt(was Catalog) bool {
	return maps.EqualFunc(c.seen, was.seen, folderID.is) && bytes.Equal(c.left, was.left)
}

// saw keeps folder as the last one seen at path. None seen now changes nothing.
func (c *Catalog) saw(path string, folder folderID) {
	if !folder.known() {
		return
	}
	if c.seen == nil {
		c.seen = map[string]folderID{}
	}
	c.seen[path] = folder
}

// follow moves what c holds with look's folders, and returns each change it made.
func (c *Catalog) follow(look Look) []change {
	before := NewIndexBy(*c, look.key)
	c.followSeen(look)
	made := c.followLinks(look)
	return append(made, c.followProjects(look, before)...)
}

// followSeen has each folder last seen at a path that moved the last one seen where
// that is now, and each other the one look saw there.
func (c *Catalog) followSeen(look Look) {
	was, going := c.seen, map[string]string{}
	c.seen = nil
	for _, path := range c.paths() {
		if to, moved := look.newTo(path); moved {
			going[path] = to
			continue
		}
		c.saw(path, was[path])
		c.saw(path, look.sights[path].here)
	}
	for path, to := range going {
		c.saw(to, was[path])
	}
}

// followLinks keeps each linked folder that has moved linked, where it is now. One
// that is where another linked folder is already leaves that its own group.
func (c *Catalog) followLinks(look Look) []change {
	linked := map[string]bool{}
	for _, folder := range c.folders() {
		if _, moved := look.newTo(folder); !moved {
			linked[look.key(folder)] = true
		}
	}
	var made []change
	for i, g := range c.Groups {
		var kept []string
		for _, folder := range g.Folders {
			to, moved := look.newTo(folder)
			switch {
			case !moved:
				kept = append(kept, folder)
			case linked[to]:
				made = append(made, change{op: "unlink", path: folder, attrs: []any{"value", g.Name}})
			default:
				linked[to] = true
				kept = append(kept, to)
				made = append(made, change{op: "move", path: to, attrs: []any{"value", g.Name, "detail", "was " + folder}})
			}
		}
		c.Groups[i].Folders = kept
	}
	return made
}

// followProjects has each project that has moved stored where it is now, by the name
// of its folder there unless it was given one, before being its groups until then. One
// whose folder is a project already is made one with it, in the group that was in,
// however it came by it.
func (c *Catalog) followProjects(look Look, before Index) []change {
	folders := NewIndexBy(Catalog{Groups: c.Groups}, look.key)
	var kept, moving []Project
	for _, p := range c.Projects {
		if _, moved := look.newTo(p.Path); moved {
			moving = append(moving, p)
		} else {
			kept = append(kept, p)
		}
	}
	stayed := len(kept)
	var made []change
	for _, was := range moving {
		to, _ := look.newTo(was.Path)
		p := was.at(to)
		if p.Group == "" && folders.FolderGroup(to) == "" {
			p.Group = before.FolderGroup(was.Path)
		}
		if i := slices.IndexFunc(kept, func(k Project) bool { return look.key(k.Path) == to }); i >= 0 {
			if place := before.Group(to); i < stayed && place != "" {
				p.Group = folders.toSet(to, place)
			}
			kept[i] = kept[i].joinedBy(p)
			p = kept[i]
		} else {
			kept = append(kept, p)
		}
		made = append(made, change{op: "move", path: p.Path, attrs: []any{"project", p.Name, "value", p.Name, "detail", "was " + was.Path}})
	}
	c.Projects = kept
	return made
}

// at is p with its folder at path now: by the name of that, unless p's own was given.
func (p Project) at(path string) Project {
	if !p.named() {
		p.Name = DefaultName(path)
	}
	p.Path = path
	return p
}

// named reports whether p has been given a name, rather than going by its folder's.
func (p Project) named() bool { return p.Name != "" && p.Name != DefaultName(p.Path) }

// joinedBy is p with moved, a project whose folder turns out to be p's, made one with
// it: by the name either was given, and in the group set on either, p's before moved's.
func (p Project) joinedBy(moved Project) Project {
	if !p.named() && moved.named() {
		p.Name = moved.Name
	}
	p.Group = cmp.Or(p.Group, moved.Group)
	if moved.LastUsed.After(p.LastUsed) {
		p.LastUsed = moved.LastUsed
	}
	return p
}
