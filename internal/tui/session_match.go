package tui

import (
	"cmp"
	"slices"

	"github.com/leeovery/portal/internal/resolver"
	"github.com/sahilm/fuzzy"
)

// sought is what the sessions are found by: text, its letters in order with any others
// between them, or where whole is set, all of it together, as a session search from the
// shell has it. The zero sought finds nothing.
type sought struct {
	text  string
	whole bool
}

// match is where in a text what is sought is, and how well it is found there, the
// highest the best.
type match struct {
	at    []resolver.Span
	score int
}

func (s sought) in(text string) (match, bool) {
	if s.whole {
		at := resolver.FindTerm(s.text, text)
		return match{at: at}, len(at) > 0
	}
	return fuzzily(s.text, text)
}

// fuzzily is where text has the letters of sought in order, in any case.
func fuzzily(sought, text string) (match, bool) {
	found := fuzzy.Find(sought, []string{text})
	if len(found) == 0 {
		return match{}, false
	}
	m := match{score: found[0].Score}
	for _, from := range found[0].MatchedIndexes {
		m.at = append(m.at, resolver.Span{From: from, To: from + clusterLen(text[from:])})
	}
	return m, true
}

// rowCell is the cell of a row that shows a text its session is found by.
type rowCell int

const (
	nameCell rowCell = iota
	placeCell
	// noCell is that the row shows it nowhere.
	noCell
)

// foundIn is a text of a session's that what is sought is in, whole as its cell shows it.
type foundIn struct {
	match
	cell rowCell
	text string
}

// findings are the texts of i that s is in, those its row shows first.
func (s sought) findings(i SessionItem) []foundIn {
	var found []foundIn
	look := func(cell rowCell, text, before string) {
		m, ok := s.in(text)
		if !ok {
			return
		}
		for at := range m.at {
			m.at[at].From += len(before)
			m.at[at].To += len(before)
		}
		found = append(found, foundIn{m, cell, before + text})
	}
	name, place := i.Session.DisplayName(), i.Place.String()
	look(nameCell, name, "")
	look(placeCell, place, "")
	if group, project := i.Place.Group, i.Place.Project; !s.whole && group != "" && project != "" {
		look(placeCell, project, group+"/")
		if m, ok := s.in(group); ok {
			found = append(found, foundIn{m, placeCell, place})
		}
	}
	look(noCell, oneLine(resolver.AbbreviateHome(i.Home, i.Session.Dir)), "")
	if i.Session.Name != name {
		look(noCell, i.Session.Name, "")
	}
	return found
}

// best is the one of found that is found best, the first of those as good.
func best(found []foundIn) foundIn {
	return slices.MaxFunc(found, func(a, b foundIn) int { return cmp.Compare(a.score, b.score) })
}

// marked is what i's row marks of s: where its name and its place have it, and the text
// that stands in for the place where neither does.
func (s sought) marked(i SessionItem) (name []resolver.Span, place foundIn) {
	if s.text == "" {
		return nil, foundIn{}
	}
	found := s.findings(i)
	shown := slices.DeleteFunc(slices.Clone(found), func(f foundIn) bool { return f.cell == noCell })
	switch {
	case len(found) == 0:
		return nil, foundIn{}
	case len(shown) == 0:
		return nil, best(found)
	case !s.whole:
		shown = []foundIn{best(shown)}
	}
	for _, f := range shown {
		if f.cell == nameCell {
			name = f.at
		} else {
			place = f
		}
	}
	return name, place
}

// find is those of rows that s finds: the best found first, or for a whole text in the
// order they are in, as are those found as well as each other.
func (s sought) find(rows []SessionItem) []SessionItem {
	type ranked struct {
		SessionItem
		score int
	}
	var found []ranked
	for _, row := range rows {
		if s.whole {
			if row.holds(s.text) {
				found = append(found, ranked{SessionItem: row})
			}
		} else if in := s.findings(row); len(in) > 0 {
			found = append(found, ranked{row, best(in).score})
		}
	}
	slices.SortStableFunc(found, func(a, b ranked) int { return cmp.Compare(b.score, a.score) })
	items := make([]SessionItem, len(found))
	for i, f := range found {
		items[i] = f.SessionItem
	}
	return items
}
