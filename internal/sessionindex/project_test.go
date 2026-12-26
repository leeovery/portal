package sessionindex_test

import (
	"strings"
	"testing"
	"time"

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
		if !idx.Sleep("api", made, 41, sessionindex.Asleep{At: made, By: sessionindex.AsleepBySnooze}) {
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
