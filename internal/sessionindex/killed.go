package sessionindex

import (
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// KilledFor is how long a killed session is kept, for its user to open again.
const KilledFor = 30 * 24 * time.Hour

// ErrKilled refuses to make an entry of a session a kill has ended: whoever asks
// saw it before it ended, as a poll's listing or an agent's last words can.
var ErrKilled = errors.New("it was killed")

// Killed is a session a kill ended: its entry as it was, and when it was killed.
// It is kept beside the entries and is none of them, so whatever goes through
// those finds the session gone, with nothing to remember.
type Killed struct {
	At    time.Time `json:"at"`
	Entry Entry     `json:"session"`

	kept kept
}

// Past reports whether the session has been kept for as long as one is, at now.
// Both times are the wall clock's, so a clock set back since the kill keeps it for
// longer by as much, and one that was behind at the kill, put right since, for less.
func (k Killed) Past(now time.Time) bool { return now.Sub(k.At) >= KilledFor }

type killedFields Killed

func (k killedFields) times() []time.Time { return []time.Time{k.At, k.Entry.CreatedAt} }

func (k Killed) MarshalJSON() ([]byte, error) { return k.kept.marshal(killedFields(k)) }

// UnmarshalJSON never fails: a record that can't be read, or names no session or
// no time it was killed at, is none, its bytes kept.
func (k *Killed) UnmarshalJSON(data []byte) error {
	fields, unmodelled := readRecord[killedFields](data)
	if fields.Entry.Name == "" || fields.At.IsZero() {
		fields, unmodelled = killedFields{}, kept{unread: string(data)}
	}
	*k = Killed(fields)
	k.kept = unmodelled
	return nil
}

// killedRecords is the index's killed sessions as sessions.json holds them, in
// the order they were killed.
type killedRecords struct {
	list []Killed
	// unread is the whole of a member that is no list, its bytes kept.
	unread string
}

func (r killedRecords) IsZero() bool { return len(r.list) == 0 && r.unread == "" }

func (r killedRecords) MarshalJSON() ([]byte, error) {
	if r.unread != "" {
		return []byte(r.unread), nil
	}
	return json.Marshal(r.list)
}

// UnmarshalJSON never fails, as a Killed's doesn't.
func (r *killedRecords) UnmarshalJSON(data []byte) error {
	*r = killedRecords{}
	if err := json.Unmarshal(data, &r.list); err != nil {
		*r = killedRecords{unread: string(data)}
	}
	return nil
}

// add adds k, beside what can't be read, whose bytes are kept still.
func (r *killedRecords) add(k Killed) {
	if r.unread != "" {
		*r = killedRecords{list: []Killed{{kept: kept{unread: r.unread}}}}
	}
	r.list = append(r.list, k)
}

func (r *killedRecords) remove(i int) { r.list = slices.Delete(r.list, i, i+1) }

func (r killedRecords) indexOf(name string) int {
	return slices.IndexFunc(r.list, func(k Killed) bool { return k.kept.unread == "" && k.Entry.Name == name })
}

// Killed returns a copy of every session killed and kept, in the order they were
// killed, one past its time included. A name is one session's, so a record under
// an entry's name, or an earlier record's, which only another hand leaves, isn't
// among them.
func (idx *Index) Killed() []Killed {
	var killed []Killed
	for i, k := range idx.killed.list {
		if idx.killedAt(k.Entry.Name) == i {
			killed = append(killed, k)
		}
	}
	return killed
}

// LookupKilled returns a copy of the killed session named name.
func (idx *Index) LookupKilled(name string) (Killed, bool) {
	i := idx.killedAt(name)
	if i < 0 {
		return Killed{}, false
	}
	return idx.killed.list[i], true
}

// KilledUnread reports whether the index holds a killed session it can't read,
// and so can't name.
func (idx *Index) KilledUnread() bool {
	return idx.killed.unread != "" || slices.ContainsFunc(idx.killed.list, func(k Killed) bool { return k.kept.unread != "" })
}

// killedAt is where the killed session named name is, and -1 for none.
func (idx *Index) killedAt(name string) int {
	if idx.indexOf(name) >= 0 {
		return -1
	}
	return idx.killed.indexOf(name)
}

// Kill moves the entry of the creation of records from the entries to the killed,
// killed at at, and reports whether that session is kept there now, as one
// another kill moved already is. Nothing Portal keeps beside an entry goes with
// the move. The session has ended, or was asleep: a kill is its only caller,
// which a guard holds to.
func (idx *Index) Kill(of Entry, at time.Time) bool {
	i := idx.indexOf(of.Name)
	if i < 0 {
		return idx.keepsKilled(of)
	}
	e := idx.sessions[i]
	if !e.RecordsCreationOf(of) {
		return false
	}
	idx.sessions = slices.Delete(idx.sessions, i, i+1)
	idx.dropKilled(e.Name)
	k := Killed{At: at.UTC().Round(0), Entry: e}
	idx.killed.add(k)
	idx.changes = append(idx.changes, change{op: "set-killed", session: e.Name, value: k.At.Format(time.RFC3339)})
	return true
}

// keepsKilled reports whether the creation e records is one of the killed.
func (idx *Index) keepsKilled(e Entry) bool {
	k, killed := idx.LookupKilled(e.Name)
	return killed && k.Entry.RecordsCreationOf(e)
}

// killedIs reports whether the session named name killed is the one created at
// created, running pid.
func (idx *Index) killedIs(name string, created time.Time, pid int) bool {
	k, killed := idx.LookupKilled(name)
	return killed && k.Entry.SameCreation(created, pid)
}

// Reopened is the session's entry as Reopen leaves it: owed a restore, and
// asleep since it was killed as one snoozed is, so an open cut short leaves it
// where only another open brings it back.
func (k Killed) Reopened() Entry {
	e := k.Entry
	e.Owed, e.Asleep = true, Asleep{At: k.At, By: AsleepBySnooze}
	return e
}

// Reopen moves the killed session k, as it was read, back to the entries,
// reporting false, with nothing changed, once it is killed no longer. Its only
// caller is restore, for a user who opened it, which a guard holds to.
func (idx *Index) Reopen(k Killed) bool {
	i := idx.killedAt(k.Entry.Name)
	if i < 0 || !idx.killed.list[i].At.Equal(k.At) {
		return false
	}
	reopened := idx.killed.list[i].Reopened()
	idx.killed.remove(i)
	idx.sessions = append(idx.sessions, reopened)
	idx.changes = append(idx.changes, change{op: "clear-killed", session: reopened.Name, detail: "it was opened"})
	return true
}

// DeleteKilled removes the session named name killed at at, for good, and reports
// whether it did: one opened since, or killed again, is another's. Its callers
// are the user's own delete and the daemon's, once its time is up, which a guard
// holds to.
func (idx *Index) DeleteKilled(name string, at time.Time) bool {
	i := idx.killedAt(name)
	if i < 0 || !idx.killed.list[i].At.Equal(at) {
		return false
	}
	idx.killed.remove(i)
	idx.changes = append(idx.changes, change{op: "rm-killed", session: name})
	return true
}

// dropKilled drops any killed session named name, another having its name now.
func (idx *Index) dropKilled(name string) {
	i := idx.killed.indexOf(name)
	if i < 0 {
		return
	}
	idx.killed.remove(i)
	idx.changes = append(idx.changes, change{op: "rm-killed", session: name, detail: "another session has its name"})
}
