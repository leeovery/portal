package tui

import (
	"cmp"

	"github.com/leeovery/portal/internal/project"
)

// The sessions list's items: what its cursor can rest on. A session's row is
// the only one that can be opened, snoozed or killed.

// SessionItem is a session's row.
type SessionItem struct {
	Session Session
	// Place is where the session lives.
	Place Place
	// Home is the home directory the session's directory is abbreviated against;
	// empty abbreviates nothing.
	Home string
}

// FilterValue is empty, as every item's is: the list finds by its own rule
// (session_find.go).
func (SessionItem) FilterValue() string { return "" }

// HeadingItem is a heading, which the sessions under it can be folded away into: a
// group's when the list goes by group, a section's when it goes by state.
type HeadingItem struct {
	// id is the line it is, which its fold is remembered by.
	id lineID
	// Group is the name of a group's, empty over the sessions in none, and section
	// what any other stands over.
	Group   string
	section section
	folded  bool
	// sessions is how many are under it, folded away or not. asking and finished are
	// how many of those a folded one says are.
	sessions, asking, finished int
}

func (HeadingItem) FilterValue() string { return "" }

func groupLine(group string) lineID { return lineID{lineGroup, foldKey(group)} }

func (s section) line() lineID { return lineID{lineSection, s.key()} }

func groupHeading(row SessionItem) HeadingItem {
	return HeadingItem{id: groupLine(row.Place.Group), Group: row.Place.Group}
}

func sectionHeading(in section) HeadingItem { return HeadingItem{id: in.line(), section: in} }

// holding is h with s under it too.
func (h HeadingItem) holding(s Session) HeadingItem {
	h.sessions++
	state := s.state()
	switch {
	case h.id.kind == lineGroup:
	case h.section.slept == SleptAtStop:
		state = s.wasDoing()
	default: // It says the state itself.
		return h
	}
	switch state {
	case stateAsking:
		h.asking++
	case stateFinished:
		h.finished++
	}
	return h
}

// away is how many sessions are folded into it.
func (h HeadingItem) away() int {
	if !h.folded {
		return 0
	}
	return h.sessions
}

// Place is where a session lives: its project, and the group that is in. Either
// is empty when there is none to tell.
type Place struct {
	Group, Project string
}

func (p Place) String() string {
	if p.Group == "" || p.Project == "" {
		return cmp.Or(p.Project, p.Group)
	}
	return p.Group + "/" + p.Project
}

// foldKey is a group's name as folds are remembered and groups are told apart:
// no two groups' names differ only in case.
func foldKey(group string) string { return project.GroupKey(group) }
