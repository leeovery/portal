package restore

import (
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// stallWithin is how long before it is last seen a saver may have marked
// sessions stopped that its own end then followed: a shutdown ends the sessions
// one by one, and can stall part way, the saver taking those gone for a crash.
// The saver waits as long before it takes one for the user's close.
const stallWithin = 2 * time.Minute

// ending is what is known of how the sessions came to stop as a bootstrap
// finds no saver running: when the machine started and when a saver last saw
// the sessions, each zero when nothing says.
type ending struct {
	booted, seen time.Time
	// predates reports whether the entry was saved before this boot.
	predates func(sessionindex.Entry) bool
}

// follows is the stop a bootstrap records at now, having found no saver and
// marked ended as stopped, last being the one recorded before it, and whether
// it is another than last. A bootstrap that finds no saver may be finishing one
// cut short, and then the stop is last still, with whatever has ended since. So
// it is with nothing ended and no restart since: nothing has stopped.
func (e ending) follows(last sessionindex.Stop, ended []sessionindex.Entry, now time.Time) (sessionindex.Stop, bool) {
	thisBoot := !last.To.IsZero() && !last.To.Before(e.booted)
	switch {
	case len(ended) == 0 && (thisBoot || !e.restarted(last, ended)):
		return last, false
	case thisBoot && !last.To.Before(e.seen):
		last.To = now
		return last, true
	}
	stop := sessionindex.Stop{After: last.To, To: now}
	if from := e.seen.Add(-stallWithin); !e.seen.IsZero() && from.After(stop.After) {
		stop.After = from
	}
	if stop.At = e.seen; e.restarted(last, ended) {
		stop.Restarted, stop.At = true, e.booted
	}
	return stop, true
}

// restarted reports whether the machine has started again since last, or since
// a saver last saw the sessions, or since one of ended was made.
func (e ending) restarted(last sessionindex.Stop, ended []sessionindex.Entry) bool {
	if e.booted.IsZero() {
		return false
	}
	before := func(at time.Time) bool { return !at.IsZero() && at.Before(e.booted) }
	if before(last.To) || before(e.seen) {
		return true
	}
	for _, entry := range ended {
		if !entry.CreatedAt.IsZero() && e.predates(entry) {
			return true
		}
	}
	return false
}

// LeftOnPanel records in idx the stop that left a session waiting on an older
// build's resume panel, once that session was put to sleep at at: that build
// brought the session back after the stop, and kept no record of it. The stop
// is taken for a restart of this boot's, which is what brings every session
// back at once, and for one the user was told of, having used Portal since.
func LeftOnPanel(idx *sessionindex.Index, at time.Time) {
	last, booted := idx.Stop(), state.BootTime()
	if last.To.IsZero() || last.To.Before(booted) {
		last = sessionindex.Stop{At: booted, Restarted: !booted.IsZero(), After: at.Add(-time.Nanosecond), Told: true}
	}
	last.To = at
	idx.RecordStop(last)
}
