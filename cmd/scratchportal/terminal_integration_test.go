//go:build integration

package main_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unicode"

	"github.com/creack/pty"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/proctest"
	"golang.org/x/sys/unix"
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

// shows waits for the terminal to show want.
func (s *screen) shows(t *testing.T, want string) {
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

// said is what the terminal shows on a line of its own after word, up to the
// next space.
func (s *screen) said(t *testing.T, word string) string {
	t.Helper()
	line := regexp.MustCompile(`(?m)^` + word + ` (\S+) `)
	var said []string
	if !harnesstest.PollUntil(t, slow, 20*time.Millisecond, func() bool {
		said = line.FindStringSubmatch(s.shown())
		return said != nil
	}) {
		t.Fatalf("the terminal never showed what comes after %q:\n%s", word, s.shown())
	}
	return said[1]
}

// dir is the run's directory, once its command has said where it is.
func (s *screen) dir(t *testing.T) string {
	t.Helper()
	return ownDir(t, s.said(t, "in"))
}

// modes are the terminal's, but for PENDIN, which the kernel sets of itself.
func (s *screen) modes(t *testing.T) unix.Termios {
	t.Helper()
	modes, err := unix.IoctlGetTermios(int(s.tty.Fd()), unix.TIOCGETA)
	if err != nil {
		t.Fatal(err)
	}
	modes.Lflag &^= unix.PENDIN
	return *modes
}

// atPrompt waits for a shell to read a line, and returns the modes it does it
// in: it takes each key by itself.
func (s *screen) atPrompt(t *testing.T) (modes unix.Termios) {
	t.Helper()
	if !harnesstest.PollUntil(t, slow, 20*time.Millisecond, func() bool {
		modes = s.modes(t)
		return modes.Lflag&unix.ICANON == 0
	}) {
		t.Fatalf("no shell ever read a line:\n%s", s.shown())
	}
	return modes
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
	ctrlC         = "\x03"
	ctrlZ         = "\x1a"
	ctrlBackslash = "\x1c"
	// sayDir is what dir reads.
	sayDir = `echo; echo "in $ZMX_DIR "; `
	// manyLines is more than a pager shows at once.
	manyLines = `n=0; while [ $((n += 1)) -le 500 ]; do echo "line $n "; done; `
)

func TestScriptsCommandHasTheTerminalToItselfAgainstZmx(t *testing.T) {
	t.Run("a Ctrl-C ends a command it ends, and the run with it", func(t *testing.T) {
		s := onTerminal(t, quick(t, "/bin/sh", "-c", sayDir+"exec /bin/sleep 300"))
		dir := s.dir(t)

		s.typed(t, ctrlC)

		s.ends(t, 130)
		assertGone(t, dir)
	})

	t.Run("a key reaches a command that answers it once, and the run goes on", func(t *testing.T) {
		held := newGate(t)
		s := onTerminal(t, quick(t, "/usr/bin/perl", "-e", fmt.Sprintf(`
			$| = 1;
			$SIG{INT} = sub { print "asked ", ++$asked, "\n" };
			$SIG{QUIT} = sub { print "urged ", ++$urged, "\n" };
			print "\nin $ENV{ZMX_DIR} \n";
			select undef, undef, undef, 0.1 until -e "%s" or time > $^T + 600;
			print "asked $asked and urged $urged in all\n"`, held.file())))
		dir := s.dir(t)

		// To the script alone, neither is a key.
		for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGQUIT} {
			if err := s.Signal(s.PID(), sig); err != nil {
				t.Fatal(err)
			}
		}
		s.typed(t, ctrlC)
		s.shows(t, "asked 1")
		s.typed(t, ctrlBackslash)
		s.shows(t, "urged 1")

		held.open(t)
		s.shows(t, "asked 1 and urged 1 in all")
		s.ends(t, 0)
		assertGone(t, dir)
	})

	t.Run("with no command it opens the picker, which Ctrl-C quits", func(t *testing.T) {
		s := onTerminal(t, quick(t))
		s.shows(t, "No sessions. n starts one.")

		s.typed(t, ctrlC)

		s.ends(t, 0)
	})

	t.Run("a Ctrl-Z with no shell above stops nothing", func(t *testing.T) {
		s := onTerminal(t, quick(t, "/bin/sh", "-c", sayDir+`read -r line; echo "read $line"`))
		dir := s.dir(t)

		s.typed(t, ctrlZ)
		s.typed(t, "typed after\n")

		s.shows(t, "read typed after")
		s.ends(t, 0)
		assertGone(t, dir)
	})

	t.Run("a shell in it keeps Ctrl-C and Ctrl-Z for its own commands", func(t *testing.T) {
		s := onTerminal(t, quick(t, "/bin/bash", "--norc", "--noprofile", "-i"))
		s.typed(t, sayDir+"\n")
		dir := s.dir(t)

		// Each command says for itself that it runs: a bash loses a key typed as it
		// starts one.
		s.typed(t, "/bin/sh -c 'echo to interrupt; exec /bin/sleep 300'\n")
		s.shows(t, "\nto interrupt")
		s.typed(t, ctrlC)
		s.typed(t, "/bin/sh -c 'echo to stop; exec /bin/sleep 301'\n")
		s.shows(t, "\nto stop")
		s.typed(t, ctrlZ)
		s.shows(t, "Stopped")
		s.typed(t, "kill %1; echo still $((40 + 2))\n")
		s.shows(t, "still 42")
		s.typed(t, "exit 0\n")
		s.typed(t, "exit 0\n")

		s.ends(t, 0)
		assertGone(t, dir)
	})
}

// shells are those a person runs the script from, each starting with none of
// their files, and what each says as a job stops.
var shells = map[string]struct {
	argv    []string
	stopped string
}{
	"bash": {[]string{"/bin/bash", "--norc", "--noprofile", "-i"}, "Stopped"},
	"zsh":  {[]string{"/bin/zsh", "-f", "-i"}, "suspended"},
}

// under is an interactive shell on a terminal, in which the line
// "$SCRIPT" /bin/sh -c "$COMMAND" runs the script with command.
func under(t *testing.T, shell []string, command string) *screen {
	t.Helper()
	run := quick(t, "/bin/sh", "-c", command)
	cmd := exec.Command(shell[0], shell[1:]...)
	cmd.Dir, cmd.Env = run.Dir, append(run.Env, "SCRIPT="+run.Path, "COMMAND="+command)
	return onTerminal(t, cmd)
}

const runCommand = `"$SCRIPT" /bin/sh -c "$COMMAND"`

func TestScriptIsAJobOfTheShellItIsRunFromAgainstZmx(t *testing.T) {
	for name, shell := range shells {
		t.Run(name+" is handed back by Ctrl-Z, and fg carries on", func(t *testing.T) {
			held := newGate(t)
			s := under(t, shell.argv, sayDir+held.shell()+`; read -r line; echo "read $line"`)
			s.typed(t, runCommand+"\n")
			dir := s.dir(t)

			s.typed(t, ctrlZ)
			s.shows(t, shell.stopped)
			s.typed(t, "echo back $((40 + 2))\n")
			s.shows(t, "back 42")
			held.open(t)
			s.typed(t, "fg\n")
			s.typed(t, "typed after\n")
			s.shows(t, "read typed after")
			s.typed(t, "echo code $?; exit 0\n")
			s.shows(t, "code 0")

			s.ends(t, 0)
			assertGone(t, dir)
		})

		t.Run(name+" is handed back by Ctrl-C", func(t *testing.T) {
			s := under(t, shell.argv, sayDir+"exec /bin/sleep 300")
			s.typed(t, runCommand+"\n")
			dir := s.dir(t)

			s.typed(t, ctrlC)
			awaitGone(t, dir)
			s.typed(t, "echo code $?; exit 0\n")

			s.shows(t, "code 130")
			s.ends(t, 0)
		})
	}

	t.Run("a pager it is piped to keeps the terminal once the run has ended", func(t *testing.T) {
		s := under(t, shells["bash"].argv, sayDir+manyLines)
		s.typed(t, runCommand+" | /usr/bin/less\n")
		dir := s.dir(t)
		awaitGone(t, dir)

		// less alone reads a key with no newline after it.
		s.typed(t, "G")
		s.shows(t, "line 500 ")
		s.typed(t, "q")
		s.typed(t, "echo back $((40 + 2)); exit 0\n")

		s.shows(t, "back 42")
		s.ends(t, 0)
	})

	t.Run("one that ends in the background leaves the shell's terminal alone", func(t *testing.T) {
		held := newGate(t)
		s := under(t, shells["bash"].argv, sayDir+held.shell())
		s.typed(t, runCommand+"\n")
		dir := s.dir(t)
		s.typed(t, ctrlZ)
		s.shows(t, "Stopped")
		s.typed(t, "bg; echo back $((40 + 2))\n")
		s.shows(t, "back 42")
		prompting := s.atPrompt(t)

		held.open(t)
		awaitGone(t, dir)

		if got := s.modes(t); got != prompting {
			t.Errorf("the terminal's modes = %+v, want them as the shell set them, %+v", got, prompting)
		}
		s.typed(t, "exit 0\n")
		s.ends(t, 0)
	})
}

// The pager's modes, taken before the command and put back after it, would be
// what the shell's next command finds.
func TestScriptPutsBackNoModesOfAPagerThatQuitBeforeItAgainstZmx(t *testing.T) {
	held := newGate(t)
	s := under(t, shells["bash"].argv, sayDir+manyLines+held.shell())
	before := s.modesOfACommand(t, "before")
	s.typed(t, runCommand+" | /usr/bin/less\n")
	dir := s.dir(t)
	s.typed(t, "q")

	held.open(t)
	awaitGone(t, dir)

	if got := s.modesOfACommand(t, "after"); got != before {
		t.Errorf("the shell's next command finds the terminal's modes %s, want them as they were, %s", got, before)
	}
}

// modesOfACommand is the modes the shell's next command finds, which it shows
// after word.
func (s *screen) modesOfACommand(t *testing.T, word string) string {
	t.Helper()
	s.typed(t, `echo; echo "`+word+` $(/bin/stty -g) "`+"\n")
	return s.said(t, word)
}

// awaitGone waits for a run in dir to remove it, the last thing it does.
func awaitGone(t *testing.T, dir string) {
	t.Helper()
	if !harnesstest.PollUntil(t, slow, 20*time.Millisecond, func() bool {
		_, err := os.Lstat(dir)
		return errors.Is(err, fs.ErrNotExist)
	}) {
		t.Fatalf("the run never removed %s", dir)
	}
}

// inAnother is a script running run, a script of its own, that goes on once run
// has ended, saying how, until held is opened. Without it a terminal would end
// with the run it is asked about.
func inAnother(run *exec.Cmd, held gate) *exec.Cmd {
	above := exec.Command("/bin/sh", append([]string{"-c", `"$@"; code=$?; echo; echo "ended $code "; ` + held.shell(), "sh"}, run.Args...)...)
	above.Dir, above.Env = run.Dir, run.Env
	return above
}

func TestScriptPutsTheTerminalsModesBackAgainstZmx(t *testing.T) {
	const raw = "/bin/stty raw -echo; "
	tests := []struct {
		name    string
		command string
		want    string
	}{
		{"after a command killed in raw mode", raw + "kill -KILL $$", "137"},
		{"after one that ends in raw mode", raw + "exit 3", "3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			held := newGate(t)
			s := onTerminal(t, inAnother(quick(t, "/bin/sh", "-c", tt.command), held))
			before := s.modes(t)

			if got := s.said(t, "ended"); got != tt.want {
				t.Errorf("exit code = %s, want %s", got, tt.want)
			}

			if got := s.modes(t); got != before {
				t.Errorf("the terminal's modes = %+v, want them as they were, %+v", got, before)
			}
			held.open(t)
			s.ends(t, 0)
		})
	}
}

// A shell at its prompt has the terminal in modes of its own, for a process
// group of its own, and ignores a TERM.
func TestScriptPutsTheTerminalsModesBackAfterAShellItKillsAgainstZmx(t *testing.T) {
	held := newGate(t)
	s := onTerminal(t, inAnother(quick(t, "/bin/bash", "--norc", "--noprofile", "-i"), held))
	before := s.modes(t)
	s.typed(t, `echo; echo "run $PPID "`+"\n")
	run, err := strconv.Atoi(s.said(t, "run"))
	if err != nil {
		t.Fatal(err)
	}
	s.atPrompt(t)

	if err := s.Signal(run, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	if got := s.said(t, "ended"); got != "137" {
		t.Errorf("exit code = %s, want a KILL's, 137", got)
	}
	if got := s.modes(t); got != before {
		t.Errorf("the terminal's modes = %+v, want them as they were, %+v", got, before)
	}
	held.open(t)
	s.ends(t, 0)
}

// What an interactive shell leaves behind is in a process group of its own,
// with no parent left once the shell has gone, and macOS hides the environment
// of its own programs. Only what one holds says that it uses the directory.
func TestScriptKeepsTheDirectoryForWhatAShellLeftInItAgainstZmx(t *testing.T) {
	left := newGate(t)
	t.Cleanup(func() { left.open(t) })
	cmd := quick(t, "/bin/bash", "--norc", "--noprofile", "-ic", sayDir+strings.Join([]string{
		`cd "$HOME"; /bin/sh -c "$WAIT" </dev/null & echo "works $! "; cd /`,
		`/bin/sh -c "$WAIT" </dev/null 3>"$HOME/held" & echo "holds $! "`,
		`/bin/sh -c "$WAIT" </dev/null & echo "neither $! "`,
	}, "\n"))
	cmd.Env = append(cmd.Env, "WAIT="+left.shell())
	s := onTerminal(t, cmd)
	dir := s.dir(t)
	pids := map[string]string{}
	for _, what := range []string{"works", "holds", "neither"} {
		pids[what] = s.said(t, what)
	}

	s.ends(t, 1)

	if _, err := os.Stat(dir); err != nil {
		t.Errorf("stat the directory = %v, want it kept", err)
	}
	_, said, _ := strings.Cut(s.shown(), "still using "+dir+", which is left there: ")
	for what, pid := range pids {
		p := process(t, what, pid)
		if args, err := proctable.ReadArgs(p.PID); err != nil || len(args.Env) != 0 || p.PPID != 1 || p.Group != p.PID {
			t.Errorf("%s = %+v with environment %q, %v; want it hidden, with no parent, in a group of its own", what, p, args.Env, err)
		}
		if named := slices.Contains(strings.FieldsFunc(said, func(r rune) bool { return !unicode.IsDigit(r) }), pid); named != (what != "neither") {
			t.Errorf("%s, process %s, is named = %v in %q", what, pid, named, said)
		}
	}
}
