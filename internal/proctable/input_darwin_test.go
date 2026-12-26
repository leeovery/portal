package proctable_test

import (
	"cmp"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/proctest"
)

func TestReadsTerminal(t *testing.T) {
	pipe, unwritten, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pipe.Close(), unwritten.Close() })
	// Each runs on a terminal of its own, which it reads unless it is given
	// another input or its shell gives it one.
	for _, tt := range []struct {
		name, redirect string
		input          *os.File
		want           bool
	}{
		{name: "its terminal, by name", want: true},
		{name: "its terminal, as /dev/tty", redirect: "</dev/tty", want: true},
		{name: "/dev/null", redirect: "</dev/null"},
		{name: "a file", redirect: "</etc/hosts"},
		{name: "a pipe", input: pipe},
		{name: "no input at all", redirect: "<&-"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ptmx, tty, err := pty.Open()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = ptmx.Close() })
			cmd := exec.Command("/bin/sh", "-c", "exec /bin/sleep 30 "+tt.redirect)
			cmd.Stdin = cmp.Or(tt.input, tty)
			// The first of ExtraFiles is the child's descriptor 3.
			cmd.ExtraFiles = []*os.File{tty}
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 3}
			pid := proctest.Start(t, cmd, "").PID()
			_ = tty.Close()
			// Its shell has given it its input once it is a sleep.
			var p proctable.Process
			for deadline := time.Now().Add(10 * time.Second); p.Command != "sleep" && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
				if p, err = proctable.Read(pid); err != nil {
					t.Fatal(err)
				}
			}

			if got, err := proctable.ReadsTerminal(pid); err != nil || got != tt.want || !p.Terminal {
				t.Errorf("ReadsTerminal of %+v = %v, %v; want %v, on a terminal", p, got, err, tt.want)
			}
		})
	}

	t.Run("a process reaped is gone", func(t *testing.T) {
		child := exec.Command("/usr/bin/true")
		if err := child.Run(); err != nil {
			t.Fatal(err)
		}
		if got, err := proctable.ReadsTerminal(child.Process.Pid); got || !errors.Is(err, proctable.ErrGone) {
			t.Errorf("ReadsTerminal(reaped) = %v, %v; want ErrGone", got, err)
		}
	})

	t.Run("another user's running process is unreadable, and not gone", func(t *testing.T) {
		if got, err := proctable.ReadsTerminal(1); got || err == nil || errors.Is(err, proctable.ErrGone) {
			t.Errorf("ReadsTerminal(launchd) = %v, %v; want an error other than ErrGone", got, err)
		}
	})
}
