package tui

import (
	"slices"

	"github.com/leeovery/portal/internal/project"
)

// A group is told from another by its name alone, and one renamed or made here goes
// by its new name from the key that asked, before the store has agreed to it. So
// until it has, that name is only this picker's: what another program calls by it is
// another group. The queue of saves keeps the two apart. While one names a group,
// nothing read from the disk is taken in, the end of it bringing a later read; what
// is asked of a group by such a name rests on the save that gave it; and as a name
// is given or taken back, everything that goes by one follows.

// naming is a name a save gives a group: now, and was the one it had, empty for a
// group it makes. The zero naming is of a save that gives none.
type naming struct{ was, now string }

// namingBetween is the naming that makes before's groups after's.
func namingBetween(before, after project.Catalog) naming {
	return naming{was: groupNotIn(after, before), now: groupNotIn(before, after)}
}

// groupNotIn is the group of, else empty, that has no name of c's.
func groupNotIn(c, of project.Catalog) string {
	for _, g := range of.Groups {
		if _, there := groupIn(c, g.Name); !there {
			return g.Name
		}
	}
	return ""
}

// groupIn is the group of c called name, in any case.
func groupIn(c project.Catalog, name string) (project.Group, bool) {
	i := slices.IndexFunc(c.Groups, func(g project.Group) bool { return project.SameGroup(g.Name, name) })
	if i < 0 {
		return project.Group{}, false
	}
	return c.Groups[i], true
}

// renames are the names that saves give groups, and take back, in one change of what
// is shown, in the order they are to be followed.
type renames struct{ back, given []naming }

// turn notes whether what is shown now has the name save gives.
func (r *renames) turn(save *underWay, named bool) {
	if save.naming.now == "" || save.named == named {
		return
	}
	save.named = named
	if named {
		r.given = append(r.given, save.naming)
		return
	}
	// The last given is the first taken back.
	r.back = slices.Insert(r.back, 0, naming{was: save.naming.now, now: save.naming.was})
}

// naming reports whether a save still to land gives a group its name.
func (m Model) naming() bool {
	return slices.ContainsFunc(m.saves, func(save *underWay) bool { return save.naming.now != "" })
}

// namedBy is each save still to land that gave one of groups the name it is shown
// by.
func (m Model) namedBy(groups []string) []*underWay {
	var by []*underWay
	for _, group := range groups {
		for _, save := range slices.Backward(m.saves) {
			if save.named && project.SameGroup(save.naming.now, group) {
				by = append(by, save)
				break
			}
		}
	}
	return by
}

// withSaves is what is shown: the projects as they are stored, with each save still
// to land made, but for one whose name for a group is another's there, and those
// that rest on it.
func (m Model) withSaves(renames *renames) project.Catalog {
	c := m.storedCatalog
	for _, save := range m.saves {
		next := c
		if !slices.ContainsFunc(save.rests, func(on *underWay) bool { return !on.named }) {
			next = save.show(c, m.keyOf)
		}
		_, taken := groupIn(c, save.naming.now)
		_, there := groupIn(next, save.naming.now)
		renames.turn(save, there && !taken)
		c = next
	}
	return c
}

// follow has everything that goes by a group's name go by the one it has now, or
// where that was taken back from a group never made, by none.
func (m *Model) follow(n naming) {
	if n.was == "" {
		return
	}
	m.changeFolds(func(f folds) folds { return f.renamed(n) })
	m.sessionList.renameGroup(n)
	if on := m.coveredOn; on != nil && n.now != "" {
		renamed := on.renamed(n)
		m.coveredOn = &renamed
	}
	for _, open := range m.opened() {
		if kind, _ := cardOf(open); kind.renamed != nil {
			kind.renamed(m, n)
		}
	}
}
