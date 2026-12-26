package programstatus_test

import (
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
func recorded(reports ...programstatus.Report) *programstatus.Records {
	var r programstatus.Records
	for i, report := range reports {
		r.Apply(report, start.Add(time.Duration(i)*time.Second))
	}
	return &r
}

// assertHolds holds r to records in each of want and in no other state.
func assertHolds(t *testing.T, r *programstatus.Records, want ...programstatus.State) {
	t.Helper()
	for state := programstatus.Idle; state <= programstatus.Clear; state++ {
		if got := r.Holds(state); got != slices.Contains(want, state) {
			t.Errorf("Holds(%s) = %v, want %v", state, got, !got)
		}
	}
}

func TestRecordsHoldTheLastStateOfEach(t *testing.T) {
	r := recorded(report(programstatus.Working, ""), report(programstatus.Blocked, "a"), report(programstatus.Done, ""))

	assertHolds(t, r, programstatus.Done, programstatus.Blocked)
	if root, ok := r.Root(); !ok || root != programstatus.Done {
		t.Errorf("Root = %v, %v; want done", root, ok)
	}
	if root, ok := recorded(report(programstatus.Blocked, "a")).Root(); ok {
		t.Errorf("Root of a terminal with a child alone = %v, want none", root)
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

// A terminal keeps 256 records, so what stands beyond them shows only in which
// are gone.
func TestRecordsGrowNoLargerThanATerminalHolds(t *testing.T) {
	r := recorded(report(programstatus.Blocked, "first"), report(programstatus.Working, "second"), report(programstatus.Error, "third"))
	more := func(n int, prefix string) {
		for i := range n {
			r.Apply(report(programstatus.Idle, fmt.Sprint(prefix, i)), start.Add(time.Hour))
		}
	}
	more(253, "n")
	assertHolds(t, r, programstatus.Blocked, programstatus.Working, programstatus.Error, programstatus.Idle)

	r.Apply(report(programstatus.Blocked, "first"), start.Add(time.Minute))
	more(1, "one-more")
	assertHolds(t, r, programstatus.Blocked, programstatus.Error, programstatus.Idle)

	more(5000, "flood")
	assertHolds(t, r, programstatus.Idle)
}

func TestRecordsForgetBefore(t *testing.T) {
	r := recorded(report(programstatus.Working, "a"), report(programstatus.Blocked, "b"), report(programstatus.Done, ""), report(programstatus.Idle, "a"))
	r.ForgetBefore(start.Add(2 * time.Second))

	assertHolds(t, r, programstatus.Done, programstatus.Idle)
	r.ForgetBefore(start.Add(time.Hour))
	assertHolds(t, r)
	if root, ok := r.Root(); ok {
		t.Errorf("Root = %v once every record is forgotten, want none", root)
	}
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
		assertHolds(t, &r, slices.Collect(maps.Values(want))...)
		if root, ok := r.Root(); root != want[""] || ok != (want[""] != 0) {
			t.Errorf("Root = %v, %v; want %v", root, ok, want[""])
		}
	})
}
