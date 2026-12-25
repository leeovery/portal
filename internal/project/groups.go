package project

import (
	"fmt"
	"slices"
	"strings"
)

// GroupChange is what a change to the groups did, for a caller to say.
type GroupChange struct {
	// Group is the group changed, by its stored name.
	Group string
	// Made is whether the change made it.
	Made bool
	// Was is the group the folder or project had before, itself unchanged:
	// linked to the folder, or set on the project. Empty for none.
	Was string
	// Now is the group a project is in once its own is cleared, its folder's.
	Now string
	// Changed is whether anything did change: one that was so already is no
	// error, and writes nothing.
	Changed bool
	// Projects is how many projects are in Group: for one deleted, how many
	// were.
	Projects int
}

// LinkFolder links folder to the group called group, made when there is none,
// so every project under it is in that group. A folder is linked to one group,
// so one linked to another moves.
func (s *Store) LinkFolder(group, folder, via string) (GroupChange, error) {
	name, err := groupName(group)
	if err != nil {
		return GroupChange{}, err
	}
	folder = CanonicalDirKey(folder)
	var done GroupChange
	_, after, err := s.mutate(change{op: "link", path: folder}, via, func(c *Catalog) (*change, error) {
		i, made := c.ensureGroup(name)
		done = GroupChange{Group: c.Groups[i].Name, Made: made, Was: c.unlink(folder)}
		if done.Changed = done.Was != done.Group; !done.Changed {
			return nil, nil
		}
		c.Groups[i].Folders = append(c.Groups[i].Folders, folder)
		return &change{op: "link", path: folder, attrs: movedTo(done.Group, done.Was)}, nil
	})
	return done.counting(after), err
}

// UnlinkFolder unlinks folder from the group it is linked to. One linked to
// none is refused.
func (s *Store) UnlinkFolder(folder, via string) (GroupChange, error) {
	folder = CanonicalDirKey(folder)
	var done GroupChange
	_, after, err := s.mutate(change{op: "unlink", path: folder}, via, func(c *Catalog) (*change, error) {
		group := c.unlink(folder)
		if group == "" {
			return nil, fmt.Errorf("%s is linked to no group", folder)
		}
		done = GroupChange{Group: group, Was: group, Changed: true}
		return &change{op: "unlink", path: folder, attrs: []any{"value", group}}, nil
	})
	return done.counting(after), err
}

// SetGroup sets the own group of the project stored at path, whatever its
// folder's is, making the group when there is none.
func (s *Store) SetGroup(path, group, via string) (GroupChange, error) {
	name, err := groupName(group)
	if err != nil {
		return GroupChange{}, err
	}
	var done GroupChange
	_, after, err := s.mutate(change{op: "set-group", path: path}, via, func(c *Catalog) (*change, error) {
		at := c.projectAt(path)
		if at < 0 {
			return nil, ErrProjectNotFound
		}
		p := &c.Projects[at]
		i, made := c.ensureGroup(name)
		done = GroupChange{Group: c.Groups[i].Name, Made: made, Was: p.Group}
		if done.Changed = done.Was != done.Group; !done.Changed {
			return nil, nil
		}
		p.Group = done.Group
		return &change{op: "set-group", path: path, attrs: append([]any{"project", p.Name}, movedTo(done.Group, done.Was)...)}, nil
	})
	return done.counting(after), err
}

// ClearGroup clears the own group of the project stored at path, leaving it in
// its folder's, if any. One with none of its own is refused.
func (s *Store) ClearGroup(path, via string) (GroupChange, error) {
	var done GroupChange
	_, after, err := s.mutate(change{op: "clear-group", path: path}, via, func(c *Catalog) (*change, error) {
		at := c.projectAt(path)
		if at < 0 {
			return nil, ErrProjectNotFound
		}
		p := &c.Projects[at]
		if p.Group == "" {
			return nil, fmt.Errorf("%s has no group of its own", p.Name)
		}
		done = GroupChange{Group: p.Group, Was: p.Group, Changed: true}
		p.Group = ""
		return &change{op: "clear-group", path: path, attrs: []any{"project", p.Name, "value", done.Was}}, nil
	})
	done = done.counting(after)
	done.Now = NewIndex(after).Group(path)
	return done, err
}

// RenameGroup renames the group called group, its projects and folders with
// it. The name of another group is refused, in any case.
func (s *Store) RenameGroup(group, to, via string) (GroupChange, error) {
	name, err := groupName(to)
	if err != nil {
		return GroupChange{}, err
	}
	var done GroupChange
	_, after, err := s.mutate(change{op: "rename-group"}, via, func(c *Catalog) (*change, error) {
		i, err := c.existingGroup(group)
		if err != nil {
			return nil, err
		}
		if other := c.groupAt(name); other >= 0 && other != i {
			return nil, fmt.Errorf("there is a group called %s already", c.Groups[other].Name)
		}
		done = GroupChange{Group: name, Was: c.Groups[i].Name}
		if done.Changed = done.Was != name; !done.Changed {
			return nil, nil
		}
		c.Groups[i].Name = name
		c.regroup(done.Was, name)
		return &change{op: "rename-group", attrs: movedTo(name, done.Was)}, nil
	})
	return done.counting(after), err
}

// DeleteGroup deletes the group called group, clearing it from its projects,
// which stay, and with it its folders' links.
func (s *Store) DeleteGroup(group, via string) (GroupChange, error) {
	var done GroupChange
	before, _, err := s.mutate(change{op: "rm-group"}, via, func(c *Catalog) (*change, error) {
		i, err := c.existingGroup(group)
		if err != nil {
			return nil, err
		}
		done = GroupChange{Group: c.Groups[i].Name, Was: c.Groups[i].Name, Changed: true}
		c.Groups = slices.Delete(c.Groups, i, i+1)
		c.regroup(done.Was, "")
		return &change{op: "rm-group", attrs: []any{"value", done.Was}}, nil
	})
	return done.counting(before), err
}

// movedTo are a record's attrs for something now in the group to, once in was.
func movedTo(to, was string) []any {
	attrs := []any{"value", to}
	if was != "" {
		attrs = append(attrs, "detail", "was "+was)
	}
	return attrs
}

// counting is the change with how many of c's projects are in its group.
func (g GroupChange) counting(c Catalog) GroupChange {
	idx := NewIndex(c)
	g.Projects = 0
	for _, p := range c.Projects {
		if g.Group != "" && idx.Group(p.Path) == g.Group {
			g.Projects++
		}
	}
	return g
}

func (c *Catalog) existingGroup(name string) (int, error) {
	i := c.groupAt(strings.TrimSpace(name))
	if i < 0 {
		return i, fmt.Errorf("no group is called %q", name)
	}
	return i, nil
}

// regroup sets the own group of each project whose own is from to to.
func (c *Catalog) regroup(from, to string) {
	for i := range c.Projects {
		if c.Projects[i].Group == from {
			c.Projects[i].Group = to
		}
	}
}

// unlink takes every link of folder, a canonical path, off the groups,
// returning the group it was linked to, empty for none.
func (c *Catalog) unlink(folder string) string {
	var was string
	for i := range c.Groups {
		g := &c.Groups[i]
		kept := slices.DeleteFunc(slices.Clone(g.Folders), func(f string) bool { return CanonicalDirKey(f) == folder })
		if len(kept) < len(g.Folders) && was == "" {
			was = g.Name
		}
		g.Folders = kept
	}
	return was
}
