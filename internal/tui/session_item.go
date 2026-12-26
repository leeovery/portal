package tui

import (
	"cmp"
	"strings"

	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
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

// FilterValue is the session's search fields flattened for the picker's own
// fuzzy rule, which narrows on one string. The name leads, so a query typed
// against a row reads left to right as the row does.
func (i SessionItem) FilterValue() string {
	return strings.Join(resolver.SearchFields(i.Home, i.Session.SearchSubject()), " ")
}

// GroupItem is a group's heading when the list goes by group.
type GroupItem struct {
	// Group is the group's name, empty over the sessions in none.
	Group string
	// Folded is whether its sessions are folded away.
	Folded bool
	// Counts is how many of its sessions are in each state.
	Counts [stateCount]int
}

func (GroupItem) FilterValue() string { return "" }

// AsleepItem is the one line that stands for a group's asleep sessions.
type AsleepItem struct {
	Group string
	Count int
	// Open is whether the sessions it stands for are listed under it.
	Open bool
}

func (AsleepItem) FilterValue() string { return "" }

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
