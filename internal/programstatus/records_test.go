package programstatus_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/programstatus"
)

var start = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)

// recorded applies reports, one a second from start, to a terminal that holds
// none.
func recorded(reports ...programstatus.Report) programstatus.Records {
	var r programstatus.Records
	for i, report := range reports {
		r.Apply(report, second(i))
	}
	return r
}

func second(n int) time.Time { return start.Add(time.Duration(n) * time.Second) }

// root is r's root record, zero with none.
func root(r programstatus.Records) programstatus.Record {
	for _, held := range r {
		if held.ID == "" {
			return held
		}
	}
	return programstatus.Record{}
}

// assertHolds holds r to one record in each of want, and no other.
func assertHolds(t *testing.T, r programstatus.Records, want ...programstatus.State) {
	t.Helper()
	var got []programstatus.State
	for _, held := range r {
		got = append(got, held.State)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("records in %v are held, want %v", got, want)
	}
}

// assertRoot holds r to a root record in state since the second it was reported.
func assertRoot(t *testing.T, r programstatus.Records, state programstatus.State, since int) {
	t.Helper()
	if root := root(r); root.State != state || !root.Since.Equal(second(since)) {
		t.Errorf("the root record = %+v, want %s since %v", root, state, second(since))
	}
}

func TestRecordsHoldTheLastStateOfEach(t *testing.T) {
	r := recorded(report(programstatus.Working, ""), report(programstatus.Blocked, "a"), report(programstatus.Done, ""))

	assertHolds(t, r, programstatus.Done, programstatus.Blocked)
	assertRoot(t, r, programstatus.Done, 2)
	if root := root(recorded(report(programstatus.Blocked, "a"))); root != (programstatus.Record{}) {
		t.Errorf("the root record of a terminal with a child alone = %+v, want none", root)
	}
}

// What is written of a record holds no word of its id, and still tells what it
// stands beneath.
func TestRecordsHashEachSegmentOfAnID(t *testing.T) {
	r := recorded(report(programstatus.Working, "deploy"), report(programstatus.Working, "deploy/api/deploy"))
	parent, child := r[0].ID, strings.Split(r[1].ID, "/")
	if len(child) != 3 || child[0] != parent || child[2] != parent || child[1] == parent {
		t.Errorf("the ids are held as %q and %q, want each segment hashed alone, alike for the same word", parent, child)
	}
	if held, err := json.Marshal(r); err != nil || strings.Contains(string(held), "deploy") || strings.Contains(string(held), "api") {
		t.Errorf("Marshal = %s, %v; want no word of an id in it", held, err)
	}
}

func TestRecordsClear(t *testing.T) {
	held := []programstatus.Report{
		report(programstatus.Idle, ""), report(programstatus.Working, "a"), report(programstatus.Blocked, "a/b"),
		report(programstatus.Done, "a/b/c"), report(programstatus.Error, "ab"),
	}
	for _, tt := range []struct {
		name, id string
		want     []programstatus.State
	}{
		{"everything, naming none", "", nil},
		{"one record and every one beneath it", "a", []programstatus.State{programstatus.Idle, programstatus.Error}},
		{"a record with a parent, which stays", "a/b", []programstatus.State{programstatus.Idle, programstatus.Working, programstatus.Error}},
		{"what stands beneath a record never reported", "a/b/c/d", []programstatus.State{programstatus.Idle, programstatus.Working, programstatus.Blocked, programstatus.Done, programstatus.Error}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := recorded(held...)
			r.Apply(report(programstatus.Clear, tt.id), start)
			assertHolds(t, r, tt.want...)
		})
	}
}

// Records are read back as they were, so what they held goes on as it would have.
func TestRecordsReadBackFromJSON(t *testing.T) {
	want := recorded(report(programstatus.Done, ""), report(programstatus.Working, "a/b"), report(programstatus.Blocked, "ab"), report(programstatus.Idle, "c"))
	want.GiveWay(second(3))
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var got programstatus.Records
	if err := json.Unmarshal(data, &got); err != nil || !slices.Equal(got, want) {
		t.Errorf("Unmarshal(%s) = %+v, %v; want %+v", data, got, err, want)
	}
	for _, unknown := range []string{"", "napping", "State(9)"} {
		if err := json.Unmarshal(fmt.Appendf(nil, `[{"state":%q}]`, unknown), &got); err == nil {
			t.Errorf("a record in the state %q was read, want an error", unknown)
		}
	}
}

// A terminal keeps 256 records, so what stands beyond them shows only in which
// are gone.
func TestRecordsGrowNoLargerThanATerminalHolds(t *testing.T) {
	r := recorded(report(programstatus.Blocked, "first"), report(programstatus.Working, "second"), report(programstatus.Error, "third"))
	more := func(n int, prefix string) {
		for i := range n {
			r.Apply(report(programstatus.Idle, fmt.Sprint(prefix, i)), start.Add(time.Hour))
		}
	}
	assert := func(want ...programstatus.State) {
		t.Helper()
		assertHolds(t, r, append(want, slices.Repeat([]programstatus.State{programstatus.Idle}, 256-len(want))...)...)
	}
	more(253, "n")
	assert(programstatus.Blocked, programstatus.Working, programstatus.Error)

	r.Apply(report(programstatus.Blocked, "first"), start.Add(time.Minute))
	more(1, "one-more")
	assert(programstatus.Blocked, programstatus.Error)

	more(5000, "flood")
	assert()
}

// A file read may hold more than any terminal would.
func TestRecordsOfTooManyGrowNoFurther(t *testing.T) {
	r := make(programstatus.Records, 300)
	for i := range 10 {
		r.Apply(report(programstatus.Idle, fmt.Sprint(i)), second(i))
	}
	if len(r) > 300 {
		t.Errorf("300 records grew to %d with 10 more reported, want no more", len(r))
	}
}

func TestRecordsKeepWhenEachStateBegan(t *testing.T) {
	r := recorded(report(programstatus.Working, ""), report(programstatus.Working, "a"), report(programstatus.Working, ""))
	assertRoot(t, r, programstatus.Working, 0)
	if at := root(r).At; !at.Equal(second(2)) {
		t.Errorf("it was last reported at %v, want %v", at, second(2))
	}

	r.Apply(report(programstatus.Idle, ""), second(60))
	r.Apply(report(programstatus.Working, ""), second(120))
	assertRoot(t, r, programstatus.Working, 120)
}

func TestRecordsTakeEachEndForANewOne(t *testing.T) {
	for _, ended := range []programstatus.State{programstatus.Done, programstatus.Error} {
		assertRoot(t, recorded(report(ended, ""), report(ended, "")), ended, 1)
	}
}

// What says nothing new is worth no write.
func TestRecordsTellWhatIsNew(t *testing.T) {
	r := recorded(report(programstatus.Working, ""), report(programstatus.Done, "a"))
	for _, tt := range []struct {
		name string
		programstatus.Report
		want bool
	}{
		{"a state said again", report(programstatus.Working, ""), false},
		{"done said again", report(programstatus.Done, "a"), true},
		{"another state", report(programstatus.Error, "a"), true},
		{"an error said again", report(programstatus.Error, "a"), true},
		{"another record", report(programstatus.Working, "b"), true},
		{"a clear of one held", report(programstatus.Clear, "b"), true},
		{"a clear of one not held", report(programstatus.Clear, "b"), false},
		{"a clear of all", report(programstatus.Clear, ""), true},
		{"a clear of none", report(programstatus.Clear, ""), false},
	} {
		if got := r.Apply(tt.Report, second(60)); got != tt.want {
			t.Errorf("Apply of %s = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestRecordsGiveWay(t *testing.T) {
	t.Run("the first program takes all but what it finished and what stopped it", func(t *testing.T) {
		r := recorded(report(programstatus.Working, "a"), report(programstatus.Blocked, "b"), report(programstatus.Done, "c"), report(programstatus.Error, "d"), report(programstatus.Idle, "e"))
		r.GiveWay(second(4))

		assertHolds(t, r, programstatus.Done, programstatus.Error, programstatus.Idle)
		if len(r) != 3 || !r[0].Left || !r[1].Left || r[2].Left {
			t.Fatalf("held %+v, want what was done and what failed alone left by the program before", r)
		}
		if finished, failed := r[0].Since, r[1].Since; !finished.Equal(second(2)) || !failed.Equal(second(3)) {
			t.Errorf("it finished at %v and failed at %v, want %v and %v as before", finished, failed, second(2), second(3))
		}
	})

	t.Run("what both said began with the second, however often that says it", func(t *testing.T) {
		r := recorded(report(programstatus.Working, ""), report(programstatus.Working, ""), report(programstatus.Working, ""))
		r.GiveWay(second(1))
		assertRoot(t, r, programstatus.Working, 1)
	})

	for _, ended := range []programstatus.State{programstatus.Done, programstatus.Error} {
		t.Run("how the second's work ended is its own, though the first's ended so too, in "+ended.String(), func(t *testing.T) {
			r := recorded(report(ended, ""), report(ended, ""))
			r.GiveWay(second(1))
			if root := root(r); root.Left || !root.Since.Equal(second(1)) {
				t.Errorf("the root record = %+v, want the second's own, of %v", root, second(1))
			}
		})
	}
}

func TestRecordsResume(t *testing.T) {
	left := recorded(report(programstatus.Done, ""), report(programstatus.Error, "x"), report(programstatus.Working, "y")).Ending()
	t.Run("what the program had said stands beside what the other finished, but for one of its own id", func(t *testing.T) {
		r := slices.Clone(left)
		r.Resume(recorded(report(programstatus.Working, ""), report(programstatus.Blocked, "a")))

		assertHolds(t, r, programstatus.Working, programstatus.Blocked, programstatus.Error)
		assertRoot(t, r, programstatus.Working, 0)
		if x := r[2]; !x.Left {
			t.Errorf("the other's = %+v, want it left", x)
		}
	})

	t.Run("with what it has said since", func(t *testing.T) {
		r := recorded(report(programstatus.Idle, "z"), report(programstatus.Blocked, "a"), report(programstatus.Idle, "b"))
		r.Resume(recorded(report(programstatus.Working, "a")))
		assertHolds(t, r, programstatus.Blocked, programstatus.Idle, programstatus.Idle)
	})

	t.Run("and no more of them than a terminal keeps", func(t *testing.T) {
		var other, own programstatus.Records
		for i := range 256 {
			other.Apply(report(programstatus.Done, fmt.Sprint("other", i)), second(i))
			own.Apply(report(programstatus.Working, fmt.Sprint("own", i)), second(i))
		}
		r := other.Ending()
		r.Resume(own)
		if len(r) != 256 || slices.ContainsFunc(r, func(held programstatus.Record) bool { return held.Left }) {
			t.Errorf("held %d, want the program's own 256 alone", len(r))
		}
	})
}

// Records replayed on a plain map keep in step with what Records holds.
func FuzzRecords(f *testing.F) {
	f.Add([]byte{1, 0, 2, 1, 3, 2, 6, 1, 1, 3})
	ids := []string{"", "a", "a/b", "a/b/c", "a-b", "a0", "ab", "b"}
	f.Fuzz(func(t *testing.T, p []byte) {
		var r programstatus.Records
		want := map[string]programstatus.State{}
		for i := 0; i+1 < len(p); i += 2 {
			state, id := programstatus.Idle+programstatus.State(p[i]%6), ids[int(p[i+1])%len(ids)]
			r.Apply(report(state, id), start.Add(time.Duration(i)))
			if state != programstatus.Clear {
				want[id] = state
				continue
			}
			for held := range want {
				if id == "" || held == id || strings.HasPrefix(held, id+"/") {
					delete(want, held)
				}
			}
		}
		assertHolds(t, r, slices.Collect(maps.Values(want))...)
		if root := root(r); root.State != want[""] {
			t.Errorf("the root record = %+v, want its state %v", root, want[""])
		}
	})
}
