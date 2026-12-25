package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/leeovery/portal/internal/proctable"
	"golang.org/x/sys/unix"
)

// patience is how long a stopped job is given to go before it is asked harder.
const patience = time.Second

// job is a command run in a process group of its own, as a shell runs one: a
// signal can reach everything it runs and nothing it doesn't, and Ctrl-C and
// Ctrl-Z reach it and not this process, which would count each twice.
type job struct {
	cmd   *exec.Cmd
	stops <-chan os.Signal
	// stopWith is sent in place of the signal that stops the run, when it isn't
	// zero.
	stopWith syscall.Signal
	// terminal is the terminal the job works in, nil for none.
	terminal *terminal
}

// run runs the job to its end and returns its exit code, or 128 and the signal
// that ended it or the run. A stop goes to the whole group, and it returns once
// the group has gone.
func (j job) run() (int, error) {
	children, resumed := make(chan os.Signal, 1), make(chan os.Signal, 1)
	signal.Notify(children, syscall.SIGCHLD)
	defer signal.Stop(children)
	signal.Notify(resumed, syscall.SIGCONT)
	defer signal.Stop(resumed)

	j.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// One that came before the job did.
	select {
	case sig := <-j.stops:
		return stoppedBy(sig), nil
	default:
	}
	if err := j.cmd.Start(); err != nil {
		return 1, err
	}
	if j.terminal.isOurs() && j.terminal.interactive {
		j.terminal.give(j.group())
	}
	defer j.terminal.take()

	for {
		status, changed, err := j.poll()
		switch {
		case err != nil:
			return 1, err
		case !changed:
		case status.Exited():
			return status.ExitStatus(), nil
		case status.Signaled():
			return 128 + int(status.Signal()), nil
		default:
			j.suspend(stoppedWith(status))
			continue
		}
		select {
		case <-children:
		case <-resumed:
			j.resume()
		case sig := <-j.stops:
			j.end(sig)
			return stoppedBy(sig), nil
		}
	}
}

func stoppedBy(sig os.Signal) int { return 128 + int(sig.(syscall.Signal)) }

// group is the job's process group, which it leads.
func (j job) group() int { return j.cmd.Process.Pid }

// poll reports whether the job has exited or stopped since the last one, and
// how. The job is reaped here and in end alone, which nothing runs beside, so
// its group's id can't have passed to another while a signal is sent there.
func (j job) poll() (status unix.WaitStatus, changed bool, err error) {
	for {
		pid, err := unix.Wait4(j.group(), &status, unix.WNOHANG|unix.WUNTRACED, nil)
		switch {
		case errors.Is(err, unix.EINTR):
		case err != nil:
			return 0, false, fmt.Errorf("wait for %s: %w", j.cmd.Path, err)
		default:
			return status, pid != 0, nil
		}
	}
}

// stoppedWith is the signal that stopped a job neither exited nor signalled.
// x/sys's own reading takes a stop by SIGSTOP on darwin for a continue.
func stoppedWith(status unix.WaitStatus) syscall.Signal { return syscall.Signal(status >> 8) }

func (j job) signal(sig syscall.Signal) { _ = unix.Kill(-j.group(), sig) }

// end sends the group sig, then what an interactive shell or a command that
// ignores sig still answers, until nothing in it is left. The leader, a zombie
// until the end, keeps the group's id from passing to another.
func (j job) end(stop os.Signal) {
	sig := stop.(syscall.Signal)
	if j.stopWith != 0 {
		sig = j.stopWith
	}
	for _, sig := range []syscall.Signal{sig, syscall.SIGHUP, syscall.SIGKILL} {
		j.signal(sig)
		j.signal(syscall.SIGCONT)
		if j.emptied(patience) {
			_, _ = unix.Wait4(j.group(), nil, 0, nil)
			return
		}
	}
}

// emptied waits up to within for every process of the group to have exited.
func (j job) emptied(within time.Duration) bool {
	return poll(within, func() bool {
		procs, err := proctable.List()
		if err != nil {
			return false
		}
		for _, p := range procs {
			if p.Group == j.group() && !p.Gone {
				return false
			}
		}
		return true
	})
}

// poll asks done until it holds or within has passed, and reports whether it
// held.
func poll(within time.Duration, done func() bool) bool {
	for deadline := time.Now().Add(within); ; time.Sleep(20 * time.Millisecond) {
		if done() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

// suspend answers a stop of the job. One stopped for using a terminal it
// hasn't been given is given it. Any other, as Ctrl-Z, stops this process too,
// so the shell it was run from sees its job stop, and takes the terminal back.
// Without a terminal there is no such shell, and the job is left as it is.
func (j job) suspend(sig syscall.Signal) {
	if j.terminal == nil {
		return
	}
	if (sig == syscall.SIGTTIN || sig == syscall.SIGTTOU) && j.terminal.isOurs() {
		j.terminal.give(j.group())
		j.signal(syscall.SIGCONT)
		return
	}
	j.terminal.take()
	_ = unix.Kill(os.Getpid(), syscall.SIGSTOP)
}

// resume carries on after this process was stopped, in the foreground or, as
// bg has it, not.
func (j job) resume() {
	if j.terminal.isOurs() {
		j.terminal.give(j.group())
	}
	j.signal(syscall.SIGCONT)
}

// terminal is this process's controlling terminal. A nil one is none.
type terminal struct {
	file *os.File
	// interactive reports that the command's input and output are both a
	// terminal. One with either elsewhere, as beside a pager in a pipeline, is
	// given the terminal only when it asks for it.
	interactive bool
	// lent is whether a job has the terminal.
	lent bool
}

func openTerminal() *terminal {
	file, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil
	}
	return &terminal{file: file, interactive: term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd())}
}

// isOurs reports whether this process's group is the terminal's foreground.
func (t *terminal) isOurs() bool {
	if t == nil {
		return false
	}
	group, err := unix.IoctlGetInt(int(t.file.Fd()), unix.TIOCGPGRP)
	return err == nil && group == unix.Getpgrp()
}

func (t *terminal) give(group int) {
	t.lent = unix.IoctlSetPointerInt(int(t.file.Fd()), unix.TIOCSPGRP, group) == nil
}

// take takes back a terminal lent. The kernel stops a process that does so
// from the background unless it ignores TTOU, and only then, or a command
// started since would ignore it too.
func (t *terminal) take() {
	if t == nil || !t.lent {
		return
	}
	signal.Ignore(syscall.SIGTTOU)
	defer signal.Reset(syscall.SIGTTOU)
	_ = unix.IoctlSetPointerInt(int(t.file.Fd()), unix.TIOCSPGRP, unix.Getpgrp())
	t.lent = false
}
