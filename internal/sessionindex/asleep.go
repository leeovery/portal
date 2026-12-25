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
}

// AsleepBy is what left a session asleep.
type AsleepBy string

const (
	// AsleepBySnooze is a snooze, which ended the session at the user's word.
	AsleepBySnooze AsleepBy = "snooze"
	// AsleepByStop is a restart, a logout or a crash, which ended the session
	// with no one asking it to.
	AsleepByStop AsleepBy = "stop"
)

// Snoozed reports whether a snooze left the entry's session asleep, or is
// about to end it.
func (e Entry) Snoozed() bool { return e.Asleep.By == AsleepBySnooze }

// Owe marks the session's entry owed a restore, its session stopped at at,
// and reports whether that changed it. It changes only an entry the session
// has. One asleep already stays as it was left, however many stops it sleeps
// through. Its callers are restore, with no saver running to see a session
// end, and the saver, with a mass of them going at once, which a guard holds
// to.
func (idx *Index) Owe(name string, at time.Time) bool {
	i := idx.indexOf(name)
	if i < 0 {
		return false
	}
	owed := idx.owe(i, "")
	if idx.sessions[i].Asleep != (Asleep{}) {
		return owed
	}
	idx.setAsleep(i, at, AsleepByStop)
	return true
}

// Snooze marks the entry of the session created at created, running pid, owed
// a restore and snoozed at at, reporting false, with nothing changed, for a
// session whose own entry the index doesn't hold. It is made before the
// session is ended, and stands from then: no claim of that session and no
// helper of its repays it, since either may speak of the session as it was
// before it ended. Only Unsnooze, or the session made again, takes it back.
// The snooze is its only caller, which a guard holds to.
func (idx *Index) Snooze(name string, created time.Time, pid int, at time.Time) bool {
	i := idx.indexOf(name)
	if i < 0 || !idx.sessions[i].SameCreation(created, pid) {
		return false
	}
	idx.owe(i, snoozing)
	idx.setAsleep(i, at, AsleepBySnooze)
	return true
}

// Unsnooze takes back the snooze of the session created at created, running
// pid, which didn't end it, and with it the restore it was owed, unless rule
// reads that restore as unfinished for another reason. It changes nothing
// while rule reads the snooze as under way, its kill able to land yet, and
// reports whether it took anything back. Its callers have asked the session
// since, which a guard holds to.
func (idx *Index) Unsnooze(name string, created time.Time, pid int, rule Rule) bool {
	i := idx.indexOf(name)
	if i < 0 || !idx.sessions[i].Snoozed() || !idx.sessions[i].SameCreation(created, pid) || rule.snoozeUnderWay(name) {
		return false
	}
	idx.clearAsleep(i, snoozeOutlasted)
	if !rule.restoreUnfinished(name) {
		idx.repay(i, liveAgain)
	}
	return true
}

func (idx *Index) setAsleep(i int, at time.Time, by AsleepBy) {
	e := &idx.sessions[i]
	e.Asleep = Asleep{At: at.UTC().Round(0), By: by}
	idx.changes = append(idx.changes, change{op: "set-asleep", session: e.Name, value: e.Asleep.At.Format(time.RFC3339), detail: string(by)})
}

// clearAsleep forgets when the entry at i was left asleep, its session live.
func (idx *Index) clearAsleep(i int, why string) {
	e := &idx.sessions[i]
	if e.Asleep == (Asleep{}) {
		return
	}
	e.Asleep = Asleep{}
	idx.changes = append(idx.changes, change{op: "clear-asleep", session: e.Name, detail: why, level: slog.LevelDebug})
}
