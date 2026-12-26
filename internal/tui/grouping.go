package tui

import (
	"cmp"
	"slices"
	"strings"

	"charm.land/bubbles/v2/list"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/session"
)

// projectDir is the directory of the project s is grouped under: the one
// recorded, else the directory it was made in, else the grouping-only derived
// guess. The item a builder emits keeps the recorded values untouched — the
// guess is not interchangeable with them.
func projectDir(s Session, derived map[string]string) string {
	return cmp.Or(s.Project, s.Dir, derived[s.Name])
}

const unknownHeading = "Unknown"

const noGroupHeading = "No group"

// buildFlat lists the sessions ungrouped, in the order their rows read.
func buildFlat(sessions []Session) []list.Item {
	return ToListItems(slices.SortedFunc(slices.Values(sessions), compareShown))
}

// The group key is the canonical path, not the heading name, so two distinct
// directories sharing a project name form two distinct groups. A recorded
// project that isn't remembered, one the user removed say, goes by the name it
// would be remembered under.
func buildByProject(sessions []Session, idx project.Index, derived map[string]string) []list.Item {
	var known []SessionItem
	var unknown []SessionItem

	for _, s := range sessions {
		dir := projectDir(s, derived)
		if dir == "" {
			unknown = append(unknown, unknownItem(s))
			continue
		}

		matched, key, ok := idx.Match(dir)
		if !ok && s.Project == "" {
			unknown = append(unknown, unknownItem(s))
			continue
		}

		known = append(known, SessionItem{
			Session:      s,
			GroupKey:     key,
			GroupHeading: cmp.Or(matched.Name, project.DefaultName(dir)),
		})
	}

	return assembleGroups(known, unknown, unknownHeading)
}

// The group key folds the name's case, as two groups' names do, so the groups
// read in one order whatever case each was typed in.
func buildByGroup(sessions []Session, idx project.Index, derived map[string]string) []list.Item {
	var grouped []SessionItem
	var ungrouped []SessionItem

	for _, s := range sessions {
		group := idx.Group(projectDir(s, derived))
		if group == "" {
			ungrouped = append(ungrouped, ungroupedItem(s))
			continue
		}
		grouped = append(grouped, SessionItem{
			Session:      s,
			GroupKey:     strings.ToLower(group),
			GroupHeading: group,
		})
	}

	return assembleGroups(grouped, ungrouped, noGroupHeading)
}

func ungroupedItem(s Session) SessionItem {
	return SessionItem{
		Session:      s,
		GroupHeading: noGroupHeading,
		CatchAll:     true,
	}
}

func unknownItem(s Session) SessionItem {
	return SessionItem{
		Session:      s,
		GroupHeading: unknownHeading,
		CatchAll:     true,
	}
}

// The catch-all is pinned last regardless of where its heading would sort;
// stamping GroupKey = heading makes injectGroupHeaders treat it as one group.
func orderedSessionItems(resolved, catchAll []SessionItem, heading string) []SessionItem {
	slices.SortFunc(resolved, func(a, b SessionItem) int {
		return cmp.Or(cmp.Compare(a.GroupKey, b.GroupKey), compareShown(a.Session, b.Session))
	})

	out := make([]SessionItem, 0, len(resolved)+len(catchAll))
	out = append(out, resolved...)

	if len(catchAll) > 0 {
		stamped := make([]SessionItem, 0, len(catchAll))
		for _, si := range catchAll {
			si.GroupKey = heading
			stamped = append(stamped, si)
		}
		slices.SortFunc(stamped, func(a, b SessionItem) int {
			return compareShown(a.Session, b.Session)
		})
		out = append(out, stamped...)
	}

	return out
}

// Headers must stay real height-1 list items so pagination counts them —
// uncounted heading lines overflow the viewport. Cursor logic relies on: row
// 0 is always a header, and no two headers are adjacent.
func injectGroupHeaders(items []SessionItem) []list.Item {
	out := make([]list.Item, 0, len(items)+8)
	for i := 0; i < len(items); {
		key := items[i].GroupKey
		j := i
		for j < len(items) && items[j].GroupKey == key {
			j++
		}
		out = append(out, HeaderItem{Heading: items[i].GroupHeading, Count: j - i, Key: key})
		out = append(out, sessionItemsToList(items[i:j])...)
		i = j
	}
	return out
}

func sessionItemsToList(items []SessionItem) []list.Item {
	out := make([]list.Item, 0, len(items))
	for _, si := range items {
		out = append(out, si)
	}
	return out
}

func assembleGroups(resolved []SessionItem, catchAll []SessionItem, heading string) []list.Item {
	return injectGroupHeaders(orderedSessionItems(resolved, catchAll, heading))
}

// An out-of-range value collapses to Flat so the cycle cannot get stuck.
func nextSessionListMode(mode prefs.SessionListMode) prefs.SessionListMode {
	switch mode {
	case prefs.ModeFlat:
		return prefs.ModeByProject
	case prefs.ModeByProject:
		return prefs.ModeByGroup
	case prefs.ModeByGroup:
		return prefs.ModeFlat
	default:
		return prefs.ModeFlat
	}
}

// anyGroupsExist is whether any project could be in a group, independent of
// which sessions are live.
func anyGroupsExist(c project.Catalog) bool {
	return len(c.Groups) > 0 || slices.ContainsFunc(c.Projects, func(p project.Project) bool { return p.Group != "" })
}

// Best-effort: an unresolvable session is not negative-cached — nothing is
// stored and the next grouped rebuild tries again. Call it only from the grouped
// arms — Flat must ask git nothing.
func (m *Model) resolveDerivedDirs(sessions []Session) map[string]string {
	if m.dirRunner == nil {
		return m.derivedDirs
	}

	for _, s := range sessions {
		if s.Project != "" || s.Dir != "" {
			continue
		}
		if _, cached := m.derivedDirs[s.Name]; cached {
			continue
		}
		dir, ok := session.GroupingDir(s.Cwd, m.dirRunner)
		if !ok {
			continue
		}
		if m.derivedDirs == nil {
			m.derivedDirs = make(map[string]string, len(sessions))
		}
		m.derivedDirs[s.Name] = dir
	}
	return m.derivedDirs
}
