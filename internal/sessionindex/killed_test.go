package sessionindex_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
)

var killedAt = thisBoot.Add(5 * time.Hour)

// killedIndex is an index holding a, killed at killedAt, and b, saved.
func killedIndex(t *testing.T) sessionindex.Index {
	t.Helper()
	idx := sessionindex.IndexOf([]sessionindex.Entry{keeping(liveCreation, 4242), {Name: "b", CreatedAt: liveCreation, PID: 7}})
	if !idx.Kill(keeping(liveCreation, 4242), killedAt) {
		t.Fatal("Kill = false, want a kept")
	}
	return idx
}

func killedNames(idx sessionindex.Index) []string {
	var names []string
	for _, k := range idx.Killed() {
		names = append(names, k.Entry.Name)
	}
	return names
}

// assertKilled asserts the one killed session of idx is want, killed at at, and
// that idx has no entry for it.
func assertKilled(t *testing.T, idx sessionindex.Index, want sessionindex.Entry, at time.Time) {
	t.Helper()
	k, ok := idx.LookupKilled(want.Name)
	if !ok || !sameEntry(k.Entry, want) || !k.At.Equal(at) {
		t.Errorf("killed %s = %+v, %v; want %+v at %v", want.Name, k, ok, want, at)
	}
	if e, held := idx.Lookup(want.Name); held {
		t.Errorf("the entries still hold %+v", e)
	}
}

func TestKill_MovesTheEntryOutOfTheEntries(t *testing.T) {
	t.Run("whole, but for being saved among them", func(t *testing.T) {
		idx := killedIndex(t)

		assertKilled(t, idx, keeping(liveCreation, 4242), killedAt)
		if got := idx.Entries(); len(got) != 1 || got[0].Name != "b" || idx.Len() != 1 {
			t.Errorf("sessions = %+v, want b alone", got)
		}
	})

	t.Run("and one another kill has moved already is kept still, since the first", func(t *testing.T) {
		idx := killedIndex(t)
		if !idx.Kill(keeping(liveCreation, 4242), killedAt.Add(time.Hour)) {
			t.Error("Kill = false, want it said to be kept")
		}
		assertKilled(t, idx, keeping(liveCreation, 4242), killedAt)
	})

	t.Run("but not another creation's, nor one it holds nothing of", func(t *testing.T) {
		held := keeping(liveCreation, 4242)
		idx := sessionindex.IndexOf([]sessionindex.Entry{held})
		for _, of := range []sessionindex.Entry{keeping(earlierThisBoot, 1717), {Name: "absent", CreatedAt: liveCreation, PID: 4242}, {Name: "absent"}} {
			if idx.Kill(of, killedAt) {
				t.Errorf("Kill(%+v) = true, want false", of)
			}
		}
		if len(idx.Killed()) != 0 || !sameEntries(idx.Entries(), []sessionindex.Entry{held}) {
			t.Errorf("killed %v, sessions %+v; want nothing changed", killedNames(idx), idx.Entries())
		}
	})
}

// Whatever saw the session before it was killed would make it again.
func TestClaim_OfWhatAKillEndedIsRefused(t *testing.T) {
	for name, pid := range map[string]int{"with its process": 4242, "with none reported": 0} {
		t.Run(name, func(t *testing.T) {
			idx := killedIndex(t)

			changed, err := idx.Claim("a", "/a", liveCreation, pid, ruleRestoring())

			if changed || !errors.Is(err, sessionindex.ErrKilled) {
				t.Errorf("Claim = %v, %v; want it refused with ErrKilled", changed, err)
			}
			assertKilled(t, idx, keeping(liveCreation, 4242), killedAt)
		})
	}

	t.Run("nor does a label make it an entry", func(t *testing.T) {
		idx := killedIndex(t)
		if err := idx.SetLabel("a", "New"); !errors.Is(err, sessionindex.ErrKilled) {
			t.Errorf("SetLabel = %v, want ErrKilled", err)
		}
		if err := idx.SetLabel("a", ""); err != nil {
			t.Errorf("SetLabel of none = %v, want nil: there is nothing to clear", err)
		}
		assertKilled(t, idx, keeping(liveCreation, 4242), killedAt)
	})
}

func TestReopen(t *testing.T) {
	t.Run("the entry is back as it was, owed, and asleep since it was killed", func(t *testing.T) {
		idx := killedIndex(t)
		k, _ := idx.LookupKilled("a")

		if !idx.Reopen(k) {
			t.Fatal("Reopen = false")
		}

		want := asleepBy(keeping(liveCreation, 4242), sessionindex.AsleepBySnooze, killedAt)
		if e, _ := idx.Lookup("a"); !sameEntry(e, want) || !sameEntry(k.Reopened(), want) {
			t.Errorf("the entry is %+v, and was told of as %+v; want %+v", e, k.Reopened(), want)
		}
		if len(idx.Killed()) != 0 {
			t.Errorf("killed = %v, want none left", killedNames(idx))
		}
	})

	t.Run("one opened, or killed again, since it was read is left as it is", func(t *testing.T) {
		idx := killedIndex(t)
		k, _ := idx.LookupKilled("a")
		idx.Reopen(k)
		if idx.Reopen(k) {
			t.Error("Reopen = true of one opened already")
		}

		idx.Kill(k.Entry, killedAt.Add(time.Hour))
		if idx.Reopen(k) {
			t.Error("Reopen = true of one killed again")
		}
		if got := killedNames(idx); !slices.Equal(got, []string{"a"}) {
			t.Errorf("killed = %v, want a", got)
		}
	})
}

func TestDeleteKilled(t *testing.T) {
	idx := killedIndex(t)
	if idx.DeleteKilled("a", killedAt.Add(-time.Hour)) || idx.DeleteKilled("b", killedAt) {
		t.Error("it deleted one killed at another time, or never")
	}
	assertKilled(t, idx, keeping(liveCreation, 4242), killedAt)

	if !idx.DeleteKilled("a", killedAt) || len(idx.Killed()) != 0 {
		t.Errorf("killed = %v, want a deleted", killedNames(idx))
	}
	if idx.Len() != 1 {
		t.Errorf("sessions = %+v, want b left", idx.Entries())
	}
}

func TestKilled_Past(t *testing.T) {
	week := 7 * 24 * time.Hour
	for _, tc := range []struct {
		name string
		now  time.Time
		want bool
	}{
		{"as it is killed", killedAt, false},
		{"a moment short of a week on", killedAt.Add(week - time.Nanosecond), false},
		{"a week on", killedAt.Add(week), true},
		{"by a clock set back to before it", killedAt.Add(-30 * 24 * time.Hour), false},
	} {
		if got := (sessionindex.Killed{At: killedAt}).Past(tc.now); got != tc.want {
			t.Errorf("%s: Past = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// What an entry owned goes only with what drops it: a move drops nothing.
func TestUpdate_OutcomeOfTheKilled(t *testing.T) {
	a := keeping(liveCreation, 4242)
	for _, tc := range []struct {
		name              string
		fn                func(*testing.T, *sessionindex.Index)
		removed, replaced []sessionindex.Entry
		sessions, killed  []string
	}{
		{
			name:   "a kill drops nothing",
			fn:     func(_ *testing.T, idx *sessionindex.Index) { idx.Kill(sessionindex.Entry{Name: "b"}, killedAt) },
			killed: []string{"a", "b"},
		},
		{
			name: "nor does an open",
			fn: func(_ *testing.T, idx *sessionindex.Index) {
				k, _ := idx.LookupKilled("a")
				idx.Reopen(k)
			},
			sessions: []string{"b", "a"},
		},
		{
			name:     "a delete drops what it deleted",
			fn:       func(_ *testing.T, idx *sessionindex.Index) { idx.DeleteKilled("a", killedAt) },
			removed:  []sessionindex.Entry{a},
			sessions: []string{"b"},
		},
		{
			name: "a claim by a new session of the name drops the one killed under it",
			fn: func(t *testing.T, idx *sessionindex.Index) {
				claimFor(t, idx, "a", "/new", liveCreation.Add(time.Hour), 4343)
			},
			replaced: []sessionindex.Entry{a},
			sessions: []string{"b", "a"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			seedIndex(t, dir, a, sessionindex.Entry{Name: "b"})
			change(t, dir, func(idx *sessionindex.Index) { idx.Kill(a, killedAt) })

			outcome, err := sessionindex.Update(dir, "cli", func(idx *sessionindex.Index) error { tc.fn(t, idx); return nil })
			if err != nil {
				t.Fatalf("Update: %v", err)
			}

			if !sameEntries(outcome.Removed, tc.removed) || !sameEntries(outcome.Replaced, tc.replaced) {
				t.Errorf("outcome = %+v, want %+v removed and %+v replaced", outcome, tc.removed, tc.replaced)
			}
			idx, err := sessionindex.Read(dir)
			if err != nil {
				t.Fatal(err)
			}
			var sessions []string
			for _, e := range idx.Entries() {
				sessions = append(sessions, e.Name)
			}
			if killed := killedNames(idx); !slices.Equal(sessions, tc.sessions) || !slices.Equal(killed, tc.killed) {
				t.Errorf("sessions %v and killed %v, want %v and %v", sessions, killed, tc.sessions, tc.killed)
			}
		})
	}
}

func TestKilled_IsKeptInTheFileBesideTheSessions(t *testing.T) {
	dir := t.TempDir()
	writeIndex(t, dir, `{"version":2,"sessions":[{"name":"a","label":"A","future":[1]},{"name":"b"}]}`)

	change(t, dir, func(idx *sessionindex.Index) { idx.Kill(sessionindex.Entry{Name: "a"}, killedAt) })

	raw := members(t, readFile(t, dir))
	assertSameJSON(t, raw["killed"], `[{"at":"2026-11-04T13:00:00Z","session":{"name":"a","label":"A","future":[1]}}]`)
	if strings.Contains(string(raw["sessions"]), `"A"`) {
		t.Errorf("sessions = %s, want a gone from it", raw["sessions"])
	}

	change(t, dir, func(idx *sessionindex.Index) { idx.DeleteKilled("a", killedAt) })
	if raw := members(t, readFile(t, dir)); raw["killed"] != nil {
		t.Errorf("killed = %s, want no member once none is", raw["killed"])
	}
}

func TestKilledThatCannotBeReadAreNoneAndTheirBytesKept(t *testing.T) {
	readable := `{"at":"2026-11-04T13:00:00Z","session":{"name":"a","created_at":"2026-11-04T10:00:00Z"},"future":{"x":1}}`
	kill := func(idx *sessionindex.Index) { idx.Kill(sessionindex.Entry{Name: "b"}, killedAt) }
	for _, tc := range []struct {
		name, member string
		killed       []string
		unread       bool
		// after is the member once b is killed too, B its record.
		after string
	}{
		{name: "no list", member: `{"later":true}`, unread: true, after: `[{"later":true},B]`},
		{name: "a record of another shape beside one that reads", member: `[7,` + readable + `]`, killed: []string{"a"}, unread: true, after: `[7,` + readable + `,B]`},
		{name: "a record of no session", member: `[{"at":"2026-11-04T13:00:00Z"}]`, unread: true, after: `[{"at":"2026-11-04T13:00:00Z"},B]`},
		{name: "a record of no time", member: `[{"session":{"name":"a"}}]`, unread: true, after: `[{"session":{"name":"a"}},B]`},
		{name: "a member it doesn't model", member: `[` + readable + `]`, killed: []string{"a"}, after: `[` + readable + `,B]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeIndex(t, dir, `{"version":2,"sessions":[{"name":"b"},{"name":"c"}],"killed":`+tc.member+`}`)

			idx, err := sessionindex.Read(dir)
			if err != nil {
				t.Fatalf("Read = %v, want the sessions read without it", err)
			}
			if got := killedNames(idx); !slices.Equal(got, tc.killed) || idx.KilledUnread() != tc.unread || idx.Len() != 2 {
				t.Errorf("killed %v, unread %v, %d sessions; want %v, %v and 2", got, idx.KilledUnread(), idx.Len(), tc.killed, tc.unread)
			}

			change(t, dir, func(idx *sessionindex.Index) { _ = idx.SetLabel("c", "C") })
			assertSameJSON(t, members(t, readFile(t, dir))["killed"], tc.member)

			change(t, dir, kill)
			b := `{"at":"2026-11-04T13:00:00Z","session":{"name":"b"}}`
			assertSameJSON(t, members(t, readFile(t, dir))["killed"], strings.ReplaceAll(tc.after, "B", b))
		})
	}
}

// Only another hand leaves two of a name.
func TestKilled_ANameIsOneSessions(t *testing.T) {
	record := func(label string) string {
		return `{"at":"2026-11-04T13:00:00Z","session":{"name":"a","label":"` + label + `"}}`
	}
	dir := t.TempDir()
	writeIndex(t, dir, `{"version":2,"sessions":[{"name":"b"}],"killed":[`+record("first")+`,`+record("second")+`,`+strings.ReplaceAll(record("under an entry"), `"a"`, `"b"`)+`]}`)

	idx, err := sessionindex.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := idx.LookupKilled("a"); k.Entry.Label != "first" || !slices.Equal(killedNames(idx), []string{"a"}) {
		t.Errorf("killed = %+v, want the first of a alone", idx.Killed())
	}
	if _, ok := idx.LookupKilled("b"); ok {
		t.Error("b is killed, though an entry has its name")
	}
	change(t, dir, func(idx *sessionindex.Index) { idx.Kill(sessionindex.Entry{Name: "b"}, killedAt) })
	if idx, err = sessionindex.Read(dir); err != nil {
		t.Fatal(err)
	}
	if k, _ := idx.LookupKilled("b"); k.Entry.Label != "" {
		t.Errorf("b, once killed, is %+v; want the session just killed", k)
	}
}

func TestKilled_TimesOutsideWhatARecordHolds(t *testing.T) {
	var k sessionindex.Killed
	data := `{"at":"9999-12-31T23:59:59-05:00","session":{"name":"a"}}`
	if err := json.Unmarshal([]byte(data), &k); err != nil || k.Entry.Name != "" {
		t.Fatalf("read as %+v, %v; want none of it", k, err)
	}
	if out, err := json.Marshal(k); err != nil || string(out) != data {
		t.Errorf("written back as %s, %v", out, err)
	}
}
