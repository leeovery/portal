//go:build darwin || linux

package cmd

import (
	"os"

	"golang.org/x/sys/unix"
)

// holdTTYInput turns off the terminal's echo and its signal generation, so
// what is typed reaches its next reader unshown, Ctrl-C, Ctrl-\ and Ctrl-Z as
// bytes among it, and returns the release, which puts both back as they were.
// Neither way discards what is queued, and line editing is left alone: turned
// off and on again, it would have the terminal echo the queue as it went back.
func holdTTYInput(fd int) (release func() error, err error) {
	const held = unix.ECHO | unix.ISIG
	was, err := unix.IoctlGetTermios(fd, ioctlReadTermios)
	if err != nil {
		return nil, err
	}
	modes := *was
	modes.Lflag &^= held
	if err := unix.IoctlSetTermios(fd, ioctlWriteTermios, &modes); err != nil {
		return nil, err
	}
	return func() error {
		modes, err := unix.IoctlGetTermios(fd, ioctlReadTermios)
		if err != nil {
			return err
		}
		modes.Lflag |= was.Lflag & held
		return unix.IoctlSetTermios(fd, ioctlWriteTermios, modes)
	}, nil
}

// cookTTYInput turns on what a shell needs of a terminal another program left
// raw or held: line editing, echo, signal generation, CR-to-NL input and flow
// control, and output processing.
func cookTTYInput(fd int) error {
	modes, err := unix.IoctlGetTermios(fd, ioctlReadTermios)
	if err != nil {
		return err
	}
	modes.Lflag |= unix.ICANON | unix.ECHO | unix.ECHOE | unix.ECHOK | unix.ISIG | unix.IEXTEN
	modes.Iflag |= unix.ICRNL | unix.IXON
	modes.Oflag |= unix.OPOST | unix.ONLCR
	return unix.IoctlSetTermios(fd, ioctlWriteTermios, modes)
}

func cookStdinInput() error {
	return cookTTYInput(int(os.Stdin.Fd()))
}

func holdStdinInput() (release func() error, err error) {
	return holdTTYInput(int(os.Stdin.Fd()))
}
