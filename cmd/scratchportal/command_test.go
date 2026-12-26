package main

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// newTyped is a command run from a terminal, at which a Ctrl-C has been typed
// that nothing has read.
func newTyped(argv ...string) *command {
	stops := make(chan os.Signal, 1)
	stops <- syscall.SIGINT
	return &command{cmd: exec.Command(argv[0], argv[1:]...), stops: stops, typed: true, patience: time.Minute, signal: unix.Kill}
}

func TestCommand_IsNotStartedOnceTheRunHasBeenStopped(t *testing.T) {
	c := newTyped("/usr/bin/true")

	code, err := c.run()

	if code != 130 || err != nil {
		t.Errorf("run() = %d, %v; want an INT's code, 130", code, err)
	}
	if c.cmd.Process != nil {
		t.Errorf("run() started process %d, want nothing", c.cmd.Process.Pid)
	}
}

func TestCommand_IsPassedAKeyTypedBeforeItWasThereToGetIt(t *testing.T) {
	c := newTyped("/bin/sleep", "5")
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}

	code, err := c.await()

	if code != 130 || err != nil {
		t.Errorf("await() = %d, %v; want the command ended by the INT, 130", code, err)
	}
}
