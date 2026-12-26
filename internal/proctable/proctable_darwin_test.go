package proctable

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

func TestReadsThisProcess(t *testing.T) {
	t.Run("it reads this process's own argv and environment", func(t *testing.T) {
		got, err := ReadArgs(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Argv, os.Args) {
			t.Errorf("argv = %q, want %q", got.Argv, os.Args)
		}
		if want := "PROCTABLE_PROBE=1"; !slices.Contains(argsOfChild(t, want).Env, want) {
			t.Errorf("a child's environment lacks %s", want)
		}
	})

	t.Run("it lists a process under the name of the file it exec'd, whatever its argv[0]", func(t *testing.T) {
		child := &exec.Cmd{Path: "/bin/sleep", Args: []string{"zmx", "30"}}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		reap(t, child)
		list, err := List()
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list, func(p Process) bool { return p.PID == child.Process.Pid })
		if i < 0 {
			t.Fatalf("List lacks the child %d", child.Process.Pid)
		}
		if list[i].Command != "sleep" {
			t.Errorf("Command = %q, want sleep", list[i].Command)
		}
	})

	t.Run("it lists this process with its parent", func(t *testing.T) {
		list, err := List()
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list, func(p Process) bool { return p.PID == os.Getpid() })
		if i < 0 {
			t.Fatalf("List lacks this process %d", os.Getpid())
		}
		if list[i].PPID != os.Getppid() {
			t.Errorf("PPID = %d, want %d", list[i].PPID, os.Getppid())
		}
		if parent, err := Parent(os.Getpid()); err != nil || parent != os.Getppid() {
			t.Errorf("Parent = %d, %v; want %d", parent, err, os.Getppid())
		}
	})
}

func TestRead(t *testing.T) {
	t.Run("it reads a process as List lists it", func(t *testing.T) {
		onTerminal := exec.Command("sleep", "30")
		tty, err := pty.Start(onTerminal)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tty.Close() })
		reap(t, onTerminal)
		list, err := List()
		if err != nil {
			t.Fatal(err)
		}
		for _, pid := range []int{os.Getpid(), onTerminal.Process.Pid} {
			i := slices.IndexFunc(list, func(p Process) bool { return p.PID == pid })
			if i < 0 {
				t.Fatalf("List lacks process %d", pid)
			}
			if got, err := Read(pid); err != nil || got != list[i] {
				t.Errorf("Read(%d) = %+v, %v; want %+v, as List lists it", pid, got, err, list[i])
			}
		}
	})

	t.Run("a zombie is gone", func(t *testing.T) {
		child := exec.Command("/usr/bin/true")
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = child.Wait() }()
		var err error
		for range 200 {
			if _, err = Read(child.Process.Pid); err != nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if !errors.Is(err, ErrGone) {
			t.Errorf("Read(zombie) = %v, want ErrGone", err)
		}
	})

	t.Run("a reaped process is gone", func(t *testing.T) {
		child := exec.Command("/usr/bin/true")
		if err := child.Run(); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(child.Process.Pid); !errors.Is(err, ErrGone) {
			t.Errorf("Read(reaped) = %v, want ErrGone", err)
		}
	})
}

func TestDescribe(t *testing.T) {
	t.Run("a process is told by its pid and the kernel's name for it, whatever its arguments", func(t *testing.T) {
		child := exec.Command("/bin/sleep", "30")
		child.Args[0] = "TOKEN=hunter2"
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		reap(t, child)

		if got, want := Describe(child.Process.Pid), fmt.Sprintf("process %d, a \"sleep\"", child.Process.Pid); got != want {
			t.Errorf("Describe = %q, want %q", got, want)
		}
	})

	t.Run("one the kernel no longer reads is told by its pid alone", func(t *testing.T) {
		child := exec.Command("/usr/bin/true")
		if err := child.Run(); err != nil {
			t.Fatal(err)
		}

		if got, want := Describe(child.Process.Pid), fmt.Sprintf("process %d", child.Process.Pid); got != want {
			t.Errorf("Describe = %q, want %q", got, want)
		}
	})
}

func TestReadArgsKeepsAnEmptyArgvZero(t *testing.T) {
	dir := t.TempDir()
	// Executable paths of each length modulo the padding, so argv starts at
	// every offset the padding can leave it at.
	for n := 1; n <= pathAlign; n++ {
		link := filepath.Join(dir, strings.Repeat("s", n))
		if err := os.Symlink("/bin/sleep", link); err != nil {
			t.Fatal(err)
		}
		child := &exec.Cmd{Path: link, Args: []string{"", "30"}}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		reap(t, child)

		if got, err := ReadArgs(child.Process.Pid); err != nil || !slices.Equal(got.Argv, child.Args) {
			t.Errorf("ReadArgs(exec'd from %s) = %q, %v; want argv %q", link, got.Argv, err, child.Args)
		}
	}
}

func TestReadArgsTellsAGoneProcess(t *testing.T) {
	t.Run("a zombie is gone", func(t *testing.T) {
		child := exec.Command("/usr/bin/true")
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = child.Wait() }()
		var err error
		for range 200 {
			if _, err = ReadArgs(child.Process.Pid); err != nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if !errors.Is(err, ErrGone) {
			t.Errorf("ReadArgs(zombie) = %v, want ErrGone", err)
		}
	})

	t.Run("a reaped process is gone", func(t *testing.T) {
		child := exec.Command("/usr/bin/true")
		if err := child.Run(); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadArgs(child.Process.Pid); !errors.Is(err, ErrGone) {
			t.Errorf("ReadArgs(reaped) = %v, want ErrGone", err)
		}
	})

	t.Run("another user's running process is not", func(t *testing.T) {
		if _, err := ReadArgs(1); err == nil || errors.Is(err, ErrGone) {
			t.Errorf("ReadArgs(launchd) = %v, want an error other than ErrGone", err)
		}
	})
}

func TestGoneFrom(t *testing.T) {
	listed := func(stat int8, flag int32) []unix.KinfoProc {
		var p unix.KinfoProc
		p.Proc.P_stat, p.Proc.P_flag = stat, flag
		return []unix.KinfoProc{p}
	}
	const running, flags = 2, 0x4006
	for name, tc := range map[string]struct {
		procs []unix.KinfoProc
		want  bool
	}{
		"not listed":           {procs: nil, want: true},
		"a zombie":             {procs: listed(zombie, flags), want: true},
		"running, exiting":     {procs: listed(running, flags|exiting), want: true},
		"running, not exiting": {procs: listed(running, flags), want: false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := goneFrom(tc.procs); got != tc.want {
				t.Errorf("goneFrom = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestStartedIsWhenTheProcessWasMade(t *testing.T) {
	// The kernel's clock and Go's are read apart, so a little either side.
	const leeway = 50 * time.Millisecond
	before := time.Now().Add(-leeway)
	// An exec in place keeps it: the shell becomes the sleep.
	child := exec.Command("/bin/sh", "-c", "read -r _; exec /bin/sleep 30")
	stdin, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	reap(t, child)
	after := time.Now().Add(leeway)

	asShell, err := Read(child.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	if !asShell.Shell() || asShell.Started.Before(before) || asShell.Started.After(after) {
		t.Errorf("the child reads as %+v, want a shell started between %s and %s", asShell, before, after)
	}
	if _, err := stdin.Write([]byte("go\n")); err != nil {
		t.Fatal(err)
	}
	var execd Process
	for range 400 {
		if execd, err = Read(child.Process.Pid); err != nil || execd.Command == "sleep" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err != nil || execd.Command != "sleep" || !execd.Started.Equal(asShell.Started) {
		t.Errorf("once exec'd the child reads as %+v, %v; want a sleep started at %s still", execd, err, asShell.Started)
	}
}

func TestAScriptRunByItsShebangReadsAsItsShell(t *testing.T) {
	script := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 30\n:\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(script)
	child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-child.Process.Pid, syscall.SIGKILL)
		_ = child.Wait()
	})
	if got, err := Read(child.Process.Pid); err != nil || !got.Shell() {
		t.Errorf("a script reads as %+v, %v; want its shell", got, err)
	}
}

func TestExited(t *testing.T) {
	t.Run("a running process has not exited", func(t *testing.T) {
		if exited, err := Exited(os.Getpid()); exited || err != nil {
			t.Errorf("Exited(this process) = %v, %v; want false, nil", exited, err)
		}
	})

	t.Run("a zombie has", func(t *testing.T) {
		child := exec.Command("/usr/bin/true")
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = child.Wait() }()
		var exited bool
		var err error
		for range 200 {
			if exited, err = Exited(child.Process.Pid); exited || err != nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if !exited || err != nil {
			t.Errorf("Exited(zombie) = %v, %v; want true, nil", exited, err)
		}
	})

	t.Run("a reaped process has", func(t *testing.T) {
		child := exec.Command("/usr/bin/true")
		if err := child.Run(); err != nil {
			t.Fatal(err)
		}
		if exited, err := Exited(child.Process.Pid); !exited || err != nil {
			t.Errorf("Exited(reaped) = %v, %v; want true, nil", exited, err)
		}
	})
}

func TestExitedFrom(t *testing.T) {
	listed := func(stat int8, flag int32) []unix.KinfoProc {
		var p unix.KinfoProc
		p.Proc.P_stat, p.Proc.P_flag = stat, flag
		return []unix.KinfoProc{p}
	}
	const running, flags = 2, 0x4006
	for name, tc := range map[string]struct {
		procs []unix.KinfoProc
		want  bool
	}{
		"not listed":                      {procs: nil, want: true},
		"a zombie":                        {procs: listed(zombie, flags), want: true},
		"running, exiting, holding still": {procs: listed(running, flags|exiting), want: false},
		"running":                         {procs: listed(running, flags), want: false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := exitedFrom(tc.procs); got != tc.want {
				t.Errorf("exitedFrom = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestListTellsAProcessGone(t *testing.T) {
	zombie := exec.Command("/usr/bin/true")
	if err := zombie.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zombie.Wait() }()
	var gone, running bool
	for range 200 {
		list, err := List()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range list {
			switch p.PID {
			case zombie.Process.Pid:
				gone = p.Gone
			case os.Getpid():
				running = !p.Gone
			}
		}
		if gone {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !gone || !running {
		t.Errorf("zombie Gone = %v, this process running = %v; want both true", gone, running)
	}
}

func TestListTellsWhetherAProcessHasATerminal(t *testing.T) {
	onTerminal := exec.Command("sleep", "30")
	tty, err := pty.Start(onTerminal)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tty.Close() })
	reap(t, onTerminal)

	detached := exec.Command("sleep", "30")
	detached.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := detached.Start(); err != nil {
		t.Fatal(err)
	}
	reap(t, detached)

	list, err := List()
	if err != nil {
		t.Fatal(err)
	}
	for pid, want := range map[int]bool{onTerminal.Process.Pid: true, detached.Process.Pid: false} {
		i := slices.IndexFunc(list, func(p Process) bool { return p.PID == pid })
		if i < 0 {
			t.Fatalf("List lacks process %d", pid)
		}
		if list[i].Terminal != want {
			t.Errorf("process %d: Terminal = %v, want %v", pid, list[i].Terminal, want)
		}
	}
}

// argsOfChild starts a child with env added to this process's environment,
// and reads its arguments.
func argsOfChild(t *testing.T, env string) Args {
	t.Helper()
	child := exec.Command("sleep", "30")
	child.Env = append(os.Environ(), env)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	reap(t, child)
	got, err := ReadArgs(child.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func reap(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
}
