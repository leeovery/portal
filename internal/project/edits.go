package project

// A caller that shows a change before the store has made it shows a catalog with
// it made: what each of these returns, the one it is called on unchanged. One
// that comes to nothing, as for a project there isn't, changes nothing.

// Renamed is c with the project stored at path called name.
func (c Catalog) Renamed(path, name string) Catalog {
	c = c.clone()
	if i := c.projectAt(path); i >= 0 {
		c.Projects[i].Name = name
	}
	return c
}

// Grouped is c with group the own group of the project stored at path, made where
// there is none, or with an empty one, its own cleared. key tells which others are
// it by another spelling.
func (c Catalog) Grouped(path, group string, key func(string) string) Catalog {
	c = c.clone()
	entries := c.projectsAt(path, key)
	if len(entries) == 0 {
		return c
	}
	if group != "" {
		i, _ := c.ensureGroup(group)
		group = c.Groups[i].Name
	}
	regroup(entries, group)
	c.sort()
	return c
}

// Removed is c without the project stored at path.
func (c Catalog) Removed(path string) Catalog {
	c = c.clone()
	c.remove(path)
	return c
}

// GroupHidden is c with the group called group hidden, or shown.
func (c Catalog) GroupHidden(group string, hidden bool) Catalog {
	c = c.clone()
	if i := c.groupAt(group); i >= 0 {
		c.Groups[i].Hidden = hidden
	}
	return c
}

// GroupAdded is c with a group called name.
func (c Catalog) GroupAdded(name string) Catalog {
	return c.regrouped(func(c *Catalog) error { _, err := c.addGroup(name); return err })
}

// GroupRenamed is c with the group called group called to.
func (c Catalog) GroupRenamed(group, to string) Catalog {
	return c.regrouped(func(c *Catalog) error { _, _, err := c.renameGroup(group, to); return err })
}

// GroupDeleted is c without the group called group.
func (c Catalog) GroupDeleted(group string) Catalog {
	return c.regrouped(func(c *Catalog) error { _, err := c.deleteGroup(group); return err })
}

// FolderMoved is c with folder, linked to from, linked to to instead, either being
// empty for no group. key tells which folder linked is it by another spelling.
func (c Catalog) FolderMoved(folder, from, to string, key func(string) string) Catalog {
	return c.regrouped(func(c *Catalog) error { _, err := c.moveFolder(key(folder), from, to, key); return err })
}

// FolderReplaced is c with group linked to folder, linked to from until then, in
// place of was.
func (c Catalog) FolderReplaced(was, folder, from, group string, key func(string) string) Catalog {
	return c.regrouped(func(c *Catalog) error {
		_, _, err := c.replaceFolder(key(was), key(folder), from, group, key)
		return err
	})
}

// regrouped is c with change made to its groups, c itself where that is refused.
func (c Catalog) regrouped(change func(*Catalog) error) Catalog {
	changed := c.clone()
	if change(&changed) != nil {
		return c
	}
	changed.sort()
	return changed
}

// EveryGroupShown is c with no group hidden.
func (c Catalog) EveryGroupShown() Catalog {
	c = c.clone()
	c.showEveryGroup()
	return c
}

// remove takes out the project stored at path, returning its name, empty where
// there is none.
func (c *Catalog) remove(path string) string {
	i := c.projectAt(path)
	if i < 0 {
		return ""
	}
	name := c.Projects[i].Name
	c.Projects = append(c.Projects[:i:i], c.Projects[i+1:]...)
	return name
}

// showEveryGroup shows each group hidden, returning their names.
func (c *Catalog) showEveryGroup() []string {
	var shown []string
	for i := range c.Groups {
		if c.Groups[i].Hidden {
			c.Groups[i].Hidden = false
			shown = append(shown, c.Groups[i].Name)
		}
	}
	return shown
}
