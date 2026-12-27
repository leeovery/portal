package tui

import (
	"cmp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/sahilm/fuzzy"
)

// sought is what the sessions are found by: text, its letters in order with any others
// between them, or where whole is set, all of it together, as a session search from the
// shell has it. The zero sought finds nothing.
type sought struct {
	text  string
	whole bool
	// places is what the rows say of where their sessions live.
	places placeKind
}

// match is where in a text what is sought is, and how well it is found there: whole
// before scattered, and then the highest score first.
type match struct {
	at    []resolver.Span
	whole bool
	score int
}

// byBest puts the better of two matches first.
func byBest(a, b match) int {
	if a.whole != b.whole {
		if a.whole {
			return -1
		}
		return 1
	}
	return cmp.Compare(b.score, a.score)
}

// found is where text has sought whole, or, failing that, its letters in order.
func found(sought, text string) (match, bool) {
	m, ok := fuzzily(sought, text)
	if at := resolver.FindTerm(sought, text); len(at) > 0 {
		m.at, m.whole, ok = at, true, true
	}
	return m, ok
}

// fuzzily is where text has the letters of sought in order, in any case. Each is the
// first there is that will do, so one that stands whole can be missed.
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
	// lives is that it says where the session lives.
	lives bool
}

// cells is how much of it is what is sought, spaces aside.
func (f foundIn) cells() int {
	n := 0
	for _, at := range f.at {
		n += ansi.StringWidth(strings.ReplaceAll(f.text[at.From:at.To], " ", ""))
	}
	return n
}

// texts are what i is found by, in the order they are joined to be: its label, where it
// has one, its name, its folder, and where it lives. places says which of the last two its
// row shows.
func (i SessionItem) texts(places placeKind) []foundIn {
	folderIn, placeIn := noCell, placeCell
	if places == folderMade {
		folderIn, placeIn = placeCell, noCell
	}
	s := i.Session
	fields := resolver.SearchFields(i.Home, resolver.SearchSubject{Label: s.Label, Name: s.Name, Dir: s.Dir})
	texts := make([]foundIn, len(fields), len(fields)+1)
	for n, field := range fields {
		texts[n] = foundIn{cell: noCell, text: field}
	}
	texts[0].cell = nameCell
	if last := len(fields) - 1; s.Dir != "" {
		texts[last] = foundIn{cell: folderIn, text: i.folder()}
	}
	if place := i.Place.String(); place != "" {
		texts = append(texts, foundIn{cell: placeIn, text: place, lives: true})
	}
	return texts
}

// folder is the folder i's session was made in, as it is shown.
func (i SessionItem) folder() string {
	if i.Session.Dir == "" {
		return ""
	}
	return oneLine(resolver.AbbreviateHome(i.Home, i.Session.Dir))
}

// textGap parts the texts as they are joined.
const textGap = " "

// among is where texts, joined, have what is sought. Its score goes by where the session
// lives only for what nothing else says.
func among(texts []foundIn, sought string) (match, bool) {
	m, ok := found(sought, joinedTexts(texts))
	last := len(texts) - 1
	if !ok || !texts[last].lives {
		return m, ok
	}
	if unplaced, scattered := fuzzily(sought, joinedTexts(texts[:last])); scattered {
		m.score = unplaced.score
	}
	return m, true
}

func joinedTexts(texts []foundIn) string {
	all := make([]string, len(texts))
	for i, t := range texts {
		all[i] = t.text
	}
	return strings.Join(all, textGap)
}

// in is where i has what is sought, its texts joined, and how well.
func (s sought) in(i SessionItem) (match, bool) {
	if s.whole {
		return match{whole: true}, len(s.together(i.texts(s.places))) > 0
	}
	return among(i.texts(s.places), s.text)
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

// lettered are those of texts that m has any of, m being of them joined.
func lettered(texts []foundIn, m match) []foundIn {
	var found []foundIn
	from := 0
	for _, t := range texts {
		to := from + len(t.text)
		for _, at := range m.at {
			if at.From < to && at.To > from {
				t.at = append(t.at, resolver.Span{From: max(at.From, from) - from, To: min(at.To, to) - from})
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
// the place the text the row shows nowhere that has more of it than anything it does show.
func (s sought) marked(i SessionItem) (name []resolver.Span, place foundIn) {
	m, ok := s.in(i)
	if s.text == "" || !ok {
		return nil, foundIn{}
	}
	texts := i.texts(s.places)
	hidden := func(f foundIn) bool { return f.cell == noCell }
	shown := slices.DeleteFunc(slices.Clone(texts), hidden)
	most, replaces := 0, foundIn{}
	for _, f := range s.marks(texts, shown, m) {
		switch f.cell {
		case nameCell:
			name = f.at
		case placeCell:
			place = f
		case noCell:
			if f.cells() > replaces.cells() {
				replaces = f
			}
			continue
		}
		most = max(most, f.cells())
	}
	placed := slices.ContainsFunc(shown, func(f foundIn) bool { return f.cell == placeCell })
	if n := replaces.cells(); n > most || n > 0 && !placed {
		place = replaces
	}
	return name, place
}

// marks are those of texts that have what is sought, m being where they have it joined,
// and shown those the row shows. One of those that has all of it together says enough, as
// does any other that does; then those shown, where they have its letters between them.
func (s sought) marks(texts, shown []foundIn, m match) []foundIn {
	if whole := s.together(shown); len(whole) > 0 {
		return whole
	}
	if whole := s.together(texts); len(whole) > 0 {
		return whole
	}
	if in, ok := found(s.text, joinedTexts(shown)); ok {
		return lettered(shown, in)
	}
	return lettered(texts, m)
}

// find is those of rows that s finds. Those that have it whole come first: those whose name
// starts with it, then has it, then those that have it elsewhere, each by name so that one
// can be looked for. Then come those with its letters scattered, the best found first.
func (s sought) find(rows []SessionItem) []SessionItem {
	type ranked struct {
		SessionItem
		match
		tier int
	}
	const (
		startsName = iota
		inName
		elsewhere
		scattered
	)
	var ranks []ranked
	for _, row := range rows {
		m, ok := s.in(row)
		if !ok {
			continue
		}
		r := ranked{row, m, scattered}
		if m.whole {
			r.score, r.tier = 0, elsewhere
			if at := resolver.FindTerm(s.text, row.Session.DisplayName()); len(at) > 0 {
				r.tier = inName
				if at[0].From == 0 {
					r.tier = startsName
				}
			}
		}
		ranks = append(ranks, r)
	}
	slices.SortFunc(ranks, func(a, b ranked) int {
		return cmp.Or(cmp.Compare(a.tier, b.tier), cmp.Compare(b.score, a.score), byName(a.SessionItem, b.SessionItem))
	})
	items := make([]SessionItem, len(ranks))
	for i, r := range ranks {
		items[i] = r.SessionItem
	}
	return items
}
