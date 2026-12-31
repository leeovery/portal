package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// A group is told from another by its name alone, and the store can refuse it one
// that another program has only now given a group of its own. So a name given here
// is no group's, and nothing shows it as one, until it is stored. Until then no change
// to a group is accepted, since by the time it is made either name may be another's.
// Nor is anything read from the disk taken in, which couldn't tell a group renamed
// here from one gone and another made: the save's end brings a later read. Stored,
// everything that goes by the old name goes by the new.

// naming is a name a save gives a group: now, and was the one it has, empty for a
// group it makes. The zero naming is of a save that gives none.
type naming struct{ was, now string }

// groupIn is the group of c called name, in any case.
func groupIn(c project.Catalog, name string) (project.Group, bool) {
	i := slices.IndexFunc(c.Groups, func(g project.Group) bool { return project.SameGroup(g.Name, name) })
	if i < 0 {
		return project.Group{}, false
	}
	return c.Groups[i], true
}

// beingNamed is the save still to land that gives a group its name, nil for none.
// There is only ever the one.
func (m Model) beingNamed() *underWay {
	i := slices.IndexFunc(m.saves, func(save *underWay) bool { return save.naming != (naming{}) })
	if i < 0 {
		return nil
	}
	return m.saves[i]
}

// refusedForName reports whether a key that would change a group, or begin to, is
// refused as one is being named, which is then said until that is over.
func (m *Model) refusedForName() bool {
	save := m.beingNamed()
	if save == nil {
		return false
	}
	save.refused = true
	return true
}

// saysForName is what is said of a key refusedForName, empty for none.
func (m Model) saysForName() string {
	if save := m.beingNamed(); save != nil && save.refused {
		return save.goesOn()
	}
	return ""
}

// saveGroups is saveProjects for a change to a group there is.
func (m *Model) saveGroups(a act, show shownChange, change func() error) tea.Cmd {
	if m.refusedForName() {
		return nil
	}
	return m.saveProjects(a, show, change)
}

// saveName is saveProjects for one that gives a group the name typed in t, which
// stands there until it is stored or refused.
func (m *Model) saveName(n naming, t *typing, a act, show shownChange, change func() error) tea.Cmd {
	t.saving = true
	return m.save(&underWay{act: a, show: show, naming: n, folds: func(f folds) folds { return f.renamed(n) }}, change)
}

// follow has everything that goes by the name of the group n was stored for go by
// the one it has now, but for the folds, which its save changes. Why it was refused
// before needs telling no more.
func (m *Model) follow(n naming) {
	if card, open := m.namingCard(); open {
		m.failures.drop(card.naming(m).refusal)
	}
	if n.was != "" {
		m.alone = m.alone.renamed(n)
		m.sessionList.renameGroup(n)
		m.hiddenOpen = slices.Clone(m.hiddenOpen)
		for i, heading := range m.hiddenOpen {
			m.hiddenOpen[i] = heading.renamed(n)
		}
		if last := m.lastDrawn; last != nil {
			renamed := last.renamed(n)
			m.lastDrawn = &renamed
		}
	}
	for _, open := range m.opened() {
		if kind, _ := cardOf(open); kind.named != nil {
			kind.named(m, n)
		}
	}
}

// nameRefused has why a group wasn't given the name typed told, as any failure is,
// and said in the card it was typed in, the box it is still in open again.
func (m *Model) nameRefused(why error) {
	if card, open := m.namingCard(); open {
		m.failures.drop(card.naming(m).refusal)
		card.naming(m).refused(why)
		*card.note(m) = cardNote{text: why.Error(), amiss: true}
	}
	m.failures.add(why)
}

// namingCard is the card whose box has the name still in it that is being saved,
// false where that has been left.
func (m *Model) namingCard() (cardKind, bool) {
	for _, open := range m.opened() {
		if kind, _ := cardOf(open); kind.naming != nil && kind.naming(m).saving {
			return kind, true
		}
	}
	return cardKind{}, false
}
