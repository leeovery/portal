package cmd

import (
	"context"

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
// session shows of it. The entry counts for the session's own creation, and
// for one a claim would take over; a session recreated under the name, or one
// that did not answer and so reports no creation, shows its name and no
// recorded dir.
func (s shownIndex) show(live backend.Session) tui.Session {
	entry, _ := s.idx.LookupLive(live.Name, live.Created, live.PID, s.rule)
	return tui.Session{
		Name:         live.Name,
		Label:        entry.Label,
		Dir:          entry.Dir,
		Project:      entry.Project,
		Cwd:          live.Dir,
		Created:      live.Created,
		PID:          live.PID,
		NotAnswering: !live.Answered,
	}
}

// showAttached is show of each of live, marked with whether a terminal is
// attached to it. Where the terminals can't be told, none is.
func (s shownIndex) showAttached(b backend.Backend, live ...backend.Session) []tui.Session {
	attached, _ := b.Attached()
	out := make([]tui.Session, 0, len(live))
	for _, l := range live {
		shown := s.show(l)
		shown.Attached = l.Answered && attached[l.Name] > 0
		out = append(out, shown)
	}
	return out
}

// all is the sessions as shown, the live ones first, then those asleep beside
// them.
func (s shownIndex) all(ctx context.Context, b backend.Backend, live []backend.Session) []tui.Session {
	asleep := restore.Kept(ctx, s.idx.Entries(), live, restore.Keeping{Rule: s.rule, Names: b})
	out := s.showAttached(b, live...)
	for _, e := range asleep {
		out = append(out, asleepSession(e))
	}
	return out
}

// asleepSession is the asleep session of the entry e as every surface shows
// it.
func asleepSession(e sessionindex.Entry) tui.Session {
	return tui.Session{Name: e.Name, Label: e.ShownLabel(), Dir: e.Dir, Project: e.Project, Cwd: e.Cwd, Asleep: true}
}

// listShownSessions is the user's sessions as shown, asleep ones last. An
// index that cannot be read costs only what it records: each live session
// still shows, by its name.
func listShownSessions(ctx context.Context, b backend.Backend) ([]tui.Session, error) {
	live, err := userSessions(ctx, b)
	if err != nil {
		return nil, err
	}
	shown, _ := readShownIndex()
	return shown.all(ctx, b, live), nil
}

// pickerLister serves the picker its rows.
type pickerLister struct {
	ctx context.Context
	b   backend.Backend
}

func (l pickerLister) ListSessions() ([]tui.Session, error) {
	return listShownSessions(l.ctx, l.b)
}

// ReadSession reads the one session name as its row shows it, asking no
// other. A session an attach of it would find gone, held under no spelling or
// only another, is not found; any other failure, such as a session not
// answering, tells neither.
func (l pickerLister) ReadSession(name string) (tui.Session, bool, error) {
	live, err := l.b.Session(l.ctx, name)
	if _, gone := sessionGoneError(name, err); gone {
		return tui.Session{}, false, nil
	}
	if err != nil {
		return tui.Session{}, false, err
	}
	shown, _ := readShownIndex()
	return shown.showAttached(l.b, live)[0], true, nil
}
