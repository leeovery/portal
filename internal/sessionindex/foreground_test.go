package sessionindex_test

import (
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/sessionindex"
)

func TestRecordForeground(t *testing.T) {
	npm := foreground.State{Program: "npm"}
	t.Run("each of the three it can be is read back as it was, with the creation it was found in", func(t *testing.T) {
		for _, want := range []foreground.State{npm, foreground.AtPrompt(), {}} {
			before := keeping(liveCreation, 4242)
			idx := sessionindex.IndexOf([]sessionindex.Entry{before.Having(foreground.State{Program: "vim"})})
			idx.RecordForeground("a", want, want)
			read := reread(t, idx)
			got, _ := read.Lookup("a")
			if !sameEntry(got, before.Having(want)) || got.Foreground.State != want {
				t.Errorf("entry = %+v, want %+v recorded and nothing else changed", got, want)
			}
			if known := want != (foreground.State{}); known != (got.Foreground.CreatedAt.Equal(liveCreation) && got.Foreground.SessionPID == 4242) {
				t.Errorf("foreground = %+v, want it to hold its session's creation where it says anything", got.Foreground)
			}
		}
	})

	t.Run("what the last look found, beside what has settled, whichever isn't known", func(t *testing.T) {
		agent := foreground.State{Program: "agent", PID: 7, Started: liveCreation, Reporter: foreground.ProcessOf(8, liveCreation)}
		for _, two := range [][2]foreground.State{{foreground.AtPrompt(), agent}, {npm, {}}, {{}, npm}} {
			idx := sessionindex.IndexOf([]sessionindex.Entry{keeping(liveCreation, 4242)})
			idx.RecordForeground("a", two[0], two[1])
			read := reread(t, idx)
			got, _ := read.Lookup("a")
			if got.Foreground.State != two[0] || got.Foreground.Settled != two[1] || got.Foreground.SessionPID != 4242 {
				t.Errorf("foreground = %+v, want %+v found last and %+v settled", got.Foreground, two[0], two[1])
			}
		}
	})

	t.Run("a session with no entry gets none", func(t *testing.T) {
		idx := sessionindex.IndexOf(nil)
		idx.RecordForeground("a", npm, npm)
		if idx.Len() != 0 {
			t.Errorf("entries = %+v, want none", idx.Entries())
		}
	})

	t.Run("it is written only when it changes, and logged without the program's name", func(t *testing.T) {
		dir, sink := t.TempDir(), logtest.Install(t)
		seedIndex(t, dir, keeping(liveCreation, 4242).Having(foreground.AtPrompt()))
		record := func(has foreground.State) {
			t.Helper()
			if _, err := sessionindex.Update(dir, "internal", func(idx *sessionindex.Index) error {
				idx.RecordForeground("a", has, has)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}

		record(foreground.AtPrompt())
		if got := sink.Records().Matching("sessions", "record-foreground"); len(got) != 0 {
			t.Errorf("logged %+v for what was there already", got)
		}
		record(npm)
		logged := sink.Records().Matching("sessions", "record-foreground").AtExactLevel(slog.LevelDebug).Only(t, "the change")
		if strings.Contains(sink.Body(), "npm") {
			t.Errorf("logged %+v, want no program's name", logged)
		}
	})
}

// An entry saved before Portal looked at what a session runs says nothing of it,
// through a rewrite by either version.
func TestAnEntryOfAnOlderVersionSaysNothingOfItsForeground(t *testing.T) {
	idx, err := sessionindex.Decode([]byte(`{"version":2,"sessions":[{"name":"a","cwd":"/srv/a","since_added":7}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got, _ := idx.Lookup("a"); got.Foreground != (sessionindex.Foreground{}) || got.Cwd != "/srv/a" {
			t.Errorf("entry = %+v, want its folder, and nothing of its foreground", got)
		}
		data, err := sessionindex.Encode(idx)
		if err != nil {
			t.Fatal(err)
		}
		if body := string(data); strings.Contains(body, "foreground") || !strings.Contains(body, "since_added") {
			t.Errorf("rewritten as %s, want no foreground and every other member", body)
		}
		if idx, err = sessionindex.Decode(data); err != nil {
			t.Fatal(err)
		}
	}
}

// reread is idx written and read back.
func reread(t *testing.T, idx sessionindex.Index) sessionindex.Index {
	t.Helper()
	data, err := sessionindex.Encode(idx)
	if err != nil {
		t.Fatal(err)
	}
	read, err := sessionindex.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	return read
}

// What Portal can't read of the member is never a reason to refuse the index the
// sessions are in, nor to lose what another version wrote.
func TestAForegroundAnotherVersionWrote(t *testing.T) {
	const creation = `"created_at":"2026-12-26T09:00:00Z","pid":7`
	decode := func(t *testing.T, member string) sessionindex.Index {
		t.Helper()
		idx, err := sessionindex.Decode([]byte(`{"version":2,"sessions":[{"name":"a","cwd":"/srv/a",` + creation + `,"foreground":` + member + `}]}`))
		if err != nil {
			t.Fatalf("Decode with foreground %s = %v", member, err)
		}
		return idx
	}
	holds := func(t *testing.T, idx sessionindex.Index, member string, want bool) {
		t.Helper()
		data, err := json.Marshal(reread(t, idx))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), member) != want {
			t.Errorf("rewritten as %s; want it to hold %s: %v", data, member, want)
		}
	}
	for _, unread := range []string{`"npm"`, `{"program":7}`, `{"prompt":true,"Prompt":false}`, `{"program":"npm","started":"9999-12-31T23:59:59-01:00"}`, `{"prompt":true,"settled":{"program":7}}`} {
		t.Run("one that can't be read is none, its bytes kept until another is found: "+unread, func(t *testing.T) {
			idx := decode(t, unread)
			if got, _ := idx.Lookup("a"); got.Foreground.State != (foreground.State{}) || got.Cwd != "/srv/a" {
				t.Errorf("entry = %+v, want its folder, and nothing of its foreground", got)
			}
			holds(t, idx, unread, true)
			idx.RecordForeground("a", foreground.State{}, foreground.State{})
			holds(t, idx, unread, true)
			idx.RecordForeground("a", foreground.AtPrompt(), foreground.AtPrompt())
			holds(t, idx, unread, false)
		})
	}

	const own = `"prompt":true,"settled":{"prompt":true},"created_at":"2026-12-26T09:00:00Z","session_pid":7`
	t.Run("members inside it this version doesn't know are kept with it", func(t *testing.T) {
		idx := decode(t, `{`+own+`,"since_added":7}`)
		holds(t, idx, `"since_added":7`, true)
		idx.RecordForeground("a", foreground.AtPrompt(), foreground.AtPrompt())
		holds(t, idx, `"since_added":7`, true)
		idx.RecordForeground("a", foreground.State{Program: "npm"}, foreground.State{Program: "npm"})
		holds(t, idx, `"since_added":7`, false)
	})

	for name, member := range map[string]string{
		"another creation":                     `{"prompt":true,"created_at":"2026-12-26T09:00:00Z","session_pid":6}`,
		"an earlier one of the same process":   `{"prompt":true,"created_at":"2026-12-25T09:00:00Z","session_pid":7}`,
		"another, though only settled":         `{"settled":{"prompt":true},"created_at":"2026-12-26T09:00:00Z","session_pid":6}`,
		"none, as nothing says which it is of": `{"prompt":true}`,
	} {
		t.Run("one of "+name+" says nothing", func(t *testing.T) {
			idx := decode(t, member)
			if got, _ := idx.Lookup("a"); got.Foreground != (sessionindex.Foreground{}) {
				t.Errorf("foreground = %+v, want nothing of this session's", got.Foreground)
			}
			holds(t, idx, `"foreground"`, false)
		})
	}
}

// What was found of one creation says nothing of the next.
func TestASessionMadeAgainForgetsItsForeground(t *testing.T) {
	saved := keeping(beforeBoot, 1717).Having(foreground.State{Program: "npm"})
	for name, again := range map[string]func(t *testing.T, idx *sessionindex.Index){
		"by restore":  func(_ *testing.T, idx *sessionindex.Index) { idx.Restored(saved, liveCreation, 4242) },
		"and claimed": func(t *testing.T, idx *sessionindex.Index) { claimFor(t, idx, "a", "/a", liveCreation, 4242) },
	} {
		t.Run(name, func(t *testing.T) {
			idx := sessionindex.IndexOf([]sessionindex.Entry{saved})
			again(t, &idx)
			if got, _ := idx.Lookup("a"); !got.SameCreation(liveCreation, 4242) || got.Foreground != (sessionindex.Foreground{}) {
				t.Errorf("entry = %+v, want the new creation's, with nothing known of its foreground", got)
			}
		})
	}
	t.Run("while one owed or left asleep keeps it", func(t *testing.T) {
		idx := sessionindex.IndexOf([]sessionindex.Entry{saved})
		idx.Owe("a", time.Now())
		if got, _ := idx.Lookup("a"); !got.LeftAsleep() || got.Foreground != saved.Foreground {
			t.Errorf("entry = %+v, want it asleep, having run npm", got)
		}
	})
}
