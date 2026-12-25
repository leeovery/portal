//go:build integration

package main_test

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/proctest"
)

// screen is a process on a terminal the test types at.
type screen struct {
	*proctest.Held
	tty *os.File

	mu  sync.Mutex
	out bytes.Buffer
}

func onTerminal(t *testing.T, cmd *exec.Cmd) *screen {
	t.Helper()
	ours, theirs, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = theirs, theirs, theirs
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	s := &screen{tty: ours, Held: proctest.Start(t, cmd, "")}
	_ = theirs.Close()
	t.Cleanup(func() { _ = ours.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ours.Read(buf)
			s.mu.Lock()
			s.out.Write(buf[:n])
			s.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return s
}

func (s *screen) shown() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.ReplaceAll(s.out.String(), "\r\n", "\n")
}

func (s *screen) await(t *testing.T, want string) {
	t.Helper()
	if !harnesstest.PollUntil(t, slow, 20*time.Millisecond, func() bool { return strings.Contains(s.shown(), want) }) {
		t.Fatalf("the terminal never showed %q:\n%s", want, s.shown())
	}
}

func (s *screen) typed(t *testing.T, keys string) {
	t.Helper()
	if _, err := s.tty.WriteString(keys); err != nil {
		t.Fatal(err)
	}
}

// awaitDir is the run's directory, once its command has shown it after "in ".
func (s *screen) awaitDir(t *testing.T) string {
	t.Helper()
	s.await(t, "\nin /")
	_, rest, _ := strings.Cut(s.shown(), "\nin ")
	zmxDir, _, _ := strings.Cut(rest, " ")
	return ownDir(t, zmxDir)
}

// ends waits for the process to end and checks its exit code.
func (s *screen) ends(t *testing.T, want int) {
	t.Helper()
	select {
	case <-s.Exited():
	case <-time.After(slow):
		t.Fatalf("it never ended:\n%s", s.shown())
	}
	if status := s.Status(t); !status.Exited() || status.ExitStatus() != want {
		t.Errorf("it ended with %+v, want exit code %d:\n%s", status, want, s.shown())
	}
}

const (
	ctrlC = "\x03"
	ctrlZ = "\x1a"
	// showDir is what awaitDir reads.
	showDir = `echo; echo "in $ZMX_DIR "; `
)

func TestScriptGivesItsCommandTheTerminalAgainstZmx(t *testing.T) {
	t.Run("a Ctrl-C ends a command it ends, and the run with it", func(t *testing.T) {
		s := onTerminal(t, script(t, "/bin/sh", "-c", showDir+"exec sleep 300"))
		dir := s.awaitDir(t)

		s.typed(t, ctrlC)

		s.ends(t, 130)
		assertGone(t, dir)
	})

	t.Run("a Ctrl-C reaches a command that answers it once, and the run goes on", func(t *testing.T) {
		wait, open := gate(t)
		s := onTerminal(t, script(t, "/bin/sh", "-c", `n=0; trap 'n=$((n + 1)); echo "asked $n"' INT; `+showDir+wait+`; echo "asked $n in all"`))
		dir := s.awaitDir(t)

		s.typed(t, ctrlC)

		s.await(t, "asked 1")
		open()
		s.await(t, "asked 1 in all")
		s.ends(t, 0)
		assertGone(t, dir)
	})

	t.Run("with no command it opens the picker, which Ctrl-C quits", func(t *testing.T) {
		s := onTerminal(t, script(t))
		s.await(t, "Projects")

		s.typed(t, ctrlC)

		s.ends(t, 0)
	})

	t.Run("a shell in it keeps Ctrl-C and Ctrl-Z for its own commands", func(t *testing.T) {
		s := onTerminal(t, script(t, "/bin/bash", "--norc", "--noprofile", "-i"))
		s.typed(t, showDir+"\n")
		dir := s.awaitDir(t)

		s.typed(t, "echo to interrupt; sleep 300\n")
		s.await(t, "\nto interrupt")
		s.typed(t, ctrlC)
		s.typed(t, "echo to stop; sleep 301\n")
		s.await(t, "\nto stop")
		s.typed(t, ctrlZ)
		s.await(t, "Stopped")
		s.typed(t, "kill %1; echo still $((40 + 2))\n")
		s.await(t, "still 42")
		s.typed(t, "exit 0\n")
		s.typed(t, "exit 0\n")

		s.ends(t, 0)
		assertGone(t, dir)
	})

	t.Run("a Ctrl-Z hands back the shell it was run from, and fg carries on", func(t *testing.T) {
		wait, open := gate(t)
		run := script(t, "/bin/sh", "-c", showDir+wait+`; read -r line; echo "read $line"`)
		shell := exec.Command("/bin/bash", "--norc", "--noprofile", "-i")
		shell.Dir, shell.Env = run.Dir, append(run.Env, "SCRIPT="+run.Path, "COMMAND="+run.Args[3])
		s := onTerminal(t, shell)
		s.typed(t, `"$SCRIPT" /bin/sh -c "$COMMAND"`+"\n")
		dir := s.awaitDir(t)

		s.typed(t, ctrlZ)
		s.await(t, "Stopped")
		s.typed(t, "echo back $((40 + 2))\n")
		s.await(t, "back 42")
		open()
		s.typed(t, "fg\n")
		s.typed(t, "typed after\n")
		s.await(t, "read typed after")
		s.typed(t, "echo code $?; exit 0\n")
		s.await(t, "code 0")

		s.ends(t, 0)
		assertGone(t, dir)
	})

	t.Run("one stopped alone leaves nothing", func(t *testing.T) {
		s := onTerminal(t, script(t, "/bin/bash", "--norc", "--noprofile", "-i"))
		s.typed(t, showDir+"\n")
		dir := s.awaitDir(t)

		if err := s.Signal(s.PID(), syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}

		s.ends(t, 128+int(syscall.SIGTERM))
		assertGone(t, dir)
	})
}
