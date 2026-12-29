package sessionindex_test

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/sessionindex"
)

func TestRecordProject(t *testing.T) {
	const saved = `{"version":2,"sessions":[{"name":"new","dir":"/code/api"},{"name":"recorded","dir":"/code/web","project":"/code/web"}]}`
	tests := []struct {
		name               string
		session, dir, repo string
		want               bool
		wantProject        string
	}{
		{name: "an entry with none", session: "new", dir: "/code/api", repo: "/code/api", want: true, wantProject: "/code/api"},
		{name: "an entry with one", session: "recorded", dir: "/code/web", repo: "/code/other", wantProject: "/code/web"},
		{name: "a session made in another folder", session: "new", dir: "/code/other", repo: "/code/other"},
		{name: "no project found", session: "new", dir: "/code/api"},
		{name: "no entry", session: "gone", dir: "/code/api", repo: "/code/api"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeIndex(t, dir, saved)
			var got bool
			if _, err := sessionindex.Update(dir, "internal", func(idx *sessionindex.Index) error {
				got = idx.RecordProject(tt.session, tt.dir, tt.repo)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("RecordProject = %v, want %v", got, tt.want)
			}
			idx, err := sessionindex.Read(dir)
			if err != nil {
				t.Fatal(err)
			}
			if e, _ := idx.Lookup(tt.session); e.Project != tt.wantProject {
				t.Errorf("project = %q, want %q", e.Project, tt.wantProject)
			}
		})
	}

	t.Run("an entry with none writes no member", func(t *testing.T) {
		dir := t.TempDir()
		writeIndex(t, dir, `{"version":2,"sessions":[{"name":"a","dir":"/code/api"}]}`)
		if _, err := sessionindex.Update(dir, "cli", func(idx *sessionindex.Index) error {
			return idx.SetLabel("a", "Alpha")
		}); err != nil {
			t.Fatal(err)
		}
		if data := string(readFile(t, dir)); strings.Contains(data, "project") {
			t.Errorf("sessions.json = %s, want no project member", data)
		}
	})
}

func TestRelocate(t *testing.T) {
	const saved = `{"version":2,"label_order":["a"],"sessions":[
		{"name":"running","dir":"/code/api","project":"/code/api","cwd":"/code/api/cmd","created_at":"2026-12-26T09:00:00Z","pid":41,"pinned":true},
		{"name":"asleep","label":"Tidy up","dir":"/trees/fix","project":"/code/api","cwd":"/trees/fix","owed":true,"asleep":{"at":"2026-12-27T09:00:00Z","by":"snooze"}},
		{"name":"elsewhere","dir":"/code/web","project":"/code/web","cwd":"/code/web"},
		{"name":"bare"}
	]}`
	moved := func(name string, was sessionindex.Folders) sessionindex.Folders {
		return was.Moved(map[string]sessionindex.Folders{
			"running":   {Dir: "/code/api", Project: "/code/api", Cwd: "/code/api/cmd"},
			"asleep":    {Dir: "/trees/fix", Project: "/code/api", Cwd: "/code/api"},
			"elsewhere": {Dir: "/code/api", Project: "/code/api"},
		}[name], map[string]sessionindex.Folders{
			"running":   {Dir: "/work/ferry", Project: "/work/ferry", Cwd: "/work/ferry/cmd"},
			"asleep":    {Dir: "/trees/fix", Project: "/work/ferry", Cwd: "/work/ferry"},
			"elsewhere": {Dir: "/work/ferry", Project: "/work/ferry"},
		}[name])
	}
	relocate := func(t *testing.T, dir string) {
		t.Helper()
		if _, err := sessionindex.Update(dir, "internal", func(idx *sessionindex.Index) error { idx.Relocate(moved); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	writeIndex(t, dir, saved)
	before, err := sessionindex.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	sink := logtest.Install(t)

	relocate(t, dir)

	want := before.Entries()
	want[0].Dir, want[0].Project, want[0].Cwd = "/work/ferry", "/work/ferry", "/work/ferry/cmd"
	want[1].Project = "/work/ferry"
	idx, err := sessionindex.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := idx.Entries(); !slices.Equal(got, want) {
		t.Errorf("entries = %+v\nwant %+v", got, want)
	}
	for _, member := range []string{`"label_order"`, `"pinned"`} {
		if data := string(readFile(t, dir)); !strings.Contains(data, member) {
			t.Errorf("sessions.json = %s, want the %s it doesn't know kept", data, member)
		}
	}
	rec := sink.Records().Matching("sessions", "move-cwd").Only(t, "the folder it works in")
	logtest.AssertRecord(t, rec, logtest.RecordWant{Level: slog.LevelInfo, Msg: "move-cwd", Component: "sessions", Op: "move-cwd", Via: "internal"})
	if rec.AttrString(t, "session") != "running" || rec.AttrString(t, "value") != "/work/ferry/cmd" || rec.AttrString(t, "detail") != "was /code/api/cmd" {
		t.Errorf("logged %v, want running's, with where it was", rec.Attrs)
	}
	if dirs, projects := len(sink.Records().Matching("sessions", "move-dir")), len(sink.Records().Matching("sessions", "move-project")); dirs != 1 || projects != 2 {
		t.Errorf("logged %d folders and %d projects moved, want 1 and 2", dirs, projects)
	}

	written := readFile(t, dir)
	relocate(t, dir)
	if again := readFile(t, dir); !bytes.Equal(again, written) {
		t.Errorf("moved a second time, sessions.json = %s, want it as the first left it, %s", again, written)
	}
}

// Every way a session changes under its entry keeps the project it was made in,
// but for a new session under an old name, which is another's.
func TestAnEntryKeepsItsProject(t *testing.T) {
	made := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	again := made.Add(time.Hour)
	boot := made.Add(-time.Hour)
	rule := sessionindex.NewRule(boot, nil)
	claim := func(at time.Time, pid int) func(*sessionindex.Index) error {
		return func(idx *sessionindex.Index) error {
			_, err := idx.Claim("api", "/trees/api-fix", at, pid, rule)
			return err
		}
	}
	sleep := func(idx *sessionindex.Index) error {
		if !idx.Sleep("api", made, 41, made) {
			t.Error("Sleep marked nothing")
		}
		return nil
	}
	restored := func(idx *sessionindex.Index) error {
		read, _ := idx.Lookup("api")
		if !idx.Restored(read, again, 42) || !idx.Hydrated("api", again, 42) {
			t.Error("the restore was not recorded")
		}
		return nil
	}
	for name, tt := range map[string]struct {
		steps []func(*sessionindex.Index) error
		want  string
	}{
		"claimed again":                 {[]func(*sessionindex.Index) error{claim(made, 41)}, "/code/api"},
		"snoozed":                       {[]func(*sessionindex.Index) error{sleep}, "/code/api"},
		"snoozed and brought back":      {[]func(*sessionindex.Index) error{sleep, restored}, "/code/api"},
		"snoozed, then made again":      {[]func(*sessionindex.Index) error{sleep, claim(again, 42)}, "/code/api"},
		"woken, its snooze's kill lost": {[]func(*sessionindex.Index) error{sleep, func(idx *sessionindex.Index) error { idx.Wake("api", made, 41, rule); return nil }}, "/code/api"},
		"stopped and brought back":      {[]func(*sessionindex.Index) error{func(idx *sessionindex.Index) error { idx.Owe("api", made); return nil }, restored}, "/code/api"},
		"a new session of its name":     {[]func(*sessionindex.Index) error{claim(again, 42)}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeIndex(t, dir, `{"version":2,"sessions":[{"name":"api","dir":"/trees/api-fix","project":"/code/api","created_at":"2026-12-26T09:00:00Z","pid":41}]}`)
			for _, step := range tt.steps {
				if _, err := sessionindex.Update(dir, "internal", step); err != nil {
					t.Fatal(err)
				}
			}
			idx, err := sessionindex.Read(dir)
			if err != nil {
				t.Fatal(err)
			}
			if e, _ := idx.Lookup("api"); e.Project != tt.want || e.Dir != "/trees/api-fix" {
				t.Errorf("entry = %+v, want project %q", e, tt.want)
			}
		})
	}
}
