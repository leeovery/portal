package cmd

import (
	"context"
	"slices"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

// shownIndex is the index as the surfaces that name a session read it, with
// the rule a claim judges each entry by, so a surface shows what a claim of
// the session would keep.
type shownIndex struct {
	idx  sessionindex.Index
	rule sessionindex.Rule
}

// readShownIndex reads the state directory's index for showing. Any error
// returns the empty shownIndex, which shows every session by its name.
func readShownIndex() (shownIndex, error) {
	dir, err := state.Dir()
	if err != nil {
		return shownIndex{}, err
	}
	idx, err := readSessionIndexIn(dir)
	if err != nil {
		return shownIndex{}, err
	}
	return shownIndex{idx: idx, rule: claimRule(dir, nil)}, nil
}

// show joins a live session with the index: what every surface that names a
// session shows of it. The entry counts for the session's own creation, and for
// one a claim would take over, though what had that one's terminal says nothing
// of this. A session recreated under the name shows its name and no recorded dir.
func (s shownIndex) show(live backend.Session) tui.Session {
	if !live.Answered {
		return s.showSilent(live.Name)
	}
	entry, _ := s.idx.LookupLive(live.Name, live.Created, live.PID, s.rule)
	shown := tui.Session{
		Name:    live.Name,
		Label:   entry.Label,
		Dir:     entry.Dir,
		Project: entry.Project,
		Cwd:     live.Dir,
		Created: live.Created,
		PID:     live.PID,
	}
	if entry.SameCreation(live.Created, live.PID) {
		shown.Foreground = entry.Foreground.State
	}
	return shown
}

// endedAs is the entry of the session name that a snooze put to sleep, or its record among
// the killed, and neither where it ended any other way, or hasn't been marked yet.
func (s shownIndex) endedAs(name string) (snoozed *sessionindex.Entry, killed *sessionindex.Killed) {
	if e, _ := s.idx.Lookup(name); e.Snoozed() {
		return &e, nil
	}
	if k, held := s.idx.LookupKilled(name); held {
		return nil, &k
	}
	return nil, nil
}

// showSilent is show for a session that did not answer, by the entry under its
// name. It reports no creation to tell the entry's by, but a name all but never
// comes back for another session, and one a take has only just left is silent for
// a moment. A label, a snooze and the picker's own open are still refused for one
// that stays silent. x /term is not: it attaches the one session it finds by its
// name alone, as x with that name does.
func (s shownIndex) showSilent(name string) tui.Session {
	entry, _ := s.idx.Lookup(name)
	return tui.Session{
		Name:         name,
		Label:        entry.ShownLabel(),
		Dir:          entry.Dir,
		Project:      entry.Project,
		Cwd:          entry.Cwd,
		NotAnswering: true,
	}
}

// recordedSession is the session name by its entry alone, as a message names it.
func recordedSession(name string) tui.Session {
	shown, _ := readShownIndex()
	return shown.showSilent(name)
}

// all is running and asleep, each session marked with whether a terminal somebody
// sees is attached to it: none is, where the terminals can't be told.
func (s shownIndex) all(ctx context.Context, b backend.Backend, live []backend.Session) []tui.Session {
	sessions := s.runningAndAsleep(ctx, b, live)
	attached, _ := b.Attached()
	for i, shown := range sessions {
		sessions[i].Attached = !shown.NotAnswering && attached[shown.Name].Seen > 0
	}
	return sessions
}

// runningAndAsleep is the sessions as shown, the live ones first, then those
// asleep beside them.
func (s shownIndex) runningAndAsleep(ctx context.Context, b backend.Backend, live []backend.Session) []tui.Session {
	asleep := restore.Kept(ctx, s.idx.Entries(), live, restore.Keeping{Rule: s.rule, Names: b})
	out := make([]tui.Session, 0, len(live)+len(asleep))
	for _, l := range live {
		out = append(out, s.show(l))
	}
	for _, e := range asleep {
		out = append(out, asleepSession(e))
	}
	return out
}

// asleepSession is the asleep session of the entry e as every surface shows
// it.
func asleepSession(e sessionindex.Entry) tui.Session {
	return tui.Session{Name: e.Name, Label: e.ShownLabel(), Dir: e.Dir, Project: e.Project, Cwd: e.Cwd, Asleep: true, Snoozed: e.Snoozed()}
}

// killed is the sessions a kill ended that are kept still at now, the last killed
// first. One past its time isn't among them, though nothing has deleted it yet, nor
// is one whose name a session of live has.
func (s shownIndex) killed(now time.Time, live []backend.Session) []tui.Session {
	kept := slices.DeleteFunc(s.idx.Killed(), func(k sessionindex.Killed) bool {
		return k.Past(now) || slices.ContainsFunc(live, func(l backend.Session) bool { return l.Name == k.Entry.Name })
	})
	slices.SortStableFunc(kept, func(a, b sessionindex.Killed) int { return b.At.Compare(a.At) })
	out := make([]tui.Session, 0, len(kept))
	for _, k := range kept {
		out = append(out, killedSession(k))
	}
	return out
}

// killedSession is the killed session k as the picker shows it.
func killedSession(k sessionindex.Killed) tui.Session {
	e := k.Entry
	return tui.Session{Name: e.Name, Label: e.ShownLabel(), Dir: e.Dir, Project: e.Project, Cwd: e.Cwd, Killed: k.At}
}

// listShownSessions is the user's sessions as shown, asleep ones last, and none of
// the killed, which only the picker shows. An
// index that cannot be read costs only what it records: each live session
// still shows, by its name.
func listShownSessions(ctx context.Context, b backend.Backend) ([]tui.Session, error) {
	live, err := userSessions(ctx, b)
	if err != nil {
		return nil, err
	}
	shown, _ := readShownIndex()
	return shown.runningAndAsleep(ctx, b, live), nil
}
