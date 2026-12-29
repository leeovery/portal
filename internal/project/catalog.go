package project

import (
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/leeovery/portal/internal/printable"
)

type Project struct {
	Path     string
	Name     string
	LastUsed time.Time
	// Group is the group set on the project itself, empty for none. The one
	// the project is in, which a linked folder may give it, is Index.Group's.
	Group string
}

// DefaultName is the name the project at path goes by until it is given one:
// its folder's, less the .git a bare repository's ends in.
func DefaultName(path string) string {
	base := filepath.Base(path)
	return cmp.Or(strings.TrimSuffix(base, ".git"), base)
}

// Group is a named set of projects: those it is set on, and those under a
// folder linked to it. A linked folder that isn't there now stays linked.
type Group struct {
	Name    string
	Folders []string
	Hidden  bool
}

// Catalog is what projects.json holds: the projects, the last used first, and
// the groups, by name. No two groups' names differ only in case, and each
// project's own group is one of them.
type Catalog struct {
	Projects []Project
	Groups   []Group
	// seen is the folder last seen at each path the catalog holds, by the path as it
	// is stored: what tells that folder once it has moved.
	seen map[string]folderID
	// left is what is to go with the folders that moved and has yet to, as Store.Follow
	// was given it.
	left json.RawMessage
}

// ErrGroupName refuses a name no group can have. Its text is the user's to
// read.
var ErrGroupName = errors.New("group name refused: it is empty, or holds a control or formatting character, such as a newline, tab or escape")

// groupName is raw as a group's name: trimmed, and refused when that leaves
// nothing or something unprintable.
func groupName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || !printable.Text(name) {
		return "", ErrGroupName
	}
	return name, nil
}

// SameGroup reports whether two names are one group's: no two groups' differ only
// in case.
func SameGroup(a, b string) bool { return strings.EqualFold(a, b) }

// GroupKey is name as groups are told apart by it: two names have one key exactly
// where SameGroup has them one group's. A plain lower-casing has more, with İ, a
// letter of its own, coming to i.
func GroupKey(name string) string { return strings.Map(foldRune, name) }

// foldRune is the one rune for r and each other that is r in another case.
func foldRune(r rune) rune {
	first := r
	for other := unicode.SimpleFold(r); other != r; other = unicode.SimpleFold(other) {
		first = min(first, other)
	}
	if lower := unicode.ToLower(first); strings.EqualFold(string(lower), string(first)) {
		return lower
	}
	return first
}

// clone is a copy a change to which leaves c as it is.
func (c Catalog) clone() Catalog {
	c.Projects = slices.Clone(c.Projects)
	c.Groups = slices.Clone(c.Groups)
	for i := range c.Groups {
		c.Groups[i].Folders = slices.Clone(c.Groups[i].Folders)
	}
	c.seen = maps.Clone(c.seen)
	return c
}

// groupAt is the position of the group called name, in any case, or -1.
func (c *Catalog) groupAt(name string) int {
	return slices.IndexFunc(c.Groups, func(g Group) bool { return SameGroup(g.Name, name) })
}

// ensureGroup is the position of the group called name, made when there is
// none, and whether it was.
func (c *Catalog) ensureGroup(name string) (int, bool) {
	if i := c.groupAt(name); i >= 0 {
		return i, false
	}
	c.Groups = append(c.Groups, Group{Name: name})
	return len(c.Groups) - 1, true
}

func (c *Catalog) projectAt(path string) int {
	return slices.IndexFunc(c.Projects, func(p Project) bool { return p.Path == path })
}

// sort puts the catalog in the order it is read in, whatever order it was
// built in, so nothing that follows an order turns on how the file kept it.
func (c *Catalog) sort() {
	slices.SortFunc(c.Projects, func(a, b Project) int {
		return cmp.Or(b.LastUsed.Compare(a.LastUsed), cmp.Compare(a.Path, b.Path))
	})
	slices.SortFunc(c.Groups, func(a, b Group) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Name, b.Name))
	})
}
