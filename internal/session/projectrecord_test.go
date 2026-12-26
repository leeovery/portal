package session_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/session"
	"github.com/leeovery/portal/internal/sessionindex"
)

const savedBeforeProjects = `{"version":2,"sessions":[
	{"name":"in-repo","dir":"/code/api/cmd"},
	{"name":"recorded","dir":"/code/web","project":"/decided/before"},
	{"name":"gone","dir":"/trees/gone"},
	{"name":"away","dir":"/Volumes/portal-test-not-mounted/tree"},
	{"name":"git-failed","dir":"/code/slow"},
	{"name":"no-dir"},
	{"name":"newer","dir":"/code/api","snoozed_until":"2026-12-26T09:00:00Z"}
]}`

// projectsOf is each project the recorder's git knows, /code/slow's being
// unanswered.
func projectsOf(asked *[]string) func(string) (string, error) {
	return func(dir string) (string, error) {
		*asked = append(*asked, dir)
		switch {
		case dir == "/trees/gone" || strings.HasPrefix(dir, "/Volumes/"):
			return "", fmt.Errorf("read directory %s: %w", dir, resolver.ErrDirGone)
		case dir == "/code/slow":
			return "", errors.New("git took too long")
		case strings.HasPrefix(dir, "/code/api"):
			return "/code/api", nil
		}
		return dir, nil
	}
}

func savedIndex(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(sessionindex.Path(dir), []byte(savedBeforeProjects), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func recordedProjects(t *testing.T, dir string) map[string]string {
	t.Helper()
	idx, err := sessionindex.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range idx.Entries() {
		got[e.Name] = e.Project
	}
	return got
}

func TestProjectRecorder_RecordAll(t *testing.T) {
	dir := savedIndex(t)
	sink := logtest.Install(t)
	var asked []string
	recorder := session.ProjectRecorder{StateDir: dir, Project: projectsOf(&asked)}

	recorder.RecordAll(t.Context())

	want := map[string]string{
		"in-repo": "/code/api", "recorded": "/decided/before", "gone": "/trees/gone", "away": "",
		"git-failed": "", "no-dir": "", "newer": "/code/api",
	}
	if got := recordedProjects(t, dir); !maps.Equal(got, want) {
		t.Errorf("projects = %v, want %v", got, want)
	}
	if n := len(sink.Records().Matching("sessions", "record-project").AtExactLevel(slog.LevelWarn)); n != 2 {
		t.Errorf("%d WARNs, want one each for the volume that's away and the git that failed", n)
	}

	t.Run("it keeps the members it doesn't model", func(t *testing.T) {
		var file struct {
			Sessions []map[string]any `json:"sessions"`
		}
		data, err := os.ReadFile(sessionindex.Path(dir))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(file.Sessions, func(s map[string]any) bool { return s["name"] == "newer" })
		if i < 0 || file.Sessions[i]["snoozed_until"] != "2026-12-26T09:00:00Z" || file.Sessions[i]["project"] != "/code/api" {
			t.Errorf("sessions.json = %s, want newer's snoozed_until kept beside its project", data)
		}
	})

	t.Run("a second pass asks only of those left", func(t *testing.T) {
		asked = nil
		recorder.RecordAll(t.Context())
		if !slices.Equal(asked, []string{"/Volumes/portal-test-not-mounted/tree", "/code/slow"}) {
			t.Errorf("asked git of %q, want the two with no answer yet", asked)
		}
	})
}

func TestProjectRecorder_RecordAsksOfTheOneSession(t *testing.T) {
	dir := savedIndex(t)
	logtest.Install(t)
	var asked []string
	recorder := session.ProjectRecorder{StateDir: dir, Project: projectsOf(&asked)}

	for _, name := range []string{"recorded", "unsaved", "in-repo"} {
		recorder.Record(t.Context(), name)
	}

	if !slices.Equal(asked, []string{"/code/api/cmd"}) {
		t.Errorf("asked git of %q, want in-repo's folder alone", asked)
	}
	if got := recordedProjects(t, dir); got["in-repo"] != "/code/api" || got["newer"] != "" {
		t.Errorf("projects = %v, want in-repo's alone added", got)
	}
}

func TestProjectRecorder_StopsWithItsContext(t *testing.T) {
	dir := savedIndex(t)
	sink := logtest.Install(t)
	ctx, cancel := context.WithCancel(t.Context())
	asked := 0
	recorder := session.ProjectRecorder{StateDir: dir, Project: func(string) (string, error) {
		asked++
		cancel()
		return "", context.Canceled
	}}

	recorder.RecordAll(ctx)

	if asked != 1 {
		t.Errorf("asked git %d times, want it to stop with the context", asked)
	}
	if n := len(sink.Records().Matching("sessions", "record-project")); n != 0 {
		t.Errorf("%d records logged, want none for a pass cut short", n)
	}
}

// The entry could be another session's by the time git answers.
func TestProjectRecorder_LeavesAnEntryMadeAgainElsewhere(t *testing.T) {
	dir := savedIndex(t)
	logtest.Install(t)
	recorder := session.ProjectRecorder{StateDir: dir, Project: func(string) (string, error) {
		moved := strings.Replace(savedBeforeProjects, "/code/api/cmd", "/code/other", 1)
		return "/code/api", os.WriteFile(sessionindex.Path(dir), []byte(moved), 0o600)
	}}

	recorder.Record(t.Context(), "in-repo")

	if got := recordedProjects(t, dir)["in-repo"]; got != "" {
		t.Errorf("project = %q, want none: the answer was for another folder", got)
	}
}

// A git that can't be run says a file is missing, which is git's and not the
// session's folder.
func TestProjectRecorder_RecordsNothingWhileGitCannotRun(t *testing.T) {
	logtest.Install(t)
	dir, folder := t.TempDir(), t.TempDir()
	saved := fmt.Sprintf(`{"version":2,"sessions":[{"name":"api-fix","dir":%q}]}`, folder)
	if err := os.WriteFile(sessionindex.Path(dir), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	putBrokenGitFirst(t)
	git := resolver.NewGitRunner(t.Context())

	session.ProjectRecorder{StateDir: dir, Project: func(dir string) (string, error) {
		return resolver.ResolveProject(dir, git)
	}}.RecordAll(t.Context())

	if got := recordedProjects(t, dir)["api-fix"]; got != "" {
		t.Errorf("project = %q, want none until git can say", got)
	}
}
