package project

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/printable"
)

// fileVersion is the shape projects.json is written in. The one before it
// carried no version, a list of projects and each one's tags.
const fileVersion = 2

// currentFile keys the projects by path. A Portal from before groups reads a
// list there, so it refuses the file rather than rewrite it without them:
// one may still be running, on an attached terminal or as the daemon, for
// days after an upgrade.
type currentFile struct {
	Version  int                      `json:"version"`
	Projects map[string]projectRecord `json:"projects"`
	Groups   []groupRecord            `json:"groups"`
}

type projectRecord struct {
	Name     string    `json:"name"`
	LastUsed time.Time `json:"last_used"`
	Group    string    `json:"group,omitempty"`
}

type groupRecord struct {
	Name    string   `json:"name"`
	Folders []string `json:"folders,omitempty"`
	Hidden  bool     `json:"hidden,omitempty"`
}

type taggedFile struct {
	Projects []struct {
		Path     string    `json:"path"`
		Name     string    `json:"name"`
		LastUsed time.Time `json:"last_used"`
		Tags     []string  `json:"tags"`
	} `json:"projects"`
}

// retiredTags is a project whose tags became groups, all but the first of
// which it isn't in.
type retiredTags struct {
	Project Project
	Others  []string
}

// decode reads either shape. The tags of the older become groups here, on
// every read, so a file not yet rewritten answers as it will once it is; the
// projects that carried any are returned beside the catalog.
func decode(data []byte) (Catalog, []retiredTags, error) {
	var head struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return Catalog{}, nil, malformed(err)
	}
	switch head.Version {
	case 0:
		return decodeTagged(data)
	case fileVersion:
		c, err := decodeCurrent(data)
		return c, nil, err
	}
	why := "a version no Portal writes"
	if head.Version > fileVersion {
		why = "which this Portal is too old to read"
	}
	return Catalog{}, nil, fmt.Errorf("%w: it is version %d, %s", ErrMalformed, head.Version, why)
}

func decodeCurrent(data []byte) (Catalog, error) {
	var f currentFile
	if err := json.Unmarshal(data, &f); err != nil {
		return Catalog{}, malformed(err)
	}
	var c Catalog
	for _, r := range f.Groups {
		if i, ok := c.namedGroup(r.Name); ok {
			g := &c.Groups[i]
			g.Folders = append(g.Folders, r.Folders...)
			g.Hidden = g.Hidden || r.Hidden
		}
	}
	for _, path := range slices.Sorted(maps.Keys(f.Projects)) {
		r := f.Projects[path]
		p := Project{Path: path, Name: r.Name, LastUsed: r.LastUsed}
		if i, ok := c.namedGroup(r.Group); ok {
			p.Group = c.Groups[i].Name
		}
		c.Projects = append(c.Projects, p)
	}
	c.sort()
	return c, nil
}

func decodeTagged(data []byte) (Catalog, []retiredTags, error) {
	var f taggedFile
	if err := json.Unmarshal(data, &f); err != nil {
		return Catalog{}, nil, malformed(err)
	}
	var c Catalog
	var retired []retiredTags
	for _, r := range f.Projects {
		p := Project{Path: r.Path, Name: r.Name, LastUsed: r.LastUsed}
		if groups := c.groupsTagged(r.Tags); len(groups) > 0 {
			p.Group = groups[0]
			retired = append(retired, retiredTags{Project: p, Others: groups[1:]})
		}
		c.fold(p)
	}
	c.sort()
	return c, retired, nil
}

// groupsTagged is the groups tags name, each once, in their order.
func (c *Catalog) groupsTagged(tags []string) []string {
	var names []string
	for _, tag := range tags {
		if i, ok := c.namedGroup(tag); ok && !slices.Contains(names, c.Groups[i].Name) {
			names = append(names, c.Groups[i].Name)
		}
	}
	return names
}

// namedGroup is the position of the group the file names raw, made when there
// is none. A name typed into the file by hand may be one no command would
// take: what is unprintable in it reads as spaces, and one left empty names no
// group.
func (c *Catalog) namedGroup(raw string) (int, bool) {
	name := strings.TrimSpace(printable.Blanked(raw))
	if name == "" {
		return -1, false
	}
	i, _ := c.ensureGroup(name)
	return i, true
}

// fold adds p, or, for a path listed twice, which keying by path can't hold,
// fills in what the first one lacks.
func (c *Catalog) fold(p Project) {
	i := c.projectAt(p.Path)
	if i < 0 {
		c.Projects = append(c.Projects, p)
		return
	}
	first := &c.Projects[i]
	first.Name = cmp.Or(first.Name, p.Name)
	first.Group = cmp.Or(first.Group, p.Group)
	if p.LastUsed.After(first.LastUsed) {
		first.LastUsed = p.LastUsed
	}
}

func encode(c Catalog) ([]byte, error) {
	f := currentFile{Version: fileVersion, Projects: make(map[string]projectRecord, len(c.Projects)), Groups: make([]groupRecord, 0, len(c.Groups))}
	for _, p := range c.Projects {
		f.Projects[p.Path] = projectRecord{Name: p.Name, LastUsed: p.LastUsed, Group: p.Group}
	}
	for _, g := range c.Groups {
		f.Groups = append(f.Groups, groupRecord(g))
	}
	return json.MarshalIndent(f, "", "  ")
}

// malformed is ErrMalformed with the decoder's reason. A syntax error's own text
// says what it met and not where, so its offset is added.
func malformed(err error) error {
	if syntax, ok := errors.AsType[*json.SyntaxError](err); ok {
		return fmt.Errorf("%w: %w (at byte %d)", ErrMalformed, err, syntax.Offset)
	}
	return fmt.Errorf("%w: %w", ErrMalformed, err)
}
