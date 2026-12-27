package restore

import (
	"cmp"
	"slices"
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
// finds no saver running: the id of the boot it runs in, when that began, and
// the last a saver saw of the sessions, each zero when nothing says.
type ending struct {
	boot   string
	booted time.Time
	seen   state.Sighting
}

// recordIn records in idx the stop that ended the sessions a bootstrap found
// gone at now, marked reporting whether it marked any stopped just then. One
// that stopped none leaves the last one recorded as it stands.
func (e ending) recordIn(idx *sessionindex.Index, marked bool, now time.Time) {
	last := idx.Stop()
	if marked || slices.ContainsFunc(idx.Entries(), func(s sessionindex.Entry) bool { return e.markedBySaver(s, last) }) {
		idx.RecordStop(e.follows(last, now))
	}
}

// markedBySaver reports whether s was running until the sessions stopped, though a
// saver marked it so before its own end. One the last stop marked was not.
func (e ending) markedBySaver(s sessionindex.Entry, last sessionindex.Stop) bool {
	at := s.Asleep.At
	return s.Asleep.By == sessionindex.AsleepByStop && at.After(last.To) && at.After(e.seen.At.Add(-stallWithin))
}

// follows is the stop that ended the sessions a bootstrap has marked at now,
// after last: last itself, whatever has ended since in it too, where this
// bootstrap finishes one cut short.
func (e ending) follows(last sessionindex.Stop, now time.Time) sessionindex.Stop {
	if e.finishes(last, now) {
		last.To = now
		return last
	}
	stop := sessionindex.Stop{Boot: e.boot, At: e.seen.At, To: now}
	if e.restartedSince(last) {
		stop.Restarted, stop.At = true, e.booted
	}
	return stop
}

// finishes reports whether the bootstrap finishes one cut short that recorded
// last: it was in this boot, and no saver has seen the sessions since. One
// recorded later than now says the clock was set back since, not that.
func (e ending) finishes(last sessionindex.Stop, now time.Time) bool {
	seenSince := e.seen.Boot == e.boot && e.seen.At.After(last.To)
	return !last.None() && last.Boot == e.boot && !last.To.After(now) && !seenSince
}

// restartedSince reports whether the machine has started again since a saver
// last saw the sessions, or, where none says, since last. Only a boot's id
// tells: every time moves with the clock.
func (e ending) restartedSince(last sessionindex.Stop) bool {
	ran := cmp.Or(e.seen.Boot, last.Boot)
	return ran != "" && e.boot != "" && ran != e.boot
}

// LeftOnPanel records in idx the stop that left a session waiting on an older
// build's resume panel, once that session was put to sleep at at: that build
// brought the session back after the stop, and kept no record of it. The stop
// is taken for a restart into this boot, which is what brings every session
// back at once, and for one the user was told of, having used Portal since.
func LeftOnPanel(idx *sessionindex.Index, at time.Time) {
	last, boot := idx.Stop(), state.BootID()
	if last.None() || last.Boot != boot {
		last = sessionindex.Stop{Boot: boot, At: state.BootTime(), Restarted: true, Told: true}
	}
	if at.After(last.To) {
		last.To = at
	}
	idx.RecordStop(last)
}
