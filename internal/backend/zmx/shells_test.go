package zmx_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/proctest"
)

// ready is what a shell under test prints once it is.
const ready = "ready> "

// What tells a prompt from a program are facts of the shells and the kernel, so they
// are held to here on real ones.
func TestJobs_OfRealShells(t *testing.T) {
	const waits = "/bin/sleep 600"
	for _, tt := range []struct {
		name, startup, typed string
		// helpers is how many of waits run unasked about.
		helpers int
		want    []foreground.Job
	}{
		{name: "a prompt"},
		{name: "a helper of its startup files", startup: waits + " &", helpers: 1},
		{name: "one left by the shell another took the place of", startup: waits + " &", typed: "exec $SHELL", helpers: 2},
		{name: "a job in the background", typed: waits + " &", helpers: 1},
		{name: "the last line of its startup files", startup: "PS1=; printf '" + ready + "';" + waits, want: []foreground.Job{{Name: "sleep"}}},
		{name: "a program", typed: waits, want: []foreground.Job{{Name: "sleep"}}},
		{name: "one suspended", typed: waits + "\n\x1a", want: []foreground.Job{{Name: "sleep", Suspended: true}}},
		{name: "one in a subshell", typed: "(" + waits + " </dev/null; true)", want: []foreground.Job{{Name: "sleep"}}},
		{name: "one in a substitution", typed: "x=$(" + waits + ")", want: []foreground.Job{{Name: "sleep"}}},
		{name: "what a shell reads from a pipe", typed: "echo " + waits + " | /bin/bash", want: []foreground.Job{{Name: "sleep"}}},
		{name: "what one reads from a file", typed: "echo '" + waits + "; :' >s; /bin/bash <s", want: []foreground.Job{{Name: "sleep"}}},
		{name: "a line of a pipe's at the terminal", typed: "echo 'read x </dev/tty' | /bin/bash", want: []foreground.Job{{Name: "bash"}}},
		{name: "between its commands", typed: "mkfifo f; /bin/bash 4<>f <f", want: []foreground.Job{{Name: "bash"}}},
		{name: "a shell of the user's own at its prompt", startup: waits + " &", typed: "/bin/bash --norc --noprofile", helpers: 1},
	} {
		for _, shell := range []string{"/bin/bash", "/bin/zsh"} {
			t.Run(tt.name+", in "+filepath.Base(shell), func(t *testing.T) {
				s := backend.Session{Name: "work", PID: shellOn(t, shell, tt.startup, tt.typed)}
				b := mustNew(t, zmx.Config{Binary: "/nonexistent/zmx", Dir: "/tmp/zx-shells"})
				var got foreground.Jobs
				var helpers int
				if !harnesstest.PollUntil(t, 15*time.Second, 50*time.Millisecond, func() bool {
					ends, err := b.Jobs(t.Context(), s)
					if err != nil {
						t.Fatal(err)
					}
					got = ends[0]
					for i := range got.There {
						got.There[i].PID, got.There[i].Started = 0, time.Time{}
					}
					helpers = childrenRunning(t, s.PID, "sleep")
					return !got.Untold && slices.Equal(got.There, tt.want) && helpers >= tt.helpers
				}) {
					t.Errorf("Jobs = %+v beside %d helpers, want %+v beside %d", got, helpers, tt.want, tt.helpers)
				}
			})
		}
	}
}

// shellOn starts a login shell on a terminal of its own, startup its startup file, and
// types typed at its prompt. It is its pid.
func shellOn(t *testing.T, shell, startup, typed string) int {
	t.Helper()
	home := t.TempDir()
	for _, file := range []string{".bash_profile", ".bashrc", ".zshrc"} {
		if err := os.WriteFile(filepath.Join(home, file), []byte("PS1='"+ready+"'\n"+startup+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ptmx.Close() })
	cmd := exec.Command(shell)
	cmd.Args, cmd.Dir = []string{"-" + filepath.Base(shell)}, home
	cmd.Env = []string{"HOME=" + home, "ZDOTDIR=" + home, "PATH=/usr/bin:/bin", "SHELL=" + shell, "TERM=xterm"}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	held := proctest.Start(t, cmd, "")
	pid := held.PID()
	// While the shell stands, since what it leaves behind is proved to be the test's by it.
	t.Cleanup(func() {
		for _, p := range under(t, pid) {
			_ = held.Signal(p.PID, syscall.SIGKILL)
		}
	})
	_ = tty.Close()

	printed := make(chan string, 1)
	go func() {
		defer close(printed)
		buf := make([]byte, 4096)
		for all, shown := "", false; ; {
			n, err := ptmx.Read(buf)
			if err != nil {
				return
			}
			if all += string(buf[:n]); !shown && strings.Contains(all, ready) {
				shown = true
				printed <- all
			}
		}
	}()
	select {
	case <-printed:
	case <-time.After(15 * time.Second):
		t.Fatalf("%s never prompted", shell)
	}
	if typed == "" {
		return pid
	}
	line, then, _ := strings.Cut(typed, "\n")
	if _, err := ptmx.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
	if then != "" {
		if !harnesstest.PollUntil(t, 15*time.Second, 20*time.Millisecond, func() bool { return childrenRunning(t, pid, "sleep") > 0 }) {
			t.Fatal("the program never ran")
		}
		if _, err := ptmx.WriteString(then); err != nil {
			t.Fatal(err)
		}
	}
	return pid
}

// childrenRunning is how many children of pid run command.
func childrenRunning(t *testing.T, pid int, command string) int {
	t.Helper()
	return len(slices.DeleteFunc(under(t, pid), func(p proctable.Process) bool { return p.PPID != pid || p.Command != command || p.Gone }))
}

// under is every process below pid.
func under(t *testing.T, pid int) []proctable.Process {
	t.Helper()
	procs, err := proctable.List()
	if err != nil {
		t.Fatal(err)
	}
	table := proctable.TableOf(procs)
	return slices.DeleteFunc(procs, func(p proctable.Process) bool {
		at := p.PPID
		for range len(procs) {
			if at == pid {
				return false
			}
			at = table[at].PPID
		}
		return true
	})
}
