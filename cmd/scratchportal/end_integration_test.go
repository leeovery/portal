//go:build integration

package main

import (
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A command run as root, by sudo, can't be signalled, nor its environment and
// its files read.
func TestEnd_KeepsTheDirectoryForACommandThatCantBeSignalled(t *testing.T) {
	stdin, open, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close() })
	var sent []syscall.Signal
	stops := make(chan os.Signal, 1)
	stops <- syscall.SIGTERM
	// It ends once its input does.
	c := &command{
		cmd:      &exec.Cmd{Path: "/bin/cat", Args: []string{"cat"}, Stdin: stdin},
		stops:    stops,
		patience: time.Minute,
		signal: func(_ int, sig syscall.Signal) error {
			sent = append(sent, sig)
			return syscall.EPERM
		},
	}
	r := &scratchRun{dir: scratchDir{path: t.TempDir()}, command: c, leaving: time.Millisecond}
	r.look = r.stillUsing

	_, ran := c.run()
	left := r.end()

	pid := "process " + strconv.Itoa(c.cmd.Process.Pid)
	if ran == nil || !strings.Contains(ran.Error(), pid) || !strings.Contains(ran.Error(), "left running") {
		t.Errorf("run() = %v, want it to say %s is left running", ran, pid)
	}
	if left == nil || !strings.HasSuffix(left.Error(), r.dir.path+", which is left there: "+pid) {
		t.Errorf("end() = %v, want it to name %s and %s", left, r.dir.path, pid)
	}
	if want := []syscall.Signal{syscall.SIGTERM}; !slices.Equal(sent, want) {
		t.Errorf("sent %v, want %v alone", sent, want)
	}

	if err := open.Close(); err != nil {
		t.Fatal(err)
	}
	r.leaving = time.Minute
	if err := r.end(); err != nil {
		t.Errorf("end() = %v once the command had ended, want the directory removed", err)
	}
}
