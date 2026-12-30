//go:build integration

package cmd_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/cmd"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/zmxtest"
)

// killed is the entry of the session name as it is kept with the killed, and of no
// session any other way.
func (w *bootWorld) killed(t *testing.T, name string) sessionindex.Entry {
	t.Helper()
	idx, err := sessionindex.Read(w.dir.StateDir)
	if err != nil {
		t.Fatalf("read sessions.json: %v", err)
	}
	k, held := idx.LookupKilled(name)
	if e, asleep := idx.Lookup(name); asleep || !held {
		t.Errorf("%s is saved as %+v, and killed as %+v, %v; want it killed alone\n--- portal.log ---\n%s", name, e, k, held, w.log())
	}
	return k.Entry
}

// assertKilledAsItWas checks workingWorld's session is killed, and that all it is to
// be opened again with is kept.
func (w *bootWorld) assertKilledAsItWas(t *testing.T, name, workDir string) {
	t.Helper()
	w.assertRunning(t)
	e := w.killed(t, name)
	if e.Label != "night shift" || e.Cwd != workDir {
		t.Errorf("%s is kept as %+v; want its label, to come back in %s", name, e, workDir)
	}
	if saved, err := os.ReadFile(filepath.Join(w.dir.StateDir, filepath.FromSlash(e.ScrollbackFile))); err != nil || !strings.Contains(ansi.Strip(string(saved)), keptLine) {
		t.Errorf("%s's transcript = %q, %v; want what it last showed", name, saved, err)
	}
	if body := hooksBody(t, w); !strings.Contains(body, `"`+name+`"`) {
		t.Errorf("hooks.json = %s, want %s's resume command kept", body, name)
	}
}

// restart has w's processes from here on, and this one, judge by a boot that began
// just now.
func (w *bootWorld) restart(t *testing.T) {
	t.Helper()
	booted := time.Now().Format(time.RFC3339Nano)
	t.Setenv(state.BootTimeEnv, booted)
	w.env = append(w.env, state.BootTimeEnv+"="+booted)
}

// openKilled has the picker open the killed session name, and a terminal attach it.
func (w *bootWorld) openKilled(t *testing.T, name string) *portalTerm {
	t.Helper()
	cmd.OpenFromKilled(t, w.dir.Backend, w.dir.StateDir, w.binary, name)
	return w.terminal(t, "open", name)
}

// A killed session comes back by nothing but its user opening it: not an eager
// resume command at a restart, a logout or an upgrade, nor any name typed at Portal,
// however long the saver runs. Opened, it is as it was left.
func TestKilledSessionComesBackOnlyAsItIsOpenedAgainstZmx(t *testing.T) {
	w, name, workDir, mark := workingWorld(t)
	command := "touch " + mark
	w.hook(t, name, command, "eager")

	if got, want := w.portal(t, "kill", name), "Killed night shift. It's under Killed in x for a week.\n"; got != want {
		t.Errorf("portal kill printed %q, want %q", got, want)
	}
	w.assertKilledAsItWas(t, name, workDir)
	// The drop's wait is a second here.
	w.awaitPolls(t, 4)
	w.assertKilledAsItWas(t, name, workDir)

	for _, stop := range []struct {
		after string
		end   func()
	}{
		{"an upgrade", func() { w.oweBootstrap(t) }},
		{"the saver's crash", func() { w.crashSaver(t, syscall.SIGKILL) }},
		{"a logout", func() { w.endSaver(t) }},
		{"a restart", func() { w.endSaver(t); w.restart(t) }},
	} {
		before := w.bootstraps()
		stop.end()
		if got := w.portal(t, "list", "--long"); got != "" || w.bootstraps() != before+1 {
			t.Errorf("after %s, bootstrapped %d times, portal list --long = %q; want no session", stop.after, w.bootstraps()-before, got)
		}
		w.assertKilledAsItWas(t, name, workDir)
	}

	for _, args := range [][]string{
		{"open", name}, {"open", "-s", name}, {"open", "-s", "myproj-*"}, {"open", "--resuming", mark},
		{"start", name}, {"start", "-s", "myproj-*"}, {"start", "--resuming", mark}, {"kill", name}, {"snooze", name},
	} {
		if out, err := w.command(args...).CombinedOutput(); err == nil {
			t.Errorf("portal %s = %s, want no session found", strings.Join(args, " "), out)
		}
	}
	w.awaitPolls(t, 2)
	w.assertKilledAsItWas(t, name, workDir)
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("the resume command of a killed session ran")
	}

	p := w.openKilled(t, name)
	w.awaitFile(t, mark, name+"'s resume command")
	p.awaitAfter(t, 0, keptLine)
	w.awaitNoFlags(t)
	w.assertOpensAsItWas(t, name, workDir)
	idx, err := sessionindex.Read(w.dir.StateDir)
	if e, held := idx.Lookup(name); err != nil || !held || e.Owed || !e.Asleep.At.IsZero() || len(idx.Killed()) != 0 {
		t.Errorf("entry for %s = %+v, %v, killed %+v once opened; want it a session as any is", name, e, held, idx.Killed())
	}

	t.Run("and killed again, it is killed", func(t *testing.T) {
		w.portal(t, "kill", name)
		w.assertKilledAsItWas(t, name, workDir)
	})
}

// Killed from inside, the session's end takes the kill's own terminal with it, and it
// is kept all the same.
func TestKillFromInsideItsSessionAgainstZmx(t *testing.T) {
	w, name, workDir, _ := workingWorld(t)
	p := w.terminal(t, "open", name)
	p.awaitClients(t, name, 1)
	p.awaitAfter(t, 0, keptLine)

	p.typeIn(t, w.binary+" kill \"$ZMX_SESSION\"\r")

	if !p.ends(t, name) {
		t.Fatalf("the session outlived its kill:\n%s", p.shownSince(0))
	}
	if !harnesstest.PollUntil(t, bootSettle, 20*time.Millisecond, func() bool {
		_, held := w.entry(name)
		return !held
	}) {
		t.Fatalf("%s was never kept with the killed\n--- portal.log ---\n%s", name, w.log())
	}
	w.assertKilledAsItWas(t, name, workDir)
}

// A session that isn't answering is told to end, and may end at any time after. It
// is asleep once it does: Portal couldn't tell what it would leave.
func TestKillOfASilentSessionLandingLateAgainstZmx(t *testing.T) {
	w, name, _, _ := workingWorld(t)
	daemon := zmxtest.StopDaemon(t, w.dir.Backend, name)

	out, err := w.command("kill", name).CombinedOutput()
	if want := name + " isn't answering, so it hasn't ended yet, and may still. It'll be asleep if it does."; err == nil || !strings.Contains(string(out), want) {
		t.Errorf("portal kill = %v, %s; want %q", err, out, want)
	}
	if err := zmxtest.Signal(w.dir.Backend, daemon, syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	if !harnesstest.PollUntil(t, bootSettle, 20*time.Millisecond, func() bool {
		running, err := w.dir.Backend.Exists(t.Context(), name)
		return err == nil && !running
	}) {
		t.Fatal("the kill never landed")
	}

	w.awaitPolls(t, 3)
	if e, held := w.entry(name); !held || !e.Snoozed() || e.Label != "night shift" {
		t.Errorf("entry for %s = %+v, %v; want it asleep\n--- portal.log ---\n%s", name, e, held, w.log())
	}
}
