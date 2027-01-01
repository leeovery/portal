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
	"github.com/leeovery/portal/internal/commitlock"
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

// arrowDown is the key as a terminal without the newer encoding sends it.
const arrowDown = "\x1b[B"

// openKilled opens the killed session name, called label, in a picker of its own, whose
// list has no other session, and returns that attached to it.
func (w *bootWorld) openKilled(t *testing.T, name, label string) *portalTerm {
	t.Helper()
	p := w.terminal(t, "open")
	p.awaitAfter(t, 0, "KILLED")
	p.toKilled(t, label)
	p.typeIn(t, "\r")
	p.awaitClients(t, name, 1)
	return p
}

// toKilled opens the heading of those killed, which the highlight is on, and goes to the
// first under it, called label.
func (p *portalTerm) toKilled(t *testing.T, label string) {
	t.Helper()
	at := p.mark()
	p.typeIn(t, "\r")
	p.awaitAfter(t, at, "✕ "+label)
	p.typeIn(t, arrowDown)
}

// A killed session comes back by nothing but its user opening it: not an eager
// resume command at a restart, a logout or an upgrade, nor any name typed at Portal,
// however long the saver runs. Opened, it is as it was left.
func TestKilledSessionComesBackOnlyAsItIsOpenedAgainstZmx(t *testing.T) {
	w, name, workDir, mark := workingWorld(t)
	command := "touch " + mark
	w.hook(t, name, command, "eager")

	if got, want := w.portal(t, "kill", name), "Killed night shift. It's under Killed in the picker for 30 days.\n"; got != want {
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

	p := w.openKilled(t, name, "night shift")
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
// is kept all the same. The Portal attached to it says so.
func TestKillFromInsideItsSessionAgainstZmx(t *testing.T) {
	w, name, workDir, _ := workingWorld(t)
	p := w.terminal(t, "open", name)
	p.awaitClients(t, name, 1)
	p.awaitAfter(t, 0, keptLine)

	mark := p.mark()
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
	p.awaitAfter(t, mark, killedTitle)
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

	w.flagAfresh(t, name)
	w.terminal(t, "open", name).awaitClients(t, name, 1)
	w.awaitNoFlags(t)
	w.assertClosedByItsEnd(t, name)
}

// A session killed from inside it is on the list's Killed heading, comes back from there
// as it was, and once deleted from it has gone, with all Portal kept of it.
func TestKillsFromTheKeysAndTheListAgainstZmx(t *testing.T) {
	const next = "office plants"
	w, name, workDir, mark := workingWorld(t)
	other := w.open(t)
	if _, err := sessionindex.Update(w.dir.StateDir, "cli", func(idx *sessionindex.Index) error { return idx.SetLabel(other, next) }); err != nil {
		t.Fatal(err)
	}
	p := w.terminal(t, "open", name)
	p.awaitClients(t, name, 1)
	p.awaitAfter(t, 0, keptLine)
	// back is the key that leaves the session for a picker, up long enough to take one.
	back := func(t *testing.T, key, says string) {
		t.Helper()
		at := p.mark()
		p.typeIn(t, key)
		p.awaitAfter(t, at, pickerMark)
		p.awaitAfter(t, at, says)
		time.Sleep(pickerRest)
	}
	const kept = "KILLED" // The heading, which the first killed brings.

	t.Run("the kill key ends it, the picker up with the highlight on the next", func(t *testing.T) {
		back(t, altQ, kept)
		w.assertGone(t, name)
		w.killed(t, name)
		if shown := p.shownSince(0); strings.Contains(shown, killPrompt) {
			t.Errorf("it asked about a shell at its prompt:\n%s", shown)
		}
		p.typeIn(t, "\r")
		p.awaitClients(t, other, 1)
	})

	t.Run("enter on its row under Killed brings it back as it was", func(t *testing.T) {
		if _, err := os.Stat(mark); err == nil {
			t.Fatal("the resume command of a killed session ran")
		}
		back(t, altD, "KILLED")
		p.typeIn(t, arrowDown)
		p.toKilled(t, "night shift")
		at := p.mark()
		p.typeIn(t, "\r")
		p.awaitClients(t, name, 1)
		p.awaitAfter(t, at, keptLine)
		w.awaitFile(t, mark, name+"'s resume command")
		w.awaitNoFlags(t)
		p.typeIn(t, "printf 'in %s.\\n' \"$PWD\"\r")
		p.awaitAfter(t, at, "in "+workDir+".")
		if e, held := w.entry(name); !held || e.Label != "night shift" {
			t.Errorf("entry for %s = %+v, %v; want its label kept", name, e, held)
		}
	})

	t.Run("k kills it again, and k there and y delete it, leaving nothing of it", func(t *testing.T) {
		back(t, altD, "night shift")
		at := p.mark()
		p.typeIn(t, "k")
		p.awaitAfter(t, at, kept)
		files := w.killed(t, name)
		time.Sleep(pickerRest) // The heading has only now come.
		p.typeIn(t, arrowDown)
		p.toKilled(t, "night shift")
		at = p.mark()
		p.typeIn(t, "k")
		p.awaitAfter(t, at, "Deletes the session. Can't be undone.")
		p.typeIn(t, "y")
		if !harnesstest.PollUntil(t, bootSettle, 20*time.Millisecond, func() bool {
			idx, err := sessionindex.Read(w.dir.StateDir)
			_, killed := idx.LookupKilled(name)
			return err == nil && !killed
		}) {
			t.Fatalf("%s was never deleted\n--- portal.log ---\n%s", name, w.log())
		}
		// What it owned goes just after, before the delete lets go of the lock.
		lock, err := commitlock.Acquire(w.dir.StateDir)
		if err != nil {
			t.Fatal(err)
		}
		_ = lock.Close()
		if files.ScrollbackFile == "" {
			t.Error("precondition: the killed session had no scrollback saved")
		}
		w.requireNothingOf(t, name)
		w.assertRunning(t, other)
	})

	t.Run("the kill key to the shell leaves it where the session's work was", func(t *testing.T) {
		p.typeIn(t, "q")
		p.exitCode(t)
		cwdFile, dir := filepath.Join(t.TempDir(), "cwd"), filepath.Dir(workDir)
		p := w.terminal(t, "open", "--cwd-file", cwdFile, other)
		p.awaitClients(t, other, 1)
		p.typeIn(t, "cd "+dir+"\r")
		w.awaitCwd(t, other, dir)
		at := p.mark()

		p.typeIn(t, altShiftQ)

		if code := p.exitCode(t); code != 0 {
			t.Errorf("exit code = %d, want 0", code)
		}
		if shown := p.shownSince(at); strings.Contains(shown, pickerMark) || strings.Contains(shown, next) {
			t.Errorf("a picker came up, or the kill was told of:\n%s", shown)
		}
		if left, err := os.ReadFile(cwdFile); err != nil || string(left) != dir {
			t.Errorf("the shell goes to %q, %v; want %q", left, err, dir)
		}
		w.assertGone(t, other)
		w.killed(t, other)
	})
}

// requireNothingOf holds what Portal keeps to neither naming the session name nor being
// named for it, but for its log and the note of who last took each session, which goes by
// itself an hour after.
func (w *bootWorld) requireNothingOf(t *testing.T, name string) {
	t.Helper()
	if err := filepath.WalkDir(w.dir.StateDir, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == "takes" {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), "portal.log") {
			return err
		}
		body, _ := os.ReadFile(path) // A socket has none.
		if strings.Contains(path, name) || strings.Contains(string(body), name) {
			t.Errorf("%s holds something of %s still: %s", path, name, body)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if body := hooksBody(t, w); strings.Contains(body, name) {
		t.Errorf("hooks.json = %s, want nothing of %s", body, name)
	}
}
