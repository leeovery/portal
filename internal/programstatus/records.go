package programstatus

import (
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
	// held is how many records are in each state.
	held [Clear]int
}

type record struct {
	id    string
	state State
	// at is when it was last reported, in nanoseconds since the epoch.
	at int64
}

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
		r.held[r.records[i].state]--
		r.records[i].state, r.records[i].at = report.State, at
		r.held[report.State]++
		return
	}
	if len(r.records) == maxRecords {
		oldest := r.oldest()
		r.drop(oldest, oldest+1)
		if oldest < i {
			i--
		}
	}
	r.records = slices.Insert(r.records, i, record{id: report.ID, state: report.State, at: at})
	r.held[report.State]++
}

func (r *Records) clear(id string) {
	if id == "" {
		*r = Records{}
		return
	}
	// The slash that begins what is beneath id is followed, in order, by 0.
	from, _ := slices.BinarySearchFunc(r.records, id+"/", compareID)
	to, _ := slices.BinarySearchFunc(r.records, id+"0", compareID)
	r.drop(from, to)
	if i, held := slices.BinarySearchFunc(r.records, id, compareID); held {
		r.drop(i, i+1)
	}
}

func (r *Records) drop(from, to int) {
	for _, dropped := range r.records[from:to] {
		r.held[dropped.state]--
	}
	r.records = slices.Delete(r.records, from, to)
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

// ForgetBefore drops every record last reported before at.
func (r *Records) ForgetBefore(at time.Time) {
	r.records = slices.DeleteFunc(r.records, func(held record) bool {
		before := held.at < at.UnixNano()
		if before {
			r.held[held.state]--
		}
		return before
	})
}

// Root is the state of the root record, false with none.
func (r *Records) Root() (State, bool) {
	if len(r.records) == 0 || r.records[0].id != "" {
		return 0, false
	}
	return r.records[0].state, true
}

// Holds reports whether any record, the root's among them, is in state.
func (r *Records) Holds(state State) bool { return state < Clear && r.held[state] > 0 }
