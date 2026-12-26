package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// command is what a run is for, a program in the run's own process group, so
// the kernel gives both every key typed at the terminal that signals, and
// stops and continues both.
type command struct {
	cmd   *exec.Cmd
	stops <-chan os.Signal
	// typed reports a terminal to type at. An INT or a QUIT is then taken for a
	// key there, which reached the command too.
	typed bool
	// patience is how long the command is given to end once it is signalled.
	patience time.Duration
	// signal is unix.Kill but in tests.
	signal func(pid int, sig syscall.Signal) error
	// overdue fires once patience has passed, nil until the command is signalled.
	overdue <-chan time.Time
	// ended is how the command ended, once it has.
	ended *syscall.WaitStatus
}

// run runs the command to its end and returns its exit code, or starts nothing
// when a signal has already stopped the run.
func (c *command) run() (int, error) {
	if sig, ok := queued(c.stops); ok {
		return signalled(sig), nil
	}
	if err := c.cmd.Start(); err != nil {
		return 1, err
	}
	return c.await()
}

// await waits for the command, started, to end and returns its exit code,
// passing on each signal that stops the run but one typed. A command that
// outlasts patience after the first is killed. One that can't be signalled is
// left running.
func (c *command) await() (int, error) {
	children := make(chan os.Signal, 1)
	signal.Notify(children, syscall.SIGCHLD)
	defer signal.Stop(children)
	// Typed or not, it came before the command was there to get it.
	if sig, ok := queued(c.stops); ok {
		if err := c.pass(sig); err != nil {
			return 1, err
		}
	}
	for {
		// The command is reaped here, where it is signalled, and by nothing
		// beside, so a signal never goes to a pid that has passed to another.
		running, err := c.running()
		if err != nil {
			return 1, err
		}
		if !running {
			return exitCode(*c.ended), nil
		}
		select {
		case <-children:
		case sig := <-c.stops:
			if !c.typed || sig != syscall.SIGINT && sig != syscall.SIGQUIT {
				err = c.pass(sig.(syscall.Signal))
			}
		case <-c.overdue:
			err = c.send(syscall.SIGKILL)
		}
		if err != nil {
			return 1, err
		}
	}
}

// pass sends the command a signal that stops the run.
func (c *command) pass(sig syscall.Signal) error {
	if c.overdue == nil {
		c.overdue = time.After(c.patience)
	}
	return c.send(sig)
}

func (c *command) send(sig syscall.Signal) error {
	if err := c.signal(c.cmd.Process.Pid, sig); err != nil {
		return fmt.Errorf("the command, process %d, is left running: it can't be sent %s: %w", c.cmd.Process.Pid, unix.SignalName(sig), err)
	}
	return nil
}

// running reports whether the command has yet to end, reaping it once it has.
func (c *command) running() (bool, error) {
	for c.ended == nil {
		var status syscall.WaitStatus
		pid, err := syscall.Wait4(c.cmd.Process.Pid, &status, syscall.WNOHANG, nil)
		switch {
		case errors.Is(err, syscall.EINTR):
		case err != nil:
			return false, fmt.Errorf("wait for the command: %w", err)
		case pid == 0:
			return true, nil
		default:
			c.ended = &status
		}
	}
	return false, nil
}
