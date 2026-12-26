package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newEnding is a run that has nothing left but to end, in a directory of the
// test's own.
func newEnding(t *testing.T) *scratchRun {
	t.Helper()
	r := newScratchRun("", scratchDir{path: filepath.Join(t.TempDir(), "run")}, nil)
	if err := os.Mkdir(r.dir.path, 0o700); err != nil {
		t.Fatal(err)
	}
	r.leaving = time.Millisecond
	return r
}

// assertLeft fails t unless err, from r's end, says the directory is left, where
// and why, and it is.
func assertLeft(t *testing.T, r *scratchRun, err error, why string) {
	t.Helper()
	if want := "can't tell what still uses " + r.dir.path + ", so it is left there: " + why; err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Errorf("end() = %v, want %s", err, want)
	}
	if _, err := os.Stat(r.dir.path); err != nil {
		t.Errorf("stat the directory = %v, want it kept", err)
	}
}

// standIn is a shell script that stands in for the program name.
func standIn(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestEnd_LeavesTheDirectoryWhenItCantReadTheProcesses(t *testing.T) {
	r := newEnding(t)
	r.look = func() ([]int, error) { return nil, errors.New("no process table") }

	err := r.end()

	assertLeft(t, r, err, "no process table")
}

// Each lists this process, which holds the directory open, as an lsof that
// looked does, but for the one that misses it.
func TestEnd_LeavesTheDirectoryWhenLsofCantBeTrusted(t *testing.T) {
	tests := []struct {
		name    string
		lsof    string
		looking time.Duration
		why     string
	}{
		{"it fails", "echo $PPID; exit 2", time.Minute, "lsof: exit status 2"},
		{"it is killed part way", "echo $PPID; kill -KILL $$", time.Minute, "lsof: signal: killed"},
		{"it prints what is no pid", "echo $PPID; echo junk; exit 1", time.Minute, `lsof printed "junk"`},
		{"it misses this process", "echo 1; exit 1", time.Minute, "lsof missed this process"},
		{"it never answers", "echo $PPID; exec /bin/sleep 60", 200 * time.Millisecond, "lsof: no answer in 200ms"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newEnding(t)
			r.look, r.lsof, r.looking = r.holding, standIn(t, "lsof", tt.lsof), tt.looking

			err := r.end()

			assertLeft(t, r, err, tt.why)
		})
	}

	t.Run("it isn't there", func(t *testing.T) {
		r := newEnding(t)
		r.look, r.lsof = r.holding, filepath.Join(t.TempDir(), "lsof")

		err := r.end()

		assertLeft(t, r, err, "lsof: fork/exec "+r.lsof+": no such file or directory")
	})
}

func TestEnd_RemovesTheDirectoryWhenLsofFindsThisProcessAlone(t *testing.T) {
	r := newEnding(t)
	r.look, r.lsof = r.holding, standIn(t, "lsof", "echo $PPID; exit 1")

	if err := r.end(); err != nil {
		t.Errorf("end() = %v", err)
	}

	if _, err := os.Stat(r.dir.path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat the directory = %v, want it removed", err)
	}
}

func TestEnd_LeavesTheDirectoryWhenZmxNeverAnswers(t *testing.T) {
	r := newEnding(t)
	r.look = func() ([]int, error) { return nil, nil }
	r.zmx, r.leaving = standIn(t, "zmx", "exec /bin/sleep 60"), 200*time.Millisecond

	err := r.end()

	assertLeft(t, r, err, "zmx: no answer in 200ms")
}

// A key typed as the run ends signals every program in the terminal's process
// group.
func TestEnd_RunsItsOwnProgramsInProcessGroupsOfTheirOwn(t *testing.T) {
	said := t.TempDir()
	say := func(name string) string {
		return `echo $$ $(/bin/ps -o pgid= -p $$) >"` + filepath.Join(said, name) + `"; `
	}
	r := newEnding(t)
	r.leaving = time.Minute
	r.zmx = standIn(t, "zmx", say("zmx")+"exit 1")
	r.look, r.lsof = r.holding, standIn(t, "lsof", say("lsof")+"echo $PPID; exit 1")

	if err := r.end(); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"zmx", "lsof"} {
		data, err := os.ReadFile(filepath.Join(said, name))
		if err != nil {
			t.Fatal(err)
		}
		if ids := strings.Fields(string(data)); len(ids) != 2 || ids[0] != ids[1] {
			t.Errorf("%s ran with the pid and process group %q, want it leading one", name, ids)
		}
	}
}
