package sessionindex_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
)

// recordsOf is the stop and the first entry's asleep record as dir's
// sessions.json holds them.
func recordsOf(t *testing.T, dir string) (stop, asleep json.RawMessage) {
	t.Helper()
	var raw struct {
		Stop     json.RawMessage `json:"stop"`
		Sessions []struct {
			Asleep json.RawMessage `json:"asleep"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(readFile(t, dir), &raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return raw.Stop, raw.Sessions[0].Asleep
}

func change(t *testing.T, dir string, fn func(*sessionindex.Index)) {
	t.Helper()
	if _, err := sessionindex.Update(dir, "cli", func(idx *sessionindex.Index) error { fn(idx); return nil }); err != nil {
		t.Fatalf("Update: %v", err)
	}
}

// A record of when sessions slept is worth a heading or a band, never the
// sessions themselves: one that can't be read costs only itself, and what
// wrote it, a newer Portal maybe, may read it yet.
func TestARecordThatCannotBeReadReadsAsNone(t *testing.T) {
	for name, unread := range map[string]string{
		"a member of another type":  `{"at":{"wall":1},"by":7,"to":"later","future":[1,2]}`,
		"no object at all":          `"yesterday"`,
		"one member, two spellings": `{"at":"2026-11-03T06:00:00Z","AT":"2026-11-03T07:00:00Z","by":"stop","to":"2026-11-03T06:01:00Z"}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeIndex(t, dir, `{"version":2,"stop":`+unread+`,"sessions":[{"name":"a","label":"A","owed":true,"asleep":`+unread+`}]}`)

			idx, err := sessionindex.Read(dir)
			if err != nil {
				t.Fatalf("Read = %v, want the sessions read without it", err)
			}
			if stop := idx.Stop(); !stop.None() || stop.Took(idx.Entries()[0]) {
				t.Errorf("the stop is %+v, want none", stop)
			}
			if e := idx.Entries()[0]; e.LeftAsleep() || e.Snoozed() || !e.Asleep.At.IsZero() || e.Label != "A" {
				t.Errorf("the entry is %+v, want no record of when it slept", e)
			}

			change(t, dir, func(idx *sessionindex.Index) {
				if idx.TellStop() {
					t.Error("TellStop told of a stop nothing can read")
				}
				if err := idx.SetLabel("a", "B"); err != nil {
					t.Fatal(err)
				}
			})
			stop, asleep := recordsOf(t, dir)
			assertSameJSON(t, stop, unread)
			assertSameJSON(t, asleep, unread)
			if name == "one member, two spellings" && (len(members(t, stop)) != 4 || len(members(t, asleep)) != 4) {
				t.Errorf("rewritten as %s and %s, want both spellings kept", stop, asleep)
			}

			change(t, dir, func(idx *sessionindex.Index) {
				idx.RecordStop(restartedAt(thisBoot))
				idx.Owe("a", thisBoot)
			})
			idx, err = sessionindex.Read(dir)
			if err != nil {
				t.Fatal(err)
			}
			if got := idx.Stop(); got != restartedAt(thisBoot) {
				t.Errorf("after another stop the last is %+v, want that one alone", got)
			}
			if e := idx.Entries()[0]; !e.LeftAsleep() || !e.Asleep.At.Equal(thisBoot) {
				t.Errorf("left asleep since, the entry is %+v, want it recorded", e)
			}
		})
	}
}

func members(t *testing.T, object json.RawMessage) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(object, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestARecordKeepsTheMembersThisVersionDoesNotModel(t *testing.T) {
	dir := t.TempDir()
	writeIndex(t, dir, `{"version":2,"stop":{"to":"2026-11-03T06:00:00Z","why":{"deep":1}},`+
		`"sessions":[{"name":"a","asleep":{"at":"2026-11-03T06:00:00Z","by":"stop","on":"battery"}}]}`)
	change(t, dir, func(idx *sessionindex.Index) {
		idx.TellStop()
		if err := idx.SetLabel("a", "A"); err != nil {
			t.Fatal(err)
		}
	})
	stop, asleep := recordsOf(t, dir)
	assertSameJSON(t, stop, `{"to":"2026-11-03T06:00:00Z","told":true,"why":{"deep":1}}`)
	assertSameJSON(t, asleep, `{"at":"2026-11-03T06:00:00Z","by":"stop","on":"battery"}`)

	change(t, dir, func(idx *sessionindex.Index) { idx.RecordStop(restartedAt(thisBoot)) })
	if stop, _ := recordsOf(t, dir); members(t, stop)["why"] != nil {
		t.Errorf("another stop reads %s, want nothing of the one before", stop)
	}
}

// One that can't be read is worth its bytes while its session sleeps, and none
// once that has been made again.
func TestAnUnreadableAsleepRecordGoesOnceItsSessionIsMadeAgain(t *testing.T) {
	const held = `{"version":2,"sessions":[{"name":"a","owed":true,"created_at":"2026-11-03T06:00:00Z","pid":7,"asleep":"yesterday"}]}`
	for name, again := range map[string]func(*testing.T, *sessionindex.Index){
		"by a restore": func(t *testing.T, idx *sessionindex.Index) {
			if !idx.Restored(idx.Entries()[0], liveCreation, 4242) {
				t.Error("Restored recorded nothing")
			}
		},
		"its helper having finished": func(t *testing.T, idx *sessionindex.Index) {
			if !idx.Hydrated("a", time.Date(2026, 11, 3, 6, 0, 0, 0, time.UTC), 7) {
				t.Error("Hydrated changed nothing")
			}
		},
		"by a claim that adopts it": func(t *testing.T, idx *sessionindex.Index) { claimFor(t, idx, "a", "", liveCreation, 4242) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeIndex(t, dir, held)
			change(t, dir, func(idx *sessionindex.Index) { again(t, idx) })
			if _, asleep := recordsOf(t, dir); asleep != nil {
				t.Errorf("the entry still says it is asleep, as %s", asleep)
			}
		})
	}
}
