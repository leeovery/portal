package main

import (
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"
)

// terminal is this process's controlling terminal. A nil one is none.
type terminal struct {
	file *os.File
	// modes are what restore puts back, nil for none.
	modes *term.State
}

// openTerminal opens the terminal and takes its modes, unless the command reads
// or writes elsewhere: in a pipeline they may be those of a pager beside it.
func openTerminal() *terminal {
	file, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil
	}
	t := &terminal{file: file}
	if term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()) {
		t.modes, _ = term.GetState(file.Fd())
	}
	return t
}

// restore puts back the modes the command was given, unless another program
// has the terminal by now. A shell that took it and was killed leaves it to a
// process group nobody is in.
func (t *terminal) restore() {
	if t == nil || t.modes == nil {
		return
	}
	group, err := unix.IoctlGetInt(int(t.file.Fd()), unix.TIOCGPGRP)
	// Signal 0 sends nothing: it asks whether the group is there.
	if err != nil || group != unix.Getpgrp() && !errors.Is(unix.Kill(-group, 0), unix.ESRCH) {
		return
	}
	// Or the kernel would stop this process for it, outside the foreground.
	signal.Ignore(syscall.SIGTTOU)
	defer signal.Reset(syscall.SIGTTOU)
	_ = term.Restore(t.file.Fd(), t.modes)
}
