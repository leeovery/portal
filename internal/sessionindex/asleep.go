package sessionindex

import (
	"log/slog"
	"time"
)

// Asleep is when an entry's session was left asleep, and by what: the zero
// one is an entry whose session wasn't, or that nothing recorded.
type Asleep struct {
	At time.Time `json:"at"`
	By AsleepBy  `json:"by"`
	// CreatedAt and PID are the creation it was left asleep as, the entry's own
	// then. The index sets them.
	CreatedAt time.Time `json:"created_at,omitzero"`
	PID       int       `json:"pid,omitempty"`
	// Flagged is a session whose hydrating flag was raised as it was left
	// asleep, to keep another build's saver from repaying its entry. The flag of
	// one that isn't is a restore's, yet to finish.
	Flagged bool `json:"flagged,omitempty"`

	kept kept
}

func (a Asleep) none() bool { return a.At.IsZero() && a.By == "" }

// AsleepBy is what left a session asleep.
type AsleepBy string

const (
	// AsleepBySnooze is a snooze, which ended the session at the user's word.
	AsleepBySnooze AsleepBy = "snooze"
	// AsleepByStop is a restart, a logout or a crash, which ended the session
	// with no one asking it to.
	AsleepByStop AsleepBy = "stop"
)

// LeftAsleep reports whether the entry records its session as left asleep, by
// whatever left it so, or as about to be. One it can't read records nothing.
func (e Entry) LeftAsleep() bool { return !e.Asleep.none() }

// Snoozed reports whether it was a snooze that left it asleep, or is about to
// end it.
func (e Entry) Snoozed() bool { return e.Asleep.By == AsleepBySnooze }

// Owe marks the session's entry owed a restore, its session stopped at at,
// and reports whether that changed it. It changes only an entry the session
// has. One asleep already stays as it was left, however many stops it sleeps
// through. Its callers are restore, with no saver running to see a session
// end, or for one it made again that ended before its restore finished, and
// the saver, with a mass of them going at once, which a guard holds to.
func (idx *Index) Owe(name string, at time.Time) bool {
	i := idx.indexOf(name)
	if i < 0 {
		return false
	}
	owed := idx.owe(i, "")
	if idx.sessions[i].LeftAsleep() {
		return owed
	}
	idx.setAsleep(i, Asleep{At: at, By: AsleepByStop})
	return true
}

// forgetRemade forgets each record read that is of another creation than its
// entry's. A build from before sessions slept, still running across an upgrade,
// makes a session again and carries the record along as a member it doesn't know:
// what it says is of the session that ended, not of the one there now.
func (idx *Index) forgetRemade() {
	for i, e := range idx.sessions {
		if e.LeftAsleep() && !e.RecordsCreationOf(Entry{CreatedAt: e.Asleep.CreatedAt, PID: e.Asleep.PID}) {
			idx.clearAsleep(i, madeAgain)
		}
	}
}

// oweAsleep marks owed each entry read that records its session as left asleep
// and is owed nothing: a saver from before sessions slept, still running across
// an upgrade, repays an entry and leaves that record where it is. Every reader
// goes by the owed mark alone, so this is the one place it is put right, and the
// next Update writes it.
func (idx *Index) oweAsleep() {
	for i, e := range idx.sessions {
		if e.LeftAsleep() {
			idx.owe(i, "its session was left asleep")
		}
	}
}

// Sleep marks the entry of the session created at created, running pid, owed a
// restore and left asleep as as says, reporting false, with nothing changed,
// for a session whose own entry the index doesn't hold. It is made before the
// session is ended, and stands from then, as every record of a session left
// asleep does: no claim of that session and no helper of its repays it, since
// either may speak of the session as it was before it ended. Only Wake, or the
// session made again, takes it back. The snooze is its only caller, which a
// guard holds to.
func (idx *Index) Sleep(name string, created time.Time, pid int, as Asleep) bool {
	i := idx.indexOf(name)
	if i < 0 || !idx.sessions[i].SameCreation(created, pid) {
		return false
	}
	idx.owe(i, puttingToSleep)
	idx.setAsleep(i, as)
	return true
}

// Wake takes back that the session created at created, running pid, was left
// asleep, since it runs on, and with it the restore it was owed, unless rule
// reads that restore as unfinished for another reason. It changes nothing
// while rule reads a snooze of it as under way, its kill able to land yet, and
// reports whether it took anything back. Its callers have asked the session
// since, which a guard holds to.
func (idx *Index) Wake(name string, created time.Time, pid int, rule Rule) bool {
	i := idx.indexOf(name)
	if i < 0 || !idx.sessions[i].LeftAsleep() || !idx.sessions[i].SameCreation(created, pid) || rule.snoozeUnderWay(name) {
		return false
	}
	idx.clearAsleep(i, liveAgain)
	if !rule.restoreUnfinished(name) {
		idx.repay(i, liveAgain)
	}
	return true
}

func (idx *Index) setAsleep(i int, as Asleep) {
	e := &idx.sessions[i]
	as.At, as.CreatedAt, as.PID = as.At.UTC().Round(0), e.CreatedAt, e.PID
	e.Asleep = as
	idx.changes = append(idx.changes, change{op: "set-asleep", session: e.Name, value: as.At.Format(time.RFC3339), detail: string(as.By)})
}

// clearAsleep forgets when the entry at i was left asleep, its session live, and
// with it a record that can't be read, kept only while the session slept.
func (idx *Index) clearAsleep(i int, why string) {
	e := &idx.sessions[i]
	if e.Asleep == (Asleep{}) {
		return
	}
	e.Asleep = Asleep{}
	idx.changes = append(idx.changes, change{op: "clear-asleep", session: e.Name, detail: why, level: slog.LevelDebug})
}
