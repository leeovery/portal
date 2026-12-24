package log

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func initAs(t *testing.T, args ...string) (dir string) {
	t.Helper()
	snapshotInitState(t)
	prevArgs := os.Args
	t.Cleanup(func() { os.Args = prevArgs })
	os.Args = append([]string{"/usr/local/bin/portal"}, args...)

	dir = t.TempDir()
	if err := Init(dir, "0.5.0", ResolveProcessRole(args)); err != nil {
		t.Fatalf("Init returned error: %v", err)
	}
	return dir
}

func logContents(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "portal.log"))
	if err != nil {
		t.Fatalf("read portal.log: %v", err)
	}
	return string(b)
}

var heldCommands = [][]string{
	{"current"},
	{"init", "zsh"},
	{"completion", "zsh"},
	{"hook", "list"},
	{"hooks", "list"},
	{"__complete", "open", ""},
	{"__completeNoDesc", "open", ""},
}

func TestHeldMarkers_ACommandThatDoesntFailWritesNone(t *testing.T) {
	for _, args := range heldCommands {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := initAs(t, args...)

			Close(0, nil)

			if got := logContents(t, dir); got != "" {
				t.Errorf("log = %q, want nothing", got)
			}
		})
	}
}

func TestHeldMarkers_AnExitCodeThatAnswersAloneWritesNone(t *testing.T) {
	dir := initAs(t, "current")

	Close(1, nil)

	if got := logContents(t, dir); got != "" {
		t.Errorf("log = %q, want nothing", got)
	}
}

func TestHeldMarkers_AFailureWritesStartThenExit(t *testing.T) {
	for _, args := range heldCommands {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := initAs(t, args...)

			Close(1, errors.New("store unreadable"))

			lines := parseProcessLines(t, logContents(t, dir))
			if len(lines) != 2 || lines[0].message != "start" || lines[1].message != "exit" {
				t.Fatalf("process lines = %+v, want start then exit", lines)
			}
			if got := lines[1].attrs["error"]; got != "store unreadable" {
				t.Errorf("exit error = %q, want the failure", got)
			}
		})
	}
}

func TestHeldMarkers_APanicWritesStartThenPanic(t *testing.T) {
	dir := initAs(t, "current")

	Panicked("kaboom")

	lines := parseProcessLines(t, logContents(t, dir))
	if len(lines) != 2 || lines[0].message != "start" || lines[1].message != "panic" {
		t.Fatalf("process lines = %+v, want start then panic", lines)
	}
}

func TestHeldMarkers_AWrittenStartKeepsTheTimeTheProcessStarted(t *testing.T) {
	dir := initAs(t, "current")
	time.Sleep(5 * time.Millisecond)

	Close(1, errors.New("boom"))

	first, _, _ := strings.Cut(logContents(t, dir), "\n")
	start, ok := ParseLogLine(first)
	if !ok || !start.Time.Equal(startTime) {
		t.Errorf("start written at %v, want the process's start %v", start.Time, startTime)
	}
}

func TestHeldMarkers_AnInvalidLevelStillWarns(t *testing.T) {
	t.Setenv("PORTAL_LOG_LEVEL", "trace")
	dir := initAs(t, "current")

	Close(0, nil)

	raw := logContents(t, dir)
	if len(bootstrapWarnLines(t, raw, "invalid PORTAL_LOG_LEVEL")) != 1 || len(parseProcessLines(t, raw)) != 0 {
		t.Errorf("log = %q, want the invalid-level WARN alone", raw)
	}
}

func TestHeldMarkers_OtherCommandsWriteTheirsAsTheyRun(t *testing.T) {
	for _, args := range [][]string{
		{}, {"open", "current"}, {"hook"}, {"hook", "set", "--on-resume", "list"}, {"hook", "rm"}, {"list"}, {"state", "daemon"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := initAs(t, args...)

			if got := len(processLinesByMessage(parseProcessLines(t, logContents(t, dir)), "start")); got != 1 {
				t.Errorf("start lines before the end = %d, want 1", got)
			}
			Close(0, nil)
			if got := len(processLinesByMessage(parseProcessLines(t, logContents(t, dir)), "exit")); got != 1 {
				t.Errorf("exit lines = %d, want 1", got)
			}
		})
	}
}

func TestClose_WritesAFailureOfSeveralLinesOnOne(t *testing.T) {
	dir := initAs(t, "opne")

	Close(1, errors.New("unknown command \"opne\"\n\nDid you mean this?\n\topen\n"))

	raw := logContents(t, dir)
	if got := strings.Count(raw, "\n"); got != 2 {
		t.Errorf("log holds %d lines, want start and exit alone:\n%s", got, raw)
	}
	if !strings.Contains(raw, `Did you mean this? open"`) {
		t.Errorf("exit lost some of the failure:\n%s", raw)
	}
}
