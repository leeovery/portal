//go:build integration

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/proctest"
)

const hostDirVar = "PORTAL_TEST_HOST_DIR"

// TestHostProcess is not a test: it is the body of a process that, as a zmx
// daemon does, runs a shell whose environment macOS hides. It ends once told
// to, and leaves the shell running until that is told to end too.
func TestHostProcess(t *testing.T) {
	dir := os.Getenv(hostDirVar)
	if dir == "" {
		return
	}
	shell := exec.Command("/bin/sh", "-c", `echo $$ > "$1/writing" && mv "$1/writing" "$1/shell"; while [ ! -e "$1/end-shell" ]; do sleep 0.05; done`, "sh", dir)
	if err := shell.Start(); err != nil {
		t.Fatal(err)
	}
	harnesstest.PollUntil(t, time.Minute, 20*time.Millisecond, func() bool {
		_, err := os.Stat(filepath.Join(dir, "end-host"))
		return err == nil
	})
}

func TestRemains_KeepsSightOfAShellWhoseDaemonHasGone(t *testing.T) {
	dir := t.TempDir()
	tell := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { tell("end-shell") })
	host := exec.Command(os.Args[0], "-test.run=^TestHostProcess$")
	host.Env = append(os.Environ(), hostDirVar+"="+dir, "ZMX_DIR="+dir)
	held := proctest.Start(t, host, "")
	var shell int
	if !harnesstest.PollUntil(t, time.Minute, 20*time.Millisecond, func() bool {
		said, err := os.ReadFile(filepath.Join(dir, "shell"))
		if err != nil {
			return false
		}
		shell, err = strconv.Atoi(strings.TrimSpace(string(said)))
		return err == nil
	}) {
		t.Fatal("the shell never started")
	}
	r := &remains{zmxDir: dir, found: map[process]bool{}}

	left, err := r.look()
	if err != nil || !slices.Contains(left, held.PID()) || !slices.Contains(left, shell) {
		t.Fatalf("look = %v, %v; want the process whose environment names the directory, %d, and its shell, %d", left, err, held.PID(), shell)
	}

	tell("end-host")
	<-held.Exited()

	if left, err := r.look(); err != nil || slices.Contains(left, held.PID()) || !slices.Contains(left, shell) {
		t.Errorf("look = %v, %v once the host had gone; want its shell, %d, and not it, %d", left, err, shell, held.PID())
	}

	tell("end-shell")
	if !harnesstest.PollUntil(t, time.Minute, 20*time.Millisecond, func() bool {
		left, err = r.look()
		return err == nil && len(left) == 0
	}) {
		t.Errorf("look = %v, %v; want nothing once both had gone", left, err)
	}
}
