package project

import (
	"errors"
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
	look := s.lookWith(folder)
	key := look.key
	folder = key(folder)
	var done GroupChange
	_, after, err := s.mutate(change{op: "link", path: folder}, via, func(c *Catalog) (*change, error) {
		c.saw(folder, look.folder(folder))
		i, made := c.ensureGroup(name)
		done = GroupChange{Group: c.Groups[i].Name, Made: made, Was: c.link(i, folder, key)}
		if done.Changed = done.Was != done.Group; !done.Changed {
			return nil, nil
		}
		return &change{op: "link", path: folder, attrs: movedTo(done.Group, done.Was)}, nil
	})
	return done.counting(after, key), err
}

// UnlinkFolder unlinks folder from the group it is linked to, whether or not it
// is there. One linked to none is refused, naming those that are.
func (s *Store) UnlinkFolder(folder, via string) (GroupChange, error) {
	key := s.keys(folder)
	folder = key(folder)
	var done GroupChange
	_, after, err := s.mutate(change{op: "unlink", path: folder}, via, func(c *Catalog) (*change, error) {
		group := c.unlink(folder, key)
		if group == "" {
			return nil, c.notLinked(folder)
		}
		done = GroupChange{Group: group, Was: group, Changed: true}
		return &change{op: "unlink", path: folder, attrs: []any{"value", group}}, nil
	})
	return done.counting(after, key), err
}

// MoveFolder has folder, linked to from, linked to to instead, either being empty
// for no group, and reports whether that changed anything. Unlike LinkFolder it
// does only what its caller was shown: it makes no group, and refuses a folder
// that has come to be linked elsewhere than from.
func (s *Store) MoveFolder(folder, from, to, via string) (bool, error) {
	look := s.lookWith(folder)
	key := look.key
	folder = key(folder)
	op, attrs := "link", movedTo(to, from)
	if to == "" {
		op, attrs = "unlink", []any{"value", from}
	}
	changed := false
	_, _, err := s.mutate(change{op: op, path: folder}, via, func(c *Catalog) (*change, error) {
		c.saw(folder, look.folder(folder))
		var err error
		if changed, err = c.moveFolder(folder, from, to, key); !changed {
			return nil, err
		}
		return &change{op: op, path: folder, attrs: attrs}, nil
	})
	return changed && err == nil, err
}

// ReplaceFolder has group linked to folder, linked to from until then, in place of
// was, whose link goes: both or, where either is refused, neither. It is
// MoveFolder of each, so one linked as it is to be already stays so, and two
// spellings of one folder are no change.
func (s *Store) ReplaceFolder(was, folder, from, group, via string) (bool, error) {
	look := s.lookWith(was, folder)
	key := look.key
	was, folder = key(was), key(folder)
	changed := false
	_, _, err := s.mutate(change{op: "link", path: folder}, via, func(c *Catalog) (*change, error) {
		c.saw(folder, look.folder(folder))
		linked, unlinked, err := c.replaceFolder(was, folder, from, group, key)
		if changed = linked || unlinked; !changed || err != nil {
			return nil, err
		}
		if !linked {
			return &change{op: "unlink", path: was, attrs: []any{"value", group}}, nil
		}
		return &change{op: "link", path: folder, attrs: replacing(group, from, was)}, nil
	})
	return changed && err == nil, err
}

// SetGroup sets the own group of the project stored at path, whatever its
// folder's is, making the group when there is none. A folder stored under
// several spellings is one project, so it is set on each.
func (s *Store) SetGroup(path, group, via string) (GroupChange, error) {
	return s.setGroup(path, group, via, func(Catalog, string) error { return nil })
}

// SetExistingGroup is SetGroup for a group there is: one that has gone is refused
// with GroupGone, and never made again.
func (s *Store) SetExistingGroup(path, group, via string) (GroupChange, error) {
	return s.setGroup(path, group, via, func(c Catalog, name string) error {
		if c.groupAt(name) < 0 {
			return GroupGone(name)
		}
		return nil
	})
}

// SetNewGroup is SetGroup for a group that is yet to be made: the name of one there
// is already is refused, in any case.
func (s *Store) SetNewGroup(path, group, via string) (GroupChange, error) {
	return s.setGroup(path, group, via, func(c Catalog, name string) error {
		_, err := c.FreeGroupName(name, "")
		return err
	})
}

// setGroup is SetGroup where allowed has nothing against the group's name.
func (s *Store) setGroup(path, group, via string, allowed func(c Catalog, name string) error) (GroupChange, error) {
	name, err := groupName(group)
	if err != nil {
		return GroupChange{}, err
	}
	key := s.keys(path)
	var done GroupChange
	_, after, err := s.mutate(change{op: "set-group", path: path}, via, func(c *Catalog) (*change, error) {
		entries := c.projectsAt(path, key)
		if len(entries) == 0 {
			return nil, ErrProjectNotFound
		}
		if err := allowed(*c, name); err != nil {
			return nil, err
		}
		i, made := c.ensureGroup(name)
		done = GroupChange{Group: c.Groups[i].Name, Made: made, Was: ownGroup(entries)}
		if done.Changed = regroup(entries, done.Group); !done.Changed {
			return nil, nil
		}
		return &change{op: "set-group", path: path, attrs: append([]any{"project", entries[0].Name}, movedTo(done.Group, done.Was)...)}, nil
	})
	return done.counting(after, key), err
}

// GroupGone refuses a change to the group called name, which there is no more.
func GroupGone(name string) error { return fmt.Errorf("%s has gone already", name) }

// ErrNoOwnGroup refuses to clear the group of a project with none of its own, its
// name before it.
var ErrNoOwnGroup = errors.New("has no group of its own")

// ClearGroup clears the own group of the project stored at path, under every
// spelling it is stored by, leaving it in its folder's, if any. One with none
// of its own is refused with ErrNoOwnGroup.
func (s *Store) ClearGroup(path, via string) (GroupChange, error) {
	key := s.keys(path)
	var done GroupChange
	_, after, err := s.mutate(change{op: "clear-group", path: path}, via, func(c *Catalog) (*change, error) {
		entries := c.projectsAt(path, key)
		if len(entries) == 0 {
			return nil, ErrProjectNotFound
		}
		was := ownGroup(entries)
		if was == "" {
			return nil, fmt.Errorf("%s %w", entries[0].Name, ErrNoOwnGroup)
		}
		done = GroupChange{Group: was, Was: was, Changed: regroup(entries, "")}
		return &change{op: "clear-group", path: path, attrs: []any{"project", entries[0].Name, "value", was}}, nil
	})
	done = done.counting(after, key)
	done.Now = NewIndexBy(after, key).Group(path)
	return done, err
}

// RenameGroup renames the group called group, its projects and folders with
// it. The name of another group is refused, in any case.
func (s *Store) RenameGroup(group, to, via string) (GroupChange, error) {
	var done GroupChange
	_, after, err := s.mutate(change{op: "rename-group"}, via, func(c *Catalog) (*change, error) {
		was, name, err := c.renameGroup(group, to)
		if err != nil {
			return nil, err
		}
		done = GroupChange{Group: name, Was: was, Changed: was != name}
		if !done.Changed {
			return nil, nil
		}
		return &change{op: "rename-group", attrs: movedTo(name, was)}, nil
	})
	return done.counting(after, after.Keys()), err
}

// AddGroup makes a group called name, with no folder and no project. The name of
// another group is refused, in any case.
func (s *Store) AddGroup(name, via string) error {
	_, _, err := s.mutate(change{op: "add-group"}, via, func(c *Catalog) (*change, error) {
		name, err := c.addGroup(name)
		if err != nil {
			return nil, err
		}
		return &change{op: "add-group", attrs: []any{"value", name}}, nil
	})
	return err
}

// DeleteGroup deletes the group called group, clearing it from its projects,
// which stay, and with it its folders' links.
func (s *Store) DeleteGroup(group, via string) (GroupChange, error) {
	var done GroupChange
	before, _, err := s.mutate(change{op: "rm-group"}, via, func(c *Catalog) (*change, error) {
		name, err := c.deleteGroup(group)
		if err != nil {
			return nil, err
		}
		done = GroupChange{Group: name, Was: name, Changed: true}
		return &change{op: "rm-group", attrs: []any{"value", name}}, nil
	})
	return done.counting(before, before.Keys()), err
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
		shown := c.showEveryGroup()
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

// replacing is movedTo for a folder linked in place of another.
func replacing(group, from, of string) []any {
	detail := "in place of " + of
	if from != "" {
		detail += ", was " + from
	}
	return []any{"value", group, "detail", detail}
}

// counting is the change with how many of c's projects are in its group, each
// folder told by key.
func (g GroupChange) counting(c Catalog, key func(string) string) GroupChange {
	idx := NewIndexBy(c, key)
	g.Projects = 0
	for _, p := range OnePerFolder(c.Projects, key) {
		if g.Group != "" && idx.Group(p.Path) == g.Group {
			g.Projects++
		}
	}
	return g
}

// FreeGroupName is raw as a name for the group called group, itself empty for one
// to be made: trimmed, and refused where no group can have it or another has.
func (c Catalog) FreeGroupName(raw, group string) (string, error) {
	name, err := groupName(raw)
	if err != nil {
		return "", err
	}
	if i := c.groupAt(name); i >= 0 && !SameGroup(name, group) {
		return "", fmt.Errorf("there is a group called %s already", c.Groups[i].Name)
	}
	return name, nil
}

func (c *Catalog) addGroup(raw string) (string, error) {
	name, err := c.FreeGroupName(raw, "")
	if err == nil {
		c.ensureGroup(name)
	}
	return name, err
}

func (c *Catalog) renameGroup(group, to string) (was, name string, err error) {
	i, err := c.existingGroup(group)
	if err != nil {
		return "", "", err
	}
	was = c.Groups[i].Name
	if name, err = c.FreeGroupName(to, was); err != nil {
		return "", "", err
	}
	c.Groups[i].Name = name
	regroup(c.projectsIn(was), name)
	return was, name, nil
}

func (c *Catalog) deleteGroup(group string) (string, error) {
	i, err := c.existingGroup(group)
	if err != nil {
		return "", err
	}
	name := c.Groups[i].Name
	c.Groups = slices.Delete(c.Groups, i, i+1)
	regroup(c.projectsIn(name), "")
	return name, nil
}

// moveFolder is MoveFolder's rule: one linked to to already is no change, and one
// linked elsewhere than from is refused.
func (c *Catalog) moveFolder(folder, from, to string, key func(string) string) (bool, error) {
	is := c.linkedTo(folder, key)
	switch {
	case SameGroup(is, to):
		return false, nil
	case !SameGroup(is, from) && is == "":
		return false, fmt.Errorf("%s is linked to no group now", folder)
	case !SameGroup(is, from):
		return false, fmt.Errorf("%s is linked to %s now", folder, is)
	case to == "":
		c.unlink(folder, key)
		return true, nil
	}
	i, err := c.existingGroup(to)
	if err != nil {
		return false, err
	}
	c.link(i, folder, key)
	return true, nil
}

// replaceFolder is ReplaceFolder's rule, reporting whether it linked folder and
// whether it unlinked was.
func (c *Catalog) replaceFolder(was, folder, from, group string, key func(string) string) (linked, unlinked bool, err error) {
	if key(was) == key(folder) {
		return false, false, nil
	}
	if linked, err = c.moveFolder(folder, from, group, key); err == nil {
		unlinked, err = c.moveFolder(was, group, "", key)
	}
	return linked, unlinked, err
}

func (c *Catalog) existingGroup(name string) (int, error) {
	i := c.groupAt(strings.TrimSpace(name))
	if i < 0 {
		return i, fmt.Errorf("no group is called %q", name)
	}
	return i, nil
}

// keys tells the folders stored apart, and paths from them. It reads the disk, so
// it is taken before a change takes the lock. A file that can't be read is the
// change's own to meet.
func (s *Store) keys(paths ...string) func(string) string {
	c, _ := s.Load()
	return c.Keys(paths...)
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

// projectsAt is each project stored at path, by whatever spelling key has for it.
func (c *Catalog) projectsAt(path string, key func(string) string) []*Project {
	at := key(path)
	return c.projectsWhere(func(p Project) bool { return key(p.Path) == at })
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

// link has folder linked to the group at i and no other, returning the one it was
// linked to, empty for none.
func (c *Catalog) link(i int, folder string, key func(string) string) string {
	was := c.unlink(folder, key)
	c.Groups[i].Folders = append(c.Groups[i].Folders, folder)
	return was
}

// unlink takes folder off the groups, by whatever spelling key has for it,
// returning the group it was linked to, empty for none.
func (c *Catalog) unlink(folder string, key func(string) string) string {
	was, at := c.linkedTo(folder, key), key(folder)
	for i := range c.Groups {
		var kept []string
		for _, f := range c.Groups[i].Folders {
			if key(f) != at {
				kept = append(kept, f)
			}
		}
		c.Groups[i].Folders = kept
	}
	return was
}

// linkedTo is the group folder is linked to, empty for none.
func (c *Catalog) linkedTo(folder string, key func(string) string) string {
	at := key(folder)
	for _, g := range c.Groups {
		if slices.ContainsFunc(g.Folders, func(f string) bool { return key(f) == at }) {
			return g.Name
		}
	}
	return ""
}
