package project

import "path/filepath"

// Index answers, for a directory, the project stored there and the group it is
// in, canonicalising each path the catalog holds once instead of paying a read
// of the disk per project per lookup. It is a derived cache: rebuild it
// whenever the catalog changes. Construct via NewIndex or NewIndexBy; the zero
// value matches nothing and keys by CanonicalDirKey.
type Index struct {
	byKey map[string]Project
	// own is the group set on the project at a key, and linked the group a
	// folder at a key is linked to.
	own, linked map[string]string
	key         func(string) string
}

// NewIndex builds an Index keyed by CanonicalDirKey.
func NewIndex(c Catalog) Index {
	return NewIndexBy(c, CanonicalDirKey)
}

// NewIndexBy builds an Index whose stored paths and looked-up directories are
// all reduced by key, so the two sides always agree. A nil key is
// CanonicalDirKey. Two projects reducing to the same key collide
// last-write-wins, and the group of the first by path that has one stands for
// both, so using either changes nothing.
func NewIndexBy(c Catalog, key func(string) string) Index {
	idx := Index{byKey: make(map[string]Project, len(c.Projects)), own: map[string]string{}, linked: map[string]string{}, key: key}
	owner := map[string]string{}
	for _, p := range c.Projects {
		k := idx.keyOf(p.Path)
		idx.byKey[k] = p
		if first, held := owner[k]; p.Group != "" && (!held || p.Path < first) {
			owner[k], idx.own[k] = p.Path, p.Group
		}
	}
	for _, g := range c.Groups {
		for _, folder := range g.Folders {
			if k := idx.keyOf(folder); idx.linked[k] == "" {
				idx.linked[k] = g.Name
			}
		}
	}
	return idx
}

// Match finds the Project whose directory matches dirPath, returning
// dirPath's key whether or not one matched — so a caller needing the canonical
// key reuses it rather than paying a second resolve.
func (idx Index) Match(dirPath string) (Project, string, bool) {
	key := idx.keyOf(dirPath)
	p, ok := idx.byKey[key]
	return p, key, ok
}

// Group is the one rule of which group a project is in, for the project at
// dirPath, stored or not: the group set on the project itself, else that of
// the nearest linked folder at or above it, else none, which is empty.
func (idx Index) Group(dirPath string) string {
	if dirPath == "" {
		return ""
	}
	if own := idx.OwnGroup(dirPath); own != "" {
		return own
	}
	return idx.FolderGroup(dirPath)
}

// OwnGroup is the group set on the project at dirPath itself, empty for none.
func (idx Index) OwnGroup(dirPath string) string {
	if dirPath == "" {
		return ""
	}
	return idx.own[idx.keyOf(dirPath)]
}

// FolderGroup is the group the project at dirPath is in by its folder alone, as
// Group has it for one with none of its own.
func (idx Index) FolderGroup(dirPath string) string {
	if dirPath == "" {
		return ""
	}
	for folder := idx.keyOf(dirPath); ; folder = filepath.Dir(folder) {
		if group, ok := idx.linked[folder]; ok {
			return group
		}
		if folder == filepath.Dir(folder) {
			return ""
		}
	}
}

// toSet is the group to set on the project at dirPath to have it in group: none where its
// folder has it there.
func (idx Index) toSet(dirPath, group string) string {
	if idx.FolderGroup(dirPath) == group {
		return ""
	}
	return group
}

// LinkedGroup is the group folder itself is linked to, empty for none.
func (idx Index) LinkedGroup(folder string) string { return idx.linked[idx.keyOf(folder)] }

func (idx Index) keyOf(dirPath string) string {
	if idx.key == nil {
		return CanonicalDirKey(dirPath)
	}
	return idx.key(dirPath)
}
