package saver

import (
	"fmt"
	"maps"
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// DeletePast deletes for good each killed session that has been kept for its
// time, and what Portal keeps beside it, returning how many. It is one look of
// several, an hour or so apart, and deletes only what the look before it found
// past its time too: a clock set forward ages every session at once, one killed
// a moment ago with the rest, so what a wrong clock says once is given until the
// next look to be put right. A clock behind as the session was killed, and put
// right since, is not told of, and cuts its time short by as much
// (sessionindex.Killed).
func (s *Saver) DeletePast() (int, error) {
	idx, err := sessionindex.Read(s.dir)
	if err != nil {
		return 0, fmt.Errorf("read the session index: %w", err)
	}
	past := map[string]time.Time{}
	now := s.now()
	for _, k := range idx.Killed() {
		if k.Past(now) {
			past[k.Entry.Name] = k.At
		}
	}
	due := maps.Clone(past)
	maps.DeleteFunc(due, func(name string, at time.Time) bool { return !s.past[name].Equal(at) })
	s.past = past
	if len(due) == 0 {
		return 0, nil
	}
	outcome, err := sessionindex.UpdateThen(s.dir, via, func(idx *sessionindex.Index) error {
		for name, at := range due {
			idx.DeleteKilled(name, at)
		}
		return nil
	}, func(outcome sessionindex.Outcome) error {
		state.Forget(s.dir, s.hooks, via, outcome.Removed...)
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("update the session index: %w", err)
	}
	return len(outcome.Removed), nil
}
