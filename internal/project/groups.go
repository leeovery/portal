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
	same := sameFolder(folder, s.linkedFolders())
	var done GroupChange
	_, after, err := s.mutate(change{op: "link", path: folder}, via, func(c *Catalog) (*change, error) {
		i, made := c.ensureGroup(name)
		done = GroupChange{Group: c.Groups[i].Name, Made: made, Was: c.unlink(same)}
		if done.Changed = done.Was != done.Group; !done.Changed {
			return nil, nil
		}
		c.Groups[i].Folders = append(c.Groups[i].Folders, folder)
		return &change{op: "link", path: folder, attrs: movedTo(done.Group, done.Was)}, nil
	})
	return done.counting(after), err
}

// UnlinkFolder unlinks folder from the group it is linked to, whether or not it
// is there. One linked to none is refused, naming those that are.
func (s *Store) UnlinkFolder(folder, via string) (GroupChange, error) {
	folder = CanonicalDirKey(folder)
	same := sameFolder(folder, s.linkedFolders())
	var done GroupChange
	_, after, err := s.mutate(change{op: "unlink", path: folder}, via, func(c *Catalog) (*change, error) {
		group := c.unlink(same)
		if group == "" {
			return nil, c.notLinked(folder)
		}
		done = GroupChange{Group: group, Was: group, Changed: true}
		return &change{op: "unlink", path: folder, attrs: []any{"value", group}}, nil
	})
	return done.counting(after), err
}

// SetGroup sets the own group of the project stored at path, whatever its
// folder's is, making the group when there is none. A folder stored under
// several spellings is one project, so it is set on each.
func (s *Store) SetGroup(path, group, via string) (GroupChange, error) {
	name, err := groupName(group)
	if err != nil {
		return GroupChange{}, err
	}
	same := sameFolder(CanonicalDirKey(path), s.projectPaths())
	var done GroupChange
	_, after, err := s.mutate(change{op: "set-group", path: path}, via, func(c *Catalog) (*change, error) {
		entries := c.projectsAt(same)
		if len(entries) == 0 {
			return nil, ErrProjectNotFound
		}
		i, made := c.ensureGroup(name)
		done = GroupChange{Group: c.Groups[i].Name, Made: made, Was: ownGroup(entries)}
		if done.Changed = regroup(entries, done.Group); !done.Changed {
			return nil, nil
		}
		return &change{op: "set-group", path: path, attrs: append([]any{"project", entries[0].Name}, movedTo(done.Group, done.Was)...)}, nil
	})
	return done.counting(after), err
}

// ClearGroup clears the own group of the project stored at path, under every
// spelling it is stored by, leaving it in its folder's, if any. One with none
// of its own is refused.
func (s *Store) ClearGroup(path, via string) (GroupChange, error) {
	same := sameFolder(CanonicalDirKey(path), s.projectPaths())
	var done GroupChange
	_, after, err := s.mutate(change{op: "clear-group", path: path}, via, func(c *Catalog) (*change, error) {
		entries := c.projectsAt(same)
		if len(entries) == 0 {
			return nil, ErrProjectNotFound
		}
		was := ownGroup(entries)
		if was == "" {
			return nil, fmt.Errorf("%s has no group of its own", entries[0].Name)
		}
		done = GroupChange{Group: was, Was: was, Changed: regroup(entries, "")}
		return &change{op: "clear-group", path: path, attrs: []any{"project", entries[0].Name, "value", was}}, nil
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
		regroup(c.projectsIn(done.Was), name)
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
		regroup(c.projectsIn(done.Was), "")
		return &change{op: "rm-group", attrs: []any{"value", done.Was}}, nil
	})
	return done.counting(before), err
}

// HideGroup takes the sessions of the group called group off the list, or, with
// hidden false, puts them back.
func (s *Store) HideGroup(group string, hidden bool, via string) error {
	op := "show-group"
	if hidden {
		op = "hide-group"
	}
	_, _, err := s.mutate(change{op: op}, via, func(c *Catalog) (*change, error) {
		i, err := c.existingGroup(group)
		if err != nil || c.Groups[i].Hidden == hidden {
			return nil, err
		}
		c.Groups[i].Hidden = hidden
		return &change{op: op, attrs: []any{"value", c.Groups[i].Name}}, nil
	})
	return err
}

// ShowEveryGroup puts back the sessions of every group hidden.
func (s *Store) ShowEveryGroup(via string) error {
	_, _, err := s.mutate(change{op: "show-group"}, via, func(c *Catalog) (*change, error) {
		var shown []string
		for i := range c.Groups {
			if c.Groups[i].Hidden {
				c.Groups[i].Hidden = false
				shown = append(shown, c.Groups[i].Name)
			}
		}
		if len(shown) == 0 {
			return nil, nil
		}
		return &change{op: "show-group", attrs: []any{"value", strings.Join(shown, ", ")}}, nil
	})
	return err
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
	for _, p := range OnePerFolder(c.Projects) {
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

// linkedFolders is every folder linked, as stored, and projectPaths every
// project's path: none when the file can't be read, which the change that asks
// then meets itself. Both are read before the change takes the lock, for
// sameFolder to reduce outside it.
func (s *Store) linkedFolders() []string {
	c, _ := s.Load()
	return c.folders()
}

func (s *Store) projectPaths() []string {
	c, _ := s.Load()
	var paths []string
	for _, p := range c.Projects {
		paths = append(paths, p.Path)
	}
	return paths
}

func (c *Catalog) folders() []string {
	var folders []string
	for _, g := range c.Groups {
		folders = append(folders, g.Folders...)
	}
	return folders
}

func (c *Catalog) notLinked(folder string) error {
	folders := c.folders()
	if len(folders) == 0 {
		return fmt.Errorf("%s is linked to no group, and nor is any other folder", folder)
	}
	slices.Sort(folders)
	return fmt.Errorf("%s is linked to no group: the folders linked are %s", folder, strings.Join(folders, ", "))
}

// projectsAt is each project stored at one of paths.
func (c *Catalog) projectsAt(paths map[string]bool) []*Project {
	return c.projectsWhere(func(p Project) bool { return paths[p.Path] })
}

// projectsIn is each project whose own group is group.
func (c *Catalog) projectsIn(group string) []*Project {
	return c.projectsWhere(func(p Project) bool { return p.Group == group })
}

func (c *Catalog) projectsWhere(wanted func(Project) bool) []*Project {
	var found []*Project
	for i := range c.Projects {
		if wanted(c.Projects[i]) {
			found = append(found, &c.Projects[i])
		}
	}
	return found
}

// ownGroup is the group entries, one project's, hold as its own: the first by
// path that has one, as Index has it.
func ownGroup(entries []*Project) string {
	first := &Project{}
	for _, p := range entries {
		if p.Group != "" && (first.Group == "" || p.Path < first.Path) {
			first = p
		}
	}
	return first.Group
}

// regroup sets the own group of each of entries, reporting whether that changed
// any.
func regroup(entries []*Project, group string) bool {
	changed := false
	for _, p := range entries {
		changed = changed || p.Group != group
		p.Group = group
	}
	return changed
}

// unlink takes the folder stored as any of same off the groups, returning the
// group it was linked to, empty for none.
func (c *Catalog) unlink(same map[string]bool) string {
	var was string
	for i := range c.Groups {
		g := &c.Groups[i]
		kept := slices.DeleteFunc(slices.Clone(g.Folders), func(f string) bool { return same[f] })
		if len(kept) < len(g.Folders) && was == "" {
			was = g.Name
		}
		g.Folders = kept
	}
	return was
}
