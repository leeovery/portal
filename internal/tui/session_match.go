package tui

import (
	"cmp"
	"slices"
	"strings"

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

// foundIn is a text of a session's and where what is sought is in it, cell showing it.
type foundIn struct {
	at   []resolver.Span
	cell rowCell
	text string
}

// texts are what i is found by, in the order they are joined to be: its label, where it
// has one, its name, its folder, and where it lives.
func (i SessionItem) texts() []foundIn {
	name, shown := i.Session.Name, i.Session.DisplayName()
	texts := []foundIn{{cell: nameCell, text: shown}}
	if name != shown {
		texts = append(texts, foundIn{cell: noCell, text: name})
	}
	if i.Session.Dir != "" {
		texts = append(texts, foundIn{cell: noCell, text: oneLine(resolver.AbbreviateHome(i.Home, i.Session.Dir))})
	}
	if place := i.Place.String(); place != "" {
		texts = append(texts, foundIn{cell: placeCell, text: place})
	}
	return texts
}

// textGap parts the texts as they are joined.
const textGap = " "

// among is where text has the letters sought, its texts joined, all of them only where
// those the row doesn't show as its place haven't got them, so that how well one is
// found goes by where it lives only for what nothing else says.
func among(texts []foundIn, sought string) (match, bool) {
	join := func(texts []foundIn) string {
		all := make([]string, len(texts))
		for i, t := range texts {
			all[i] = t.text
		}
		return strings.Join(all, textGap)
	}
	last := len(texts) - 1
	if texts[last].cell == placeCell {
		if m, ok := fuzzily(sought, join(texts[:last])); ok {
			return m, true
		}
	}
	return fuzzily(sought, join(texts))
}

// in is where i has what is sought, its texts joined, and how well. Whole text is held or
// not, no better by one session than by another.
func (s sought) in(i SessionItem) (match, bool) {
	if s.whole {
		return match{}, len(s.together(i.texts())) > 0
	}
	return among(i.texts(), s.text)
}

// together are those of texts that have all that is sought together.
func (s sought) together(texts []foundIn) []foundIn {
	var found []foundIn
	for _, t := range texts {
		if t.at = resolver.FindTerm(s.text, t.text); len(t.at) > 0 {
			found = append(found, t)
		}
	}
	return found
}

// lettered are those of texts that m has a letter in, m being of them joined.
func lettered(texts []foundIn, m match) []foundIn {
	var found []foundIn
	from := 0
	for _, t := range texts {
		to := from + len(t.text)
		for _, at := range m.at {
			if from <= at.From && at.From < to {
				t.at = append(t.at, resolver.Span{From: at.From - from, To: min(at.To, to) - from})
			}
		}
		if len(t.at) > 0 {
			found = append(found, t)
		}
		from = to + len(textGap)
	}
	return found
}

// marked is what i's row marks of s: where its name and its place have it, and in place of
// the place the text that has the most of it, where the row shows that nowhere. A cell
// that has all of it together says enough, so nothing else then is marked.
func (s sought) marked(i SessionItem) (name []resolver.Span, place foundIn) {
	m, ok := s.in(i)
	if s.text == "" || !ok {
		return nil, foundIn{}
	}
	hidden := func(f foundIn) bool { return f.cell == noCell }
	found := s.together(i.texts())
	if shown := slices.DeleteFunc(slices.Clone(found), hidden); len(shown) > 0 {
		found = shown
	} else if len(found) == 0 {
		found = lettered(i.texts(), m)
	}
	for _, f := range found {
		switch {
		case f.cell == nameCell:
			name = f.at
		case place.at == nil, hidden(f) && !hidden(place), len(f.at) > len(place.at) && hidden(f) == hidden(place):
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
		if m, ok := s.in(row); ok {
			found = append(found, ranked{row, m.score})
		}
	}
	slices.SortStableFunc(found, func(a, b ranked) int { return cmp.Compare(b.score, a.score) })
	items := make([]SessionItem, len(found))
	for i, f := range found {
		items[i] = f.SessionItem
	}
	return items
}
