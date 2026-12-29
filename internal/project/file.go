package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/printable"
)

// fileVersion is the shape projects.json is written in, and the one it is read
// in.
const fileVersion = 2

type currentFile struct {
	Version  int                      `json:"version"`
	Projects map[string]projectRecord `json:"projects"`
	Groups   []groupRecord            `json:"groups"`
	Seen     seenRecords              `json:"folder_ids,omitempty"`
	Left     json.RawMessage          `json:"following,omitempty"`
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

// seenRecords are the folders last seen, by path. What can't be read of them is none,
// never a reason to refuse the file: the next look finds them out again.
type seenRecords map[string]seenRecord

type seenRecord struct {
	ID   uint64    `json:"id"`
	Born time.Time `json:"born"`
}

func (r *seenRecords) UnmarshalJSON(data []byte) error {
	*r = seenRecords{}
	var each map[string]json.RawMessage
	_ = json.Unmarshal(data, &each)
	for path, one := range each {
		var seen seenRecord
		if json.Unmarshal(one, &seen) == nil {
			(*r)[path] = seen
		}
	}
	return nil
}

func decode(data []byte) (Catalog, error) {
	var head struct {
		Version *int `json:"version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return Catalog{}, malformed(err)
	}
	if head.Version == nil {
		return Catalog{}, fmt.Errorf("%w: it has no version, and this Portal reads version %d", ErrMalformed, fileVersion)
	}
	if *head.Version != fileVersion {
		return Catalog{}, fmt.Errorf("%w: it is version %d, and this Portal reads version %d", ErrMalformed, *head.Version, fileVersion)
	}
	return decodeCurrent(data)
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
	for path, r := range f.Seen {
		c.saw(path, folderID{id: r.ID, born: r.Born})
	}
	if left := new(bytes.Buffer); json.Compact(left, f.Left) == nil && left.Len() > 0 {
		c.left = left.Bytes()
	}
	c.sort()
	return c, nil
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

func encode(c Catalog) ([]byte, error) {
	f := currentFile{Version: fileVersion, Projects: make(map[string]projectRecord, len(c.Projects)), Groups: make([]groupRecord, 0, len(c.Groups)), Seen: seenRecords{}, Left: c.left}
	for _, p := range c.Projects {
		f.Projects[p.Path] = projectRecord{Name: p.Name, LastUsed: p.LastUsed, Group: p.Group}
	}
	for _, g := range c.Groups {
		f.Groups = append(f.Groups, groupRecord(g))
	}
	for _, path := range c.paths() {
		if seen, ok := c.seen[path]; ok {
			f.Seen[path] = seenRecord{ID: seen.id, Born: seen.born}
		}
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
