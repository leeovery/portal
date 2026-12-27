//go:build integration

package cmd_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/xdg"
)

// keptLine is the row the asleep session's saved transcript ends on.
const keptLine = "kept while it slept"

// asleepWorld is a logged-out world whose one session, its transcript ending
// on keptLine and its lazy resume command marking mark, the bootstrap has left
// asleep, the saver running.
func asleepWorld(t *testing.T) (w *bootWorld, name, mark string) {
	t.Helper()
	w, ended := loggedOut(t, 1)
	name, mark = ended[0], filepath.Join(t.TempDir(), "hook-ran")
	w.hook(t, name, "touch "+mark, "lazy")
	saved, held := w.entry(name)
	if !held || saved.ScrollbackFile == "" {
		t.Fatalf("entry for %s = %+v, %v; want it naming its transcript", name, saved, held)
	}
	transcript := filepath.Join(w.dir.StateDir, filepath.FromSlash(saved.ScrollbackFile))
	if err := os.WriteFile(transcript, []byte("$ make\r\n"+keptLine+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := w.portal(t, "list", "--long"); !strings.HasPrefix(got, name+"    ") || !lastAsleep(got) {
		t.Fatalf("portal list --long = %q, want %s asleep", got, name)
	}
	w.assertRunning(t)
	return w, name, mark
}

// awaitReplayed waits for name's history to hold its saved transcript.
func (w *bootWorld) awaitReplayed(t *testing.T, name string) {
	t.Helper()
	var history string
	if !harnesstest.PollUntil(t, bootSettle, 20*time.Millisecond, func() bool {
		raw, err := w.dir.Backend.History(t.Context(), name, 0)
		history = ansi.Strip(string(raw))
		return err == nil && strings.Contains(history, keptLine)
	}) {
		t.Fatalf("%s's history = %q, want its transcript replayed", name, history)
	}
}

func (w *bootWorld) awaitFile(t *testing.T, path, what string) {
	t.Helper()
	if !harnesstest.PollUntil(t, bootSettle, 20*time.Millisecond, func() bool {
		_, err := os.Stat(path)
		return err == nil
	}) {
		t.Fatalf("%s never came\n--- portal.log ---\n%s", what, w.log())
	}
}

// x <name> brings back an asleep session, under bootstrap.lock and through
// restore's own path: its transcript replayed, and its resume command, lazy as
// it is, run once this terminal holds the session, with no bootstrap.
func TestOpenBringsBackAnAsleepSessionAgainstZmx(t *testing.T) {
	w, name, mark := asleepWorld(t)
	bootstraps := w.bootstraps()

	p := w.terminal(t, "open", name)

	w.awaitFile(t, mark, name+"'s lazy resume command")
	w.awaitReplayed(t, name)
	p.awaitAfter(t, 0, keptLine)
	w.assertRunning(t, name)
	w.awaitNoFlags(t)
	if e, held := w.entry(name); !held || e.Owed {
		t.Errorf("entry for %s = %+v, %v once its helper finished; want it held, owed no longer", name, e, held)
	}
	log := w.log()
	for _, want := range []string{"restore: restore complete session=" + name + " restored=1 failed=0 ", "hydrate: terminal attached session=" + name + " "} {
		if !strings.Contains(log, want) {
			t.Errorf("portal.log records no %q\n--- portal.log ---\n%s", want, log)
		}
	}
	if n := w.bootstraps(); n != bootstraps {
		t.Errorf("bootstraps = %d, want %d: bringing an asleep session back runs none", n, bootstraps)
	}
}

// Two terminals opening one asleep session at once: one makes it, the other
// finds it running, and it is made once.
func TestOpenOfOneAsleepSessionTwiceAtOnceAgainstZmx(t *testing.T) {
	w, name, mark := asleepWorld(t)

	first, second := w.terminal(t, "open", name), w.terminal(t, "open", name)

	w.awaitFile(t, mark, name+"'s resume command")
	w.assertRunning(t, name)
	if n := strings.Count(w.log(), "restore: restore complete session="+name+" restored=1 "); n != 1 {
		t.Errorf("%s was made %d times, want once\n--- portal.log ---\n%s", name, n, w.log())
	}
	for i, p := range []*portalTerm{first, second} {
		if shown := p.shownSince(0); strings.Contains(shown, "Couldn't") || strings.Contains(shown, "No session found") {
			t.Errorf("terminal %d shows %q, want no failure", i, shown)
		}
	}
}

// terminal runs portal with args on a terminal of its own.
func (w *bootWorld) terminal(t *testing.T, args ...string) *portalTerm {
	t.Helper()
	world := &portalWorld{binary: w.binary, env: append(w.env, "TERM=xterm-256color"), b: w.dir.Backend, stateDir: w.dir.StateDir}
	return world.portal(t, args...)
}

// listBy has every picker of w's from here on open in the order mode.
func (w *bootWorld) listBy(t *testing.T, mode prefs.SessionListMode) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "prefs.json")
	if err := prefs.NewStore(file).Save(mode); err != nil {
		t.Fatal(err)
	}
	w.env = append(w.env, xdg.PrefsFile.EnvVar+"="+file)
}

// A restart brings back the sessions whose resume command is eager, and
// leaves every other asleep: its entry, its hook and its place in the list
// kept, however many restarts pass and however long the saver runs.
func TestRestartLeavesSessionsAsleepAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	saved := []string{"plain-saved", "lazy-saved", "eager-saved"}
	for _, name := range saved {
		w.save(t, name)
	}
	w.hook(t, "lazy-saved", "true", "lazy")
	w.eager(t, "eager-saved")
	stillAsleep := func(t *testing.T) {
		t.Helper()
		if got, want := w.portal(t, "list", "--short"), "eager-saved\nplain-saved\nlazy-saved\n"; got != want {
			t.Errorf("portal list = %q, want %q: the running one first, then those asleep", got, want)
		}
		w.assertRunning(t, "eager-saved")
		for _, name := range saved[:2] {
			if _, held := w.entry(name); !held {
				t.Errorf("%s's entry is gone, want it kept while it sleeps\n--- portal.log ---\n%s", name, w.log())
			}
		}
		if body := hooksBody(t, w); !strings.Contains(body, `"lazy-saved"`) {
			t.Errorf("hooks.json = %s, want lazy-saved's hook kept", body)
		}
	}

	stillAsleep(t)
	w.awaitNoFlags(t)
	if n := strings.Count(w.log(), "restore: restore complete restored=1 failed=0 "); n != 1 {
		t.Errorf("portal.log records %d restores of the one eager session, want 1\n--- portal.log ---\n%s", n, w.log())
	}
	if _, err := state.ReadLatch(w.dir.StateDir); err != nil {
		t.Errorf("read the latch: %v; want it written with sessions still asleep", err)
	}

	t.Run("the saver drops what the user closes, and none of them", func(t *testing.T) {
		watched := w.open(t)
		w.end(t, watched)
		w.awaitDropped(t, watched)
		stillAsleep(t)
	})

	t.Run("a bootstrap that finds no saver leaves them asleep", func(t *testing.T) {
		w.endSaver(t)
		stillAsleep(t)
		w.awaitNoFlags(t)
	})

	t.Run("and so does one after a second boot, once a saver has run", func(t *testing.T) {
		w.endSaver(t)
		w.end(t, "eager-saved")
		// A session made within 10 s of the boot counts as from before it, and
		// the saver would never drop the one closed below.
		w.env = append(w.env, state.BootTimeEnv+"="+time.Now().Add(-12*time.Second).Format(time.RFC3339Nano))
		w.oweBootstrap(t)
		stillAsleep(t)
		watched := w.open(t)
		w.end(t, watched)
		w.awaitDropped(t, watched)
		stillAsleep(t)
	})
}
