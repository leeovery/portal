package resolver

import (
	"slices"
	"strings"
	"unicode"
)

// SearchSubject is a session as a search sees it: the label its row shows,
// empty when it shows its name; its name; its recorded directory, empty when
// none is recorded; and its place, the project it is in after its group, as its
// row shows it, empty when it has none.
type SearchSubject struct {
	Label string
	Name  string
	Dir   string
	Place string
}

// SearchFields is the field set a session is searchable by, in display order:
// its label when it has one other than its name, its name, its recorded
// directory abbreviated against home when it has one, so a term hitting the
// home prefix cannot match a session on characters no row shows, and its place
// when it has one.
func SearchFields(home string, s SearchSubject) []string {
	fields := make([]string, 0, 4)
	if s.Label != "" && s.Label != s.Name {
		fields = append(fields, s.Label)
	}
	fields = append(fields, s.Name)
	if s.Dir != "" {
		fields = append(fields, AbbreviateHome(home, s.Dir))
	}
	if s.Place != "" {
		fields = append(fields, s.Place)
	}
	return fields
}

// MatchesSearchTerm reports whether term finds the session: whether FindTerm has it in
// one of the session's search fields under home. The fields are tested
// separately and never joined, so a run spanning the end of one and the start of
// the next is not a match.
func MatchesSearchTerm(home, term string, s SearchSubject) bool {
	return slices.ContainsFunc(SearchFields(home, s), func(field string) bool { return len(FindTerm(term, field)) > 0 })
}

// Span is part of a text, from the byte From up to To.
type Span struct{ From, To int }

// FindTerm is every place in text that holds term, less any spaces about it, in
// any case, in order, those that overlap or touch as one. It is the one rule of what
// finds a session, the picker's box, what its rows mark and the search form's
// count alike. The term is literal text: a glob metacharacter in it is a character to
// find rather than a wildcard. An empty term is nowhere, so a caller missing its own
// guard narrows to nothing rather than to everything.
func FindTerm(term, text string) []Span {
	sought := strings.ToLower(strings.TrimSpace(term))
	if sought == "" {
		return nil
	}
	folded, starts := lowered(text)
	var found []Span
	for at := 0; ; at++ {
		next := strings.Index(folded[at:], sought)
		if next < 0 {
			return found
		}
		at += next
		span := Span{starts[at], starts[at+len(sought)]}
		if last := len(found) - 1; last >= 0 && span.From <= found[last].To {
			found[last].To = span.To
		} else {
			found = append(found, span)
		}
	}
}

// lowered is text as strings.ToLower has it, and for each of its bytes, and its end,
// where in text the character it is of starts: one can take fewer bytes than the other.
func lowered(text string) (folded string, starts []int) {
	var b strings.Builder
	starts = make([]int, 0, len(text)+1)
	for at, r := range text {
		n, _ := b.WriteRune(unicode.ToLower(r))
		for range n {
			starts = append(starts, at)
		}
	}
	return b.String(), append(starts, len(text))
}
