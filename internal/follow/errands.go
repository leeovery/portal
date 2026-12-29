package follow

import (
	"encoding/json"

	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/sessionindex"
)

// errands are what is to go with the folders that moved, beside the projects: each
// session's folders and each alias's, by its name. projects.json keeps them until they
// are done, so they are done from there however often they are cut short. By the moves
// alone they couldn't be: where two folders have changed places, one session is where
// the other was, and moved again it would be sent back.
type errands struct {
	Sessions map[string]errand[sessionindex.Folders] `json:"sessions,omitempty"`
	Aliases  map[string]errand[string]               `json:"aliases,omitempty"`
}

// errand is of something that is still as Was has it, and no other: one done already, or
// changed since, is left alone.
type errand[T any] struct {
	Was T `json:"was"`
	Now T `json:"now"`
}

// errandsLeft is what an earlier Follow left, none where it makes no sense.
func errandsLeft(left json.RawMessage) errands {
	var e errands
	if json.Unmarshal(left, &e) != nil {
		return errands{}
	}
	return e
}

func (e errands) encode() json.RawMessage {
	if len(e.Sessions)+len(e.Aliases) == 0 {
		return nil
	}
	left, _ := json.Marshal(e)
	return left
}

func (e errands) session(name string, was sessionindex.Folders) sessionindex.Folders {
	if one, ok := e.Sessions[name]; ok {
		return was.Moved(one.Was, one.Now)
	}
	return was
}

func (e errands) alias(name, was string) string {
	if one, ok := e.Aliases[name]; ok && one.Was == was {
		return one.Now
	}
	return was
}

// errands are those look calls for, with what is left of any before them, which goes on
// from where that was to take it.
//
// Every path recorded is taken to be from before the moves. One that somebody names is,
// since what has moved is followed before it is stored, but a poll waits for no follow:
// where another folder has taken the place of one that left, a cwd recorded there before
// this look goes with the one that left. The next poll puts that right, but for a session
// snoozed before it, which is accepted.
func (f Follower) errands(look project.Look) (errands, error) {
	todo := errands{Sessions: map[string]errand[sessionindex.Folders]{}, Aliases: map[string]errand[string]{}}
	if !look.Moved() && look.Left() == nil {
		return todo, nil
	}
	idx, err := sessionindex.Read(f.StateDir)
	if err != nil {
		return todo, err
	}
	aliases, err := f.Aliases.Load()
	if err != nil {
		return todo, err
	}
	left := errandsLeft(look.Left())
	var paths []string
	for _, e := range idx.Entries() {
		to := left.session(e.Name, e.Folders())
		paths = append(paths, to.Dir, to.Project, to.Cwd)
	}
	for name, path := range aliases {
		paths = append(paths, left.alias(name, path))
	}
	now, err := movedBy(look, paths)
	if err != nil {
		return todo, err
	}
	for _, e := range idx.Entries() {
		was := e.Folders()
		to := left.session(e.Name, was)
		if to = (sessionindex.Folders{Dir: now(to.Dir), Project: now(to.Project), Cwd: now(to.Cwd)}); to != was {
			todo.Sessions[e.Name] = errand[sessionindex.Folders]{Was: was, Now: to}
		}
	}
	for name, was := range aliases {
		if to := now(left.alias(name, was)); to != was {
			todo.Aliases[name] = errand[string]{Was: was, Now: to}
		}
	}
	return todo, nil
}

// home is an alias's own word for the home directory.
const home = "~"

// movedBy is where each of paths is by look, itself where that is no move, and as from
// the home directory where it was written so.
func movedBy(look project.Look, paths []string) (func(path string) string, error) {
	if !look.Moved() {
		return func(path string) string { return path }, nil
	}
	key, err := look.Keys(append(paths, home))
	if err != nil {
		return nil, err
	}
	return func(path string) string {
		to, moved := look.To(path, key)
		switch {
		case !moved:
			return path
		case resolver.ExpandTilde(path) != path:
			return resolver.AbbreviateHome(key(home), to)
		}
		return to
	}, nil
}
