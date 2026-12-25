package main

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestEnd_LeavesTheDirectoryWhenItCantReadTheProcesses(t *testing.T) {
	dir := scratchDir{path: t.TempDir()}
	r := &scratchRun{dir: dir, leaving: time.Millisecond, processesIn: func(string) ([]int, error) {
		return nil, errors.New("no process table")
	}}

	err := r.end()

	if err == nil || !strings.Contains(err.Error(), dir.path) || !strings.Contains(err.Error(), "no process table") {
		t.Errorf("end() = %v, want it to name %s and why", err, dir.path)
	}
	if _, err := os.Stat(dir.path); err != nil {
		t.Errorf("stat the directory = %v, want it kept", err)
	}
}
