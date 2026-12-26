package programstatus

import (
	"iter"
	"slices"
	"strings"
	"time"
)

// maxRecords is how many records a terminal keeps. A report that would make
// one more takes the place of the one reported on longest ago.
const maxRecords = 256

// Records is what the reports heard so far leave a terminal holding: the last
// state reported under each id. The zero value holds none. No call does more
// than pass over the records once, so a program printing reports without end
// can't make a reader of them fall behind.
type Records struct {
	// records is in id order, so the records beneath one stand together.
	records []record
}

type record struct {
	id    string
	state State
	// since is when it came to be in state, and at when it was last reported, in
	// nanoseconds since the epoch.
	since, at int64
}

// Held is a record as Records holds it, without its id.
type Held struct {
	State State
	// Since is when it came to be in State: reported in it again, it keeps it.
	Since time.Time
}

func (r record) held() Held { return Held{State: r.state, Since: time.Unix(0, r.since).UTC()} }

func compareID(r record, id string) int { return strings.Compare(r.id, id) }

// Apply takes a report: it replaces the record the report names, or clears it
// and every one beneath it.
func (r *Records) Apply(report Report, heard time.Time) {
	at := heard.UnixNano()
	if report.State == Clear {
		r.clear(report.ID)
		return
	}
	i, held := slices.BinarySearchFunc(r.records, report.ID, compareID)
	if held {
		if r.records[i].at = at; r.records[i].state != report.State {
			r.records[i].state, r.records[i].since = report.State, at
		}
		return
	}
	if len(r.records) == maxRecords {
		oldest := r.oldest()
		r.records = slices.Delete(r.records, oldest, oldest+1)
		if oldest < i {
			i--
		}
	}
	r.records = slices.Insert(r.records, i, record{id: report.ID, state: report.State, since: at, at: at})
}

func (r *Records) clear(id string) {
	if id == "" {
		*r = Records{}
		return
	}
	// The slash that begins what is beneath id is followed, in order, by 0.
	from, _ := slices.BinarySearchFunc(r.records, id+"/", compareID)
	to, _ := slices.BinarySearchFunc(r.records, id+"0", compareID)
	r.records = slices.Delete(r.records, from, to)
	if i, held := slices.BinarySearchFunc(r.records, id, compareID); held {
		r.records = slices.Delete(r.records, i, i+1)
	}
}

func (r *Records) oldest() int {
	oldest, at := 0, r.records[0].at
	for i := range r.records {
		if r.records[i].at < at {
			oldest, at = i, r.records[i].at
		}
	}
	return oldest
}

// ForgetBefore leaves the records as the reports from at on would have: it
// drops each last reported before then, and one reported since in a state it was
// in already came to be so with that report.
func (r *Records) ForgetBefore(at time.Time) {
	from := at.UnixNano()
	r.records = slices.DeleteFunc(r.records, func(held record) bool { return held.at < from })
	for i := range r.records {
		if held := &r.records[i]; held.since < from {
			held.since = held.at
		}
	}
}

// Root is the root record, the program's own, false with none.
func (r *Records) Root() (Held, bool) {
	if len(r.records) == 0 || r.records[0].id != "" {
		return Held{}, false
	}
	return r.records[0].held(), true
}

// All is every record, the root's among them.
func (r *Records) All() iter.Seq[Held] {
	return func(yield func(Held) bool) {
		for _, held := range r.records {
			if !yield(held.held()) {
				return
			}
		}
	}
}
