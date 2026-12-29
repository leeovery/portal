//go:build integration

package cmd_test

import (
	"errors"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/commitlock"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
	"golang.org/x/sys/unix"
)

// closeWindow has nothing hold p's terminal any more, as closing its window does, so
// the kernel sends a SIGHUP. A read of it waiting keeps it open, so key has what is on
// it draw, which that read then returns with.
func (p *portalTerm) closeWindow(t *testing.T, key string) {
	t.Helper()
	last, err := unix.Dup(int(p.tty.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unix.Close(last) }()
	_ = p.tty.Close()
	if _, err := unix.Write(last, []byte(key)); err != nil {
		t.Fatalf("type %q: %v", key, err)
	}
	select {
	case <-p.recorded:
	case <-time.After(attachSettle):
		t.Fatalf("nothing was drawn for %q", key)
	}
}

// outlives has Portal still at its kill of name a while after its window closed.
func (p *portalTerm) outlives(t *testing.T, name string) {
	t.Helper()
	select {
	case <-p.exited:
		t.Errorf("Portal ended at once, by %v, with %s to forget", p.waitErr, name)
	case <-time.After(500 * time.Millisecond):
	}
}

func (w *bootWorld) requireForgotten(t *testing.T, name string) {
	t.Helper()
	if e, held := w.entry(name); held {
		t.Errorf("%s is saved still: %+v\n--- portal.log ---\n%s", name, e, w.log())
	}
}

// A window closed as the picker kills a session never leaves that between the session
// and its entry, which would bring it back, nor leaves Portal running.
func TestClosingThePickersWindowInAKillAgainstZmx(t *testing.T) {
	const help, asleep = "?", "kept-saved"
	w := newBootWorld(t)
	w.keepEnded() // So that no saver takes an entry away.
	w.portal(t, "list")

	t.Run("sees it through", func(t *testing.T) {
		name := w.open(t)
		p := w.terminal(t, "open")
		p.awaitAfter(t, 0, name)
		lock := commitlock.HoldForTest(t, w.dir.StateDir)
		p.typeIn(t, "ky")
		if !p.ends(t, name) {
			t.Fatalf("%s runs still; the terminal shows:\n%s", name, p.shownSince(0))
		}

		p.closeWindow(t, help)
		p.outlives(t, name)
		_ = lock.Close()

		if code := p.exitCode(t); code != 0 {
			t.Errorf("Portal exited %d", code)
		}
		w.requireForgotten(t, name)
	})

	// killAsleep has a picker kill a session asleep, which waits for what it returns.
	killAsleep := func(t *testing.T) (p *portalTerm, release func()) {
		t.Helper()
		w.save(t, asleep)
		p = w.terminal(t, "open")
		p.awaitAfter(t, 0, asleep)
		release, err := state.AcquireBootstrapLock(t.Context(), w.dir.StateDir, attachSettle)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
		p.find(t, asleep)
		p.typeIn(t, "k")
		p.awaitAfter(t, 0, killPrompt)
		answered := p.mark()
		p.typeIn(t, "y")
		// The prompt stood over a cleared list, so its row comes back with the kill begun.
		p.awaitAfter(t, answered, asleep)
		return p, release
	}

	t.Run("sees one through that an attach since has run beside", func(t *testing.T) {
		name := w.open(t)
		p, release := killAsleep(t)
		p.find(t, name)
		p.typeIn(t, "\r")
		p.awaitClients(t, name, 1)

		p.closeWindow(t, "x")
		p.awaitClients(t, name, 0)
		// The shell Portal was run from sends one too.
		if err := p.cmd.Process.Signal(syscall.SIGHUP); err != nil {
			t.Fatalf("hang Portal up again: %v", err)
		}
		p.outlives(t, asleep)
		release()

		if code := p.exitCode(t); code != 128+int(syscall.SIGHUP) {
			t.Errorf("Portal exited %d, want as its attach was hung up on", code)
		}
		w.requireForgotten(t, asleep)
	})

	t.Run("and waits no longer than it may take", func(t *testing.T) {
		p, _ := killAsleep(t)

		p.closeWindow(t, help)
		closed := time.Now()
		select {
		case <-p.exited:
		case <-time.After(tui.SeeThroughWait + attachSettle):
			t.Fatal("Portal outlives its window")
		}
		// The picker gives the kill up as long after the window closed as the signal is let
		// end Portal, so either may come first.
		exit, failed := errors.AsType[*exec.ExitError](p.waitErr)
		if failed && exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGHUP {
			t.Errorf("Portal ended with %v, want it done or hung up on", p.waitErr)
		}
		if after := time.Since(closed); after < tui.SeeThroughWait/2 {
			t.Errorf("it ended after %s, want it to have waited", after)
		}
	})
}
