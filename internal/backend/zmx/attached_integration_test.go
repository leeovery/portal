//go:build integration

package zmx_test

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/proctest"
	"github.com/leeovery/portal/internal/zmxtest"
	"golang.org/x/sys/unix"
)

// onATerminal has cmd lead a session of its own on a terminal of its own, which
// is its descriptor 3.
func onATerminal(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	terminal, tty, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = terminal.Close(), tty.Close() })
	cmd.ExtraFiles = []*os.File{tty}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 3}
}

// createsEnv names the zmx directory TestCreatesHelperProcess makes sessions in;
// without it, that is a test of nothing.
const createsEnv = "ZMX_TEST_CREATES_IN"

// createdHere is how many sessions TestCreatesHelperProcess makes, and created
// the name of each. Each attach that makes one is there for well under a
// millisecond, yet a quarter of so many were seen held by it while it counted.
const createdHere = 40

func created(i int) string { return fmt.Sprint("made", i) }

// TestCreatesHelperProcess is not a test: it is Portal making sessions, one after
// another.
func TestCreatesHelperProcess(t *testing.T) {
	dir := os.Getenv(createsEnv)
	if dir == "" {
		return
	}
	b := mustNew(t, zmx.Config{Binary: zmxtest.Binary(t), Dir: dir, Environ: func() []string {
		return []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir(), "SHELL=/bin/sh", "TERM=xterm-256color"}
	}})
	for i := range createdHere {
		mustCreate(t, b, created(i), "/", "sleep", "1000")
	}
}

func TestAttachedAgainstZmx(t *testing.T) {
	// zmx clears the screen as soon as it is connected, before it says anything to
	// its session, so an output nobody reads keeps it there.
	t.Run("an attach like Create's, run from a terminal with its input at its end, is none however long it is there", func(t *testing.T) {
		b := zmxtest.New(t)
		mustCreate(t, b, "work", t.TempDir(), "sleep", "1000")
		attach, err := b.AttachCommand(t.Context(), "work")
		if err != nil {
			t.Fatal(err)
		}
		out, in := fullPipe(t)
		cmd := exec.Command(attach.Argv[0], attach.Argv[1:]...)
		cmd.Env, cmd.Stdout = attach.Env, in
		onATerminal(t, cmd)
		attaching := proctest.Start(t, cmd, "")
		_ = in.Close()
		connected := func() bool {
			paths, err := proctable.Connections(attaching.PID())
			return err == nil && len(paths) == 1
		}
		if !harnesstest.PollUntil(t, settle, 5*time.Millisecond, connected) {
			t.Fatal("the attach never connected")
		}

		if attached, err := b.Attached(); err != nil || len(attached) != 0 {
			t.Errorf("Attached = %v, %v; want none", attached, err)
		}
		if held, err := backend.Held(t.Context(), b, "work"); err != nil || held {
			t.Errorf("Held = %v, %v; want nobody there", held, err)
		}
		zmxtest.Attach(t, b, "work")
		if !harnesstest.PollUntil(t, settle, 5*time.Millisecond, func() bool { return terminals(t, b, "work") == 1 }) {
			t.Errorf("%d terminals with a real attach beside it, want 1", terminals(t, b, "work"))
		}
		if !connected() {
			t.Error("the attach had left by then, so this shows nothing")
		}
		_ = out.Close()
	})

	t.Run("no terminal holds a session Portal is making from one, and a real attach is counted all through", func(t *testing.T) {
		b := zmxtest.New(t)
		mustCreate(t, b, "watched", t.TempDir(), "sleep", "1000")
		zmxtest.Attach(t, b, "watched")
		if !harnesstest.PollUntil(t, settle, 5*time.Millisecond, func() bool { return terminals(t, b, "watched") == 1 }) {
			t.Fatal("the real attach was never counted")
		}

		cmd := exec.Command(os.Args[0], "-test.run=^TestCreatesHelperProcess$")
		cmd.Env = append(os.Environ(), createsEnv+"="+b.Dir())
		output, err := os.Create(filepath.Join(t.TempDir(), "output"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = output.Close() })
		cmd.Stdout, cmd.Stderr = output, output
		onATerminal(t, cmd)
		creating := proctest.Start(t, cmd, "")
		for done := false; !done; {
			select {
			case <-creating.Exited():
				done = true
			default:
			}
			if attached, err := b.Attached(); err != nil || !maps.Equal(attached, map[string]backend.Terminals{"watched": {Seen: 1}}) {
				t.Errorf("Attached = %v, %v; want the real attach alone", attached, err)
			}
			files, err := b.Sockets()
			if err != nil {
				t.Fatal(err)
			}
			if latest := len(files) - 2; latest >= 0 {
				// Until it is made, whether anything holds it can't always be told.
				if held, _ := backend.Held(t.Context(), b, created(latest)); held {
					t.Errorf("%s is held as it is made, want nobody there", created(latest))
				}
			}
		}
		if status := creating.Status(t); status.ExitStatus() != 0 {
			said, _ := os.ReadFile(output.Name())
			t.Fatalf("the sessions weren't made: exit status %d: %s", status.ExitStatus(), said)
		}
		if files, err := b.Sockets(); err != nil || len(files) != createdHere+1 {
			t.Errorf("%d sessions, %v; want %d made beside the one watched", len(files), err, createdHere)
		}
	})
}

// fullPipe is a pipe that takes no more until out is read or closed.
func fullPipe(t *testing.T) (out, in *os.File) {
	t.Helper()
	out, in, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = out.Close(), in.Close() })
	fd := int(in.Fd())
	if err := unix.SetNonblock(fd, true); err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := unix.Write(fd, []byte{0}); err != nil {
			break
		}
	}
	if err := unix.SetNonblock(fd, false); err != nil {
		t.Fatal(err)
	}
	return out, in
}
