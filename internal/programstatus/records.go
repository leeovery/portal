package programstatus

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
)

// maxRecords is how many records a terminal keeps. A report that would make
// one more takes the place of the one reported on longest ago.
const maxRecords = 256

// Record is what a program last reported under one id.
type Record struct {
	// ID is the report's with each segment hashed: it stands beneath the records
	// it did, and holds no word of the program's. Empty is the root record.
	ID    string `json:"id"`
	State State  `json:"state"`
	// Since is when it came to be in State, and At when it was last reported. They
	// are alike for a State that Ended, each report of which is a new end.
	Since time.Time `json:"since"`
	At    time.Time `json:"at"`
	// Left is set on how a program's work ended once another reports.
	Left bool `json:"left,omitzero"`
}

// Records is what the reports heard so far leave a terminal holding: the last
// under each id. No call does more than pass over them once or twice, so a
// program printing reports without end can't make a reader of them fall behind.
type Records []Record

// Apply takes a report: it replaces the record the report names, or clears it
// and every one beneath it. It is false when that changes no more than an At.
func (r *Records) Apply(report Report, heard time.Time) bool {
	id, heard := hashed(report.ID), heard.Round(0).UTC()
	if report.State == Clear {
		before := len(*r)
		// Segments hash to one length, so an id begins itself and those beneath it
		// alone, and the root's begins them all.
		*r = slices.DeleteFunc(*r, func(held Record) bool { return strings.HasPrefix(held.ID, id) })
		return len(*r) < before
	}
	said := Record{ID: id, State: report.State, Since: heard, At: heard}
	i := slices.IndexFunc(*r, func(held Record) bool { return held.ID == id })
	again := i >= 0 && (*r)[i].State == said.State && !said.State.Ended()
	if again {
		said.Since = (*r)[i].Since
	}
	switch {
	case i >= 0:
		(*r)[i] = said
	case len(*r) >= maxRecords:
		(*r)[r.oldest()] = said
	default:
		*r = append(*r, said)
	}
	return !again
}

func (r *Records) oldest() int {
	oldest := 0
	for i, held := range *r {
		if held.At.Before((*r)[oldest].At) {
			oldest = i
		}
	}
	return oldest
}

// GiveWay hands the terminal to a program whose reports are those from at on.
// The one before it takes all it said but how its work ended, and what the two
// have both said began with the second.
func (r *Records) GiveWay(at time.Time) {
	at = at.Round(0).UTC()
	*r = slices.DeleteFunc(*r, func(held Record) bool { return !held.State.Ended() && held.At.Before(at) })
	for i := range *r {
		switch held := &(*r)[i]; {
		case held.At.Before(at):
			held.Left = true
		case held.Since.Before(at):
			held.Since = at
		}
	}
}

// Ending is all that r leaves another program that has the terminal: how its
// work ended.
func (r Records) Ending() Records {
	var ending Records
	for _, held := range r {
		if held.State.Ended() {
			held.Left = true
			ending = append(ending, held)
		}
	}
	return ending
}

// Resume has the terminal go back to a program that had it before, spoken being
// what it has said, each report made since it took it back among them. What
// another left stands beside that, but where the two are of one id.
func (r *Records) Resume(spoken Records) {
	resumed := slices.Clone(spoken)
	for _, held := range *r {
		i := slices.IndexFunc(resumed, func(said Record) bool { return said.ID == held.ID })
		switch {
		case i >= 0 && !held.Left && held.At.After(resumed[i].At):
			resumed[i] = held
		case i < 0 && len(resumed) < maxRecords:
			resumed = append(resumed, held)
		}
	}
	*r = resumed
}

// hashed is id with each segment hashed.
func hashed(id string) string {
	if id == "" {
		return ""
	}
	segments := strings.Split(id, "/")
	for i, segment := range segments {
		sum := sha256.Sum256([]byte(segment))
		segments[i] = hex.EncodeToString(sum[:8])
	}
	return strings.Join(segments, "/")
}

func (s State) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// UnmarshalText refuses a state unknown here.
func (s *State) UnmarshalText(text []byte) error {
	if *s = stateOf(text); *s == 0 {
		return fmt.Errorf("%q is no state of a program", text)
	}
	return nil
}
