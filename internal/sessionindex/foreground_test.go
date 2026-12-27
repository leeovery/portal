package sessionindex_test

import (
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
	t.Run("each of the three it can be is read back as it was", func(t *testing.T) {
		for _, want := range []foreground.State{npm, foreground.AtPrompt(), {}} {
			idx := sessionindex.IndexOf([]sessionindex.Entry{{Name: "a", Label: "Alpha", Foreground: foreground.State{Program: "vim"}}})
			idx.RecordForeground("a", want)
			data, err := sessionindex.Encode(idx)
			if err != nil {
				t.Fatal(err)
			}
			read, err := sessionindex.Decode(data)
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := read.Lookup("a"); got != (sessionindex.Entry{Name: "a", Label: "Alpha", Foreground: want}) {
				t.Errorf("entry = %+v, want %+v recorded and nothing else changed", got, want)
			}
		}
	})

	t.Run("a session with no entry gets none", func(t *testing.T) {
		idx := sessionindex.IndexOf(nil)
		idx.RecordForeground("a", npm)
		if idx.Len() != 0 {
			t.Errorf("entries = %+v, want none", idx.Entries())
		}
	})

	t.Run("it is written only when it changes, and logged without the program's name", func(t *testing.T) {
		dir, sink := t.TempDir(), logtest.Install(t)
		seedIndex(t, dir, sessionindex.Entry{Name: "a", Foreground: foreground.AtPrompt()})
		record := func(has foreground.State) {
			t.Helper()
			if _, err := sessionindex.Update(dir, "internal", func(idx *sessionindex.Index) error {
				idx.RecordForeground("a", has)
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
		if got, _ := idx.Lookup("a"); got.Foreground != (foreground.State{}) || got.Cwd != "/srv/a" {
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

// What was found of one creation says nothing of the next.
func TestASessionMadeAgainForgetsItsForeground(t *testing.T) {
	saved := keeping(beforeBoot, 1717)
	saved.Foreground = foreground.State{Program: "npm"}
	for name, again := range map[string]func(t *testing.T, idx *sessionindex.Index){
		"by restore":  func(_ *testing.T, idx *sessionindex.Index) { idx.Restored(saved, liveCreation, 4242) },
		"and claimed": func(t *testing.T, idx *sessionindex.Index) { claimFor(t, idx, "a", "/a", liveCreation, 4242) },
	} {
		t.Run(name, func(t *testing.T) {
			idx := sessionindex.IndexOf([]sessionindex.Entry{saved})
			again(t, &idx)
			if got, _ := idx.Lookup("a"); !got.SameCreation(liveCreation, 4242) || got.Foreground != (foreground.State{}) {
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
