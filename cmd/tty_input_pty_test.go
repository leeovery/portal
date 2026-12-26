//go:build darwin

package cmd

import (
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func modesOf(t *testing.T, fd int) unix.Termios {
	t.Helper()
	modes, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		t.Fatalf("read the pty's modes: %v", err)
	}
	return *modes
}

func hold(t *testing.T, fd int) (release func() error) {
	t.Helper()
	release, err := holdTTYInput(fd)
	if err != nil {
		t.Fatalf("holdTTYInput: %v", err)
	}
	return release
}

func typeInto(t *testing.T, master *os.File, typed string) {
	t.Helper()
	if _, err := master.WriteString(typed); err != nil {
		t.Fatalf("type into the pty: %v", err)
	}
}

// shownOn is what the terminal shows by the time marker, written as the
// session's program would, reaches it.
func shownOn(t *testing.T, master, slave *os.File, marker string) string {
	t.Helper()
	if _, err := slave.WriteString(marker); err != nil {
		t.Fatalf("write to the pty: %v", err)
	}
	var shown []byte
	buf := make([]byte, 256)
	for len(shown) < len(marker) || string(shown[len(shown)-len(marker):]) != marker {
		n, err := master.Read(buf)
		if err != nil {
			t.Fatalf("read the terminal: %v", err)
		}
		shown = append(shown, buf[:n]...)
	}
	return string(shown)
}

func TestHoldTTYInput_RealPTY(t *testing.T) {
	t.Run("it turns echo and signal generation off alone, and its release puts them back", func(t *testing.T) {
		_, slave := openPTY(t)
		fd := descriptorOf(t, slave)
		before := modesOf(t, fd)
		if before.Lflag&unix.ECHO == 0 || before.Lflag&unix.ISIG == 0 {
			t.Fatalf("local modes = %#x, want both on before the hold", before.Lflag)
		}

		release := hold(t, fd)

		want := before
		want.Lflag &^= unix.ECHO | unix.ISIG
		if got := modesOf(t, fd); got != want {
			t.Errorf("held modes = %+v, want %+v", got, want)
		}
		if err := release(); err != nil {
			t.Fatalf("release: %v", err)
		}
		if got := modesOf(t, fd); got != before {
			t.Errorf("released modes = %+v, want %+v", got, before)
		}
	})

	t.Run("its release gives back no more than it took", func(t *testing.T) {
		_, slave := openPTY(t)
		fd := descriptorOf(t, slave)
		quiet := modesOf(t, fd)
		quiet.Lflag &^= unix.ECHO
		if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, &quiet); err != nil {
			t.Fatal(err)
		}

		if err := hold(t, fd)(); err != nil {
			t.Fatalf("release: %v", err)
		}

		if got := modesOf(t, fd); got != quiet {
			t.Errorf("released modes = %+v, want echo off still, %+v", got, quiet)
		}
	})

	t.Run("what is typed meanwhile is shown by no one, and read whole after the release", func(t *testing.T) {
		master, slave := openPTY(t)
		release := hold(t, descriptorOf(t, slave))

		typeInto(t, master, "fix the tests\n")
		typeInto(t, master, "\x03\x1c\x1a\n")
		if err := release(); err != nil {
			t.Fatalf("release: %v", err)
		}

		if got := shownOn(t, master, slave, "$ "); got != "$ " {
			t.Errorf("the terminal shows %q, want the program's own output alone", got)
		}
		if got := string(readWithin(t, slave)); got != "fix the tests\n" {
			t.Errorf("the program reads %q first, want what was typed", got)
		}
		if got := string(readWithin(t, slave)); got != "\x03\x1c\x1a\n" {
			t.Errorf("the program reads %q next, want the keys as bytes", got)
		}
	})

	t.Run("Ctrl-C ends nothing while held, and ends the program again once released", func(t *testing.T) {
		master, slave := openPTY(t)
		go func() { _, _ = io.Copy(io.Discard, master) }()
		release := hold(t, descriptorOf(t, slave))
		// The terminal's own session leader: Ctrl-C reaches it as it would a
		// session's program.
		program := exec.Command("/bin/sleep", "5")
		program.Stdin, program.Stdout, program.Stderr = slave, slave, slave
		program.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
		if err := program.Start(); err != nil {
			t.Fatal(err)
		}
		ended := make(chan struct{})
		go func() { _ = program.Wait(); close(ended) }()
		t.Cleanup(func() { _ = program.Process.Kill(); <-ended })

		typeInto(t, master, "\x03")
		if endsWithin(ended, 300*time.Millisecond) {
			t.Fatal("Ctrl-C ended the program while the terminal was held")
		}
		if err := release(); err != nil {
			t.Fatalf("release: %v", err)
		}
		typeInto(t, master, "\x03")
		if !endsWithin(ended, 2*time.Second) {
			t.Error("Ctrl-C ended nothing once the terminal was released")
		}
	})

	t.Run("a stdin that is no terminal is refused", func(t *testing.T) {
		f, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		if _, err := holdTTYInput(int(f.Fd())); err == nil {
			t.Error("holdTTYInput = nil, want a refusal")
		}
	})
}

// An older build's resume panel leaves its session's terminal raw and silent.
func TestCookTTYInput_RealPTY(t *testing.T) {
	_, slave := openPTY(t)
	fd := descriptorOf(t, slave)
	want := modesOf(t, fd)
	want.Lflag |= unix.ICANON | unix.ECHO | unix.ECHOE | unix.ECHOK | unix.ISIG | unix.IEXTEN
	want.Iflag |= unix.ICRNL | unix.IXON
	want.Oflag |= unix.OPOST | unix.ONLCR
	raw := want
	raw.Lflag &^= unix.ICANON | unix.ECHO | unix.ECHOE | unix.ECHOK | unix.ISIG | unix.IEXTEN
	raw.Iflag &^= unix.ICRNL | unix.IXON
	raw.Oflag &^= unix.OPOST | unix.ONLCR
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, &raw); err != nil {
		t.Fatal(err)
	}

	if err := cookTTYInput(fd); err != nil {
		t.Fatalf("cookTTYInput: %v", err)
	}

	if got := modesOf(t, fd); got != want {
		t.Errorf("modes = %+v, want %+v: what a shell needs, and nothing else changed", got, want)
	}
}
