package cmd

import (
	"context"
	"errors"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/runnertoken"
	"github.com/leeovery/portal/internal/tui"
)

// settledIndex is the index once it says how the session name, which has ended, did. A
// snooze marks the entry before it ends its session, so the mark is there to read, but
// for one held up for longer than its flag lasts: the saver may have taken that mark
// off, and the snooze puts it back only once the session has ended, before it lets go
// of the session's take lock. So with no mark there, whoever holds the lock is waited
// for. Of a session that ended any other way nobody does.
func settledIndex(ctx context.Context, runners runnerRegistry, name string) (shownIndex, error) {
	shown, err := readShownIndex()
	if err != nil {
		return shownIndex{}, err
	}
	if e, _ := shown.idx.Lookup(name); e.Snoozed() {
		return shown, nil
	}
	release, err := runners.LockTake(ctx, name, takeLockWait())
	if err != nil {
		return shownIndex{}, err
	}
	release()
	return readShownIndex()
}

func gone(err error) bool { return errors.Is(err, backend.ErrNoSuchSession) }

// signpostReader tells a signpost what has become of its session.
type signpostReader struct {
	ctx     context.Context
	b       backend.Backend
	runners runnerRegistry
}

func (r signpostReader) Sight(at tui.Signpost) (tui.Sighting, error) {
	live, err := r.b.Session(r.ctx, at.Session)
	if gone(err) {
		shown, unread := settledIndex(r.ctx, r.runners, at.Session)
		if unread != nil {
			return tui.Sighting{}, unread
		}
		if e, _ := shown.idx.Lookup(at.Session); e.Snoozed() {
			return tui.Sighting{Where: tui.Snoozed, Session: shown.withDoing(asleepSession(e))}, nil
		}
		// It may have been opened since it was asked for, which takes that mark off.
		live, err = r.b.Session(r.ctx, at.Session)
	}
	switch {
	case gone(err):
		return tui.Sighting{Where: tui.Ended}, nil
	case err != nil:
		return tui.Sighting{}, err
	}
	return r.running(at, live)
}

// running is where the running session live is.
func (r signpostReader) running(at tui.Signpost, live backend.Session) (tui.Sighting, error) {
	shown, err := readShownIndex()
	if err != nil {
		return tui.Sighting{}, err
	}
	seen := tui.Sighting{Where: tui.InBackground, Session: shown.withDoing(shown.show(live))}
	held, err := r.held(live.Name)
	if err != nil {
		return tui.Sighting{}, err
	}
	if held {
		seen.Where, seen.By = tui.Elsewhere, r.takenBy(at)
	}
	return seen, nil
}

// held reports whether a terminal somebody can see holds the session name. The one
// xctl start puts on a session it has made is Portal's own (runner.AttachUnseen). It
// attaches only where no terminal is, and once, so with it leading both before and
// after one terminal is counted there, that one is it.
func (r signpostReader) held(name string) (bool, error) {
	held, err := backend.Held(r.ctx, r.b, name)
	if err != nil || !held || !r.unseenLeads(name) {
		return held, err
	}
	attached, err := r.b.Attached()
	if err != nil {
		return false, err
	}
	return attached[name] != 1 || !r.unseenLeads(name), nil
}

func (r signpostReader) unseenLeads(name string) bool {
	leader, err := runnertoken.ReadLeader(r.ctx, r.b, name)
	return err == nil && leader.Token == runnertoken.Unseen
}

// takenBy is where the terminal that has the session at names is, as its last take
// recorded, empty when nothing tells. Only a runner's take is one, so with any other
// client leading the session the last is of a terminal that has left it.
func (r signpostReader) takenBy(at tui.Signpost) string {
	leader, err := runnertoken.ReadLeader(r.ctx, r.b, at.Session)
	if err != nil || leader.Token == "" || leader.Token == runnertoken.Unseen {
		return ""
	}
	return r.runners.TakenBy(at.Session, at.Since)
}
