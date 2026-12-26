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
// the kernel sends a SIGHUP. A read of it waiting keeps it open, so a key has the
// picker draw, which that read then returns with.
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
		t.Fatalf("the picker drew nothing for %q", key)
	}
}

// A window closed as the picker kills a session never leaves that between the session
// and its entry, which would bring it back, nor leaves Portal running.
func TestClosingThePickersWindowInAKillAgainstZmx(t *testing.T) {
	const help = "?"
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
		select {
		case <-p.exited:
			t.Errorf("Portal ended at once, by %v, with %s to forget", p.waitErr, name)
		case <-time.After(500 * time.Millisecond):
		}
		_ = lock.Close()

		if code := p.exitCode(t); code != 0 {
			t.Errorf("Portal exited %d", code)
		}
		if e, held := w.entry(name); held {
			t.Errorf("it is saved still: %+v\n--- portal.log ---\n%s", e, w.log())
		}
	})

	t.Run("and waits no longer than it may take", func(t *testing.T) {
		const asleep = "kept-saved"
		w.save(t, asleep)
		p := w.terminal(t, "open")
		p.awaitAfter(t, 0, asleep)
		release, err := state.AcquireBootstrapLock(t.Context(), w.dir.StateDir, attachSettle)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		p.typeIn(t, "ky")

		p.closeWindow(t, help)
		closed := time.Now()
		select {
		case <-p.exited:
		case <-time.After(tui.SeeThroughWait + attachSettle):
			t.Fatal("Portal outlives its window")
		}
		exit, ok := errors.AsType[*exec.ExitError](p.waitErr)
		if !ok || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGHUP {
			t.Errorf("Portal ended with %v, want it hung up on", p.waitErr)
		}
		if after := time.Since(closed); after < tui.SeeThroughWait/2 {
			t.Errorf("it ended after %s, want it to have waited", after)
		}
	})
}
