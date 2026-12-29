package project

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/portal/internal/resolver"
)

// Moves are the folders that have moved, the deepest first, so what is in two of them
// goes with the nearer.
type Moves []move

// move is a folder that was at from and is at to now, each a CanonicalDirKey.
type move struct {
	from, to string
	anyCase  bool
}

func movesIn(sights map[string]sight) Moves {
	var moves Moves
	for _, s := range sights {
		if s.now != "" {
			moves = append(moves, move{from: s.key, to: s.now, anyCase: s.anyCase})
		}
	}
	slices.SortFunc(moves, func(a, b move) int {
		return cmp.Or(cmp.Compare(strings.Count(b.from, "/"), strings.Count(a.from, "/")), cmp.Compare(a.from, b.from))
	})
	return moves
}

// To is where path is now, for one at or under a folder that has moved, and whether it
// is. key is asked for path's CanonicalDirKey, and nothing is read of the disk besides.
func (m Moves) To(path string, key func(path string) string) (string, bool) {
	if !filepath.IsAbs(resolver.ExpandTilde(path)) {
		return "", false
	}
	was := key(path)
	for _, moved := range m {
		if rest, under := moved.holds(was); under {
			return filepath.Join(moved.to, rest), true
		}
	}
	return "", false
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

// Follow stores each project and each linked folder that look found moved where it is
// now, and which folder it saw at each of the others, so that one can be followed too.
// It writes nothing where look found nothing new.
func (s *Store) Follow(look Look, via string) error {
	if !look.news() {
		return nil
	}
	var made []change
	_, _, err := s.update(func(c *Catalog) (bool, error) {
		learned := c.learn(look)
		made = c.follow(look)
		return learned || len(made) > 0, nil
	})
	for _, m := range made {
		m.tell(via, err)
	}
	return err
}

// learn keeps which folder look saw at each path c holds, and reports whether any is
// new.
func (c *Catalog) learn(look Look) bool {
	learned := false
	for _, path := range c.paths() {
		learned = c.saw(path, look.sights[path].here) || learned
	}
	return learned
}

// saw keeps folder as the last one seen at path, and reports whether another was, or
// none. None seen now changes nothing.
func (c *Catalog) saw(path string, folder folderID) bool {
	if !folder.known() || folder.is(c.seen[path]) {
		return false
	}
	if c.seen == nil {
		c.seen = map[string]folderID{}
	}
	c.seen[path] = folder
	return true
}

// follow moves what c holds with look's folders, and returns each change it made.
func (c *Catalog) follow(look Look) []change {
	before := NewIndexBy(*c, look.key)
	made := c.followLinks(look)
	return append(made, c.followProjects(look, before)...)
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
				c.carry(folder, to)
				made = append(made, change{op: "move", path: to, attrs: []any{"value", g.Name, "detail", "was " + folder}})
			}
		}
		c.Groups[i].Folders = kept
	}
	return made
}

// followProjects has each project that has moved stored where it is now, by the name
// of its folder there unless it was given one, before being its groups until then. One
// whose folder is a project already is made one with it.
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
	var made []change
	for _, was := range moving {
		to, _ := look.newTo(was.Path)
		p := was.at(to)
		if p.Group == "" && folders.FolderGroup(to) == "" {
			p.Group = before.FolderGroup(was.Path)
		}
		if i := slices.IndexFunc(kept, func(k Project) bool { return look.key(k.Path) == to }); i >= 0 {
			kept[i] = kept[i].joinedBy(p)
			p = kept[i]
		} else {
			kept = append(kept, p)
		}
		c.carry(was.Path, to)
		made = append(made, change{op: "move", path: p.Path, attrs: []any{"project", p.Name, "value", p.Name, "detail", "was " + was.Path}})
	}
	c.Projects = kept
	return made
}

// carry has the folder last seen at from the last one seen at to, where it is now.
func (c *Catalog) carry(from, to string) {
	c.saw(to, c.seen[from])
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
// it: by the name either was given, and in the group, p's own before moved's.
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
