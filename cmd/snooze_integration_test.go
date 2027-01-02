//go:build integration

package cmd_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/hookowner"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/snooze"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/zmxtest"
)

// zWakes is the end of the bottom line with the highlight on a session asleep, which
// tells one snoozed from there.
const zWakes = "wake"

// snoozedJustNow is on the screen a window is left on once the session snoozed from
// inside it is asleep. Its title is drawn over the last one's, a letter here and there.
const snoozedJustNow = "Snoozed just now."

// altZ is Portal's default snooze key, as a terminal without the newer encoding
// sends it.
const altZ = "\x1bz"

// workingWorld is a world with its saver running and one session in it, saved
// with a label, working in a directory other than the one it was made in,
// keptLine on its screen, and its lazy resume command marking mark.
func workingWorld(t *testing.T) (w *bootWorld, name, workDir, mark string) {
	t.Helper()
	w = newBootWorld(t)
	w.portal(t, "list")
	name = w.open(t)
	workDir = filepath.Join(realPath(t, t.TempDir()), "worktree")
	if err := os.Mkdir(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	client := zmxtest.Attach(t, w.dir.Backend, name)
	// A session just made is where it was started, whatever its shell does, so
	// one recorded elsewhere is old enough for a snooze to look.
	first := filepath.Dir(workDir)
	client.Type(t, "cd "+first+"\r")
	w.awaitCwd(t, name, first)
	client.Type(t, "cd "+workDir+"\r")
	// The line typed never holds the words it prints.
	client.Type(t, "printf 'kept while it %s\\n' slept\r")
	awaitSessionHistory(t, w.dir.Backend, name, "the work's output", func(h string) bool {
		return strings.Contains(ansi.Strip(h), keptLine)
	})
	if _, err := sessionindex.Update(w.dir.StateDir, "cli", func(idx *sessionindex.Index) error {
		return idx.SetLabel(name, "night shift")
	}); err != nil {
		t.Fatal(err)
	}
	mark = filepath.Join(t.TempDir(), "hook-ran")
	w.hook(t, name, "touch "+mark, "lazy")
	return w, name, workDir, mark
}

// assertAsleep checks name has ended and is asleep by a snooze, with its label,
// the directory its work ran in and its resume command.
func (w *bootWorld) assertAsleep(t *testing.T, name, workDir string) {
	t.Helper()
	w.assertGone(t, name)
	e, held := w.entry(name)
	if !held || !e.Owed || !e.Snoozed() || e.Label != "night shift" || e.Cwd != workDir {
		t.Errorf("entry for %s = %+v, %v; want it snoozed, labelled, to come back in %s\n--- portal.log ---\n%s", name, e, held, workDir, w.log())
	}
	if saved, err := os.ReadFile(filepath.Join(w.dir.StateDir, filepath.FromSlash(e.ScrollbackFile))); err != nil || !strings.Contains(ansi.Strip(string(saved)), keptLine) {
		t.Errorf("%s's transcript = %q, %v; want what it last showed", name, saved, err)
	}
	if body := hooksBody(t, w); !strings.Contains(body, `"`+name+`"`) {
		t.Errorf("hooks.json = %s, want %s's resume command kept", body, name)
	}
}

// assertOpensAsItWas opens name on a terminal, with its transcript on it, its
// label kept and its shell where its work ran.
func (w *bootWorld) assertOpensAsItWas(t *testing.T, name, workDir string) {
	t.Helper()
	p := w.terminal(t, "open", name)
	p.awaitAfter(t, 0, keptLine)
	w.awaitNoFlags(t)
	at := p.mark()
	p.typeIn(t, "printf 'in %s.\\n' \"$PWD\"\r")
	p.awaitAfter(t, at, "in "+workDir+".")
	if e, held := w.entry(name); !held || e.Label != "night shift" {
		t.Errorf("entry for %s = %+v, %v once opened; want its label kept", name, e, held)
	}
}

// A session snoozed from the list sleeps, however long the saver runs, until it
// is opened, and comes back with its scrollback, label, directory and resume
// command.
func TestSnoozeFromTheListAgainstZmx(t *testing.T) {
	w, name, workDir, mark := workingWorld(t)
	p := w.terminal(t, "open")
	p.awaitAfter(t, 0, "night shift")

	at := p.mark()
	p.typeIn(t, "z")
	p.awaitAfter(t, at, zWakes)

	w.assertAsleep(t, name, workDir)
	// The drop's wait is a second here, so the saver would have dropped by now
	// a session it took for closed.
	w.awaitPolls(t, 4)
	w.assertAsleep(t, name, workDir)
	if flags, err := state.Snoozing.Lapsed(w.dir.StateDir); err != nil || state.Snoozing.Raised(w.dir.StateDir, name) || len(flags) != 0 {
		t.Errorf("the snoozing flag stands (lapsed %v, %v), want it lowered", flags, err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the resume command ran while its session slept")
	}

	p.typeIn(t, "\r")
	w.awaitFile(t, mark, name+"'s resume command")
	p.awaitAfter(t, at, keptLine)
	w.awaitNoFlags(t)
	if e, held := w.entry(name); !held || e.Owed || e.Snoozed() {
		t.Errorf("entry for %s = %+v, %v once back; want it awake", name, e, held)
	}
	w.assertOpensAsItWas(t, name, workDir)

	t.Run("and the user's close of it is then a close", func(t *testing.T) {
		w.end(t, name)
		w.awaitDropped(t, name)
	})
}

// The snooze key, typed inside a session at work: Portal detaches, and the
// picker asks and then snoozes it, leaving its window on the screen that says so, where
// Enter brings it back and Esc goes to the list. The program in it ends as on a closed window, by SIGHUP,
// and keeps the resume command it registered.
func TestSnoozeKeyAgainstZmx(t *testing.T) {
	w, name, workDir, mark := workingWorld(t)
	told := filepath.Join(t.TempDir(), "told")
	p := w.terminal(t, "open", name)
	p.awaitAfter(t, 0, keptLine)
	// It runs one program throughout: one of many short ones may end as it is looked at,
	// and the prompt then can't say what runs.
	agent := fmt.Sprintf(`trap 'echo other >%s; exit' HUP; printf 'agent %%s\n' ready; sleep 600 & wait`, told)
	p.typeIn(t, "/bin/sh -c "+shellSingleQuoted(agent)+"\r")
	p.awaitAfter(t, 0, "agent ready")

	// A row above it, asleep or not, so the highlight on it was put there.
	other := w.open(t)

	at := p.mark()
	p.typeIn(t, altZ)
	p.answer(t, at, "is running. Snoozing ends it.")
	p.awaitAfter(t, at, snoozedJustNow)
	if shown := p.shownSince(at); strings.Contains(shown, pickerMark) {
		t.Errorf("it went by way of the list:\n%s", shown)
	}

	w.assertAsleep(t, name, workDir)
	w.awaitFile(t, told, "the agent's end hook, told by SIGHUP")

	p.typeIn(t, "\r")
	w.awaitFile(t, mark, name+"'s resume command")
	p.awaitClients(t, name, 1)
	w.assertRunning(t, name, other)
	w.awaitNoFlags(t)

	at = p.mark()
	p.typeIn(t, altZ)
	p.awaitAfter(t, at, snoozedJustNow)
	w.assertAsleep(t, name, workDir)
	p.typeIn(t, "\x1b")
	p.awaitAfter(t, at, pickerMark)
	p.awaitAfter(t, at, zWakes)
	time.Sleep(pickerRest)
	p.typeIn(t, "\r")
	p.awaitClients(t, name, 1)
	w.assertRunning(t, name, other)
}

// A snooze asks about what the session runs as its key is pressed, however lately
// that began, and never about a shell at its prompt, though a job of its runs on
// behind it.
func TestSnoozeAsksOfWhatRunsNowAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	name := w.open(t)
	p := w.terminal(t, "open", name)
	p.awaitClients(t, name, 1)
	left := func(says string) {
		t.Helper()
		if out, err := w.command("snooze", name).CombinedOutput(); err == nil || !strings.Contains(string(out), name+" was left running: "+says) {
			t.Errorf("portal snooze = %v, %s; want it left: %s", err, out, says)
		}
	}
	asksThenBack := func(asks string) {
		t.Helper()
		at := p.mark()
		p.typeIn(t, altZ)
		p.awaitAfter(t, at, asks)
		time.Sleep(time.Second)
		p.typeIn(t, "\x1b")
		p.awaitClients(t, name, 1)
		w.assertRunning(t, name)
	}

	at := p.mark()
	p.typeIn(t, "sleep 1000 & printf 'began %s.\\n' now; sleep 1001\r")
	p.awaitAfter(t, at, "began now.")
	asksThenBack("sleep is running. Snoozing ends it.")
	left("sleep is running in it")

	p.typeIn(t, ctrlZ)
	at = p.mark()
	p.typeIn(t, "printf 'now %s.\\n' suspended\r")
	p.awaitAfter(t, at, "now suspended.")
	asksThenBack("sleep is suspended. Snoozing ends it.")
	left("sleep is suspended in it")

	at = p.mark()
	p.typeIn(t, "kill -9 %2; wait %2; printf 'now %s.\\n' ended\r")
	p.awaitAfter(t, at, "now ended.")
	at = p.mark()
	p.typeIn(t, altZ)
	p.awaitAfter(t, at, snoozedJustNow)
	if shown := p.shownSince(at); strings.Contains(shown, "Snooze session?") {
		t.Errorf("at its prompt it was asked about:\n%s", shown)
	}
	w.assertGone(t, name)
}

// An upgrade owes a bootstrap with no restart. One brings back the sessions a
// stop ended whose resume command is eager, and never one the user snoozed.
func TestSnoozeOutlastsABootstrapAgainstZmx(t *testing.T) {
	w, name, workDir, mark := workingWorld(t)
	w.hook(t, name, "touch "+mark, "eager")
	if err := w.snoozer(t, w.dir.Backend, func() {}).Snooze(t.Context(), name); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	for owed, owe := range map[string]func(){
		"by an upgrade":    func() { w.oweBootstrap(t) },
		"by a saver ended": func() { w.endSaver(t) },
	} {
		before := w.bootstraps()
		owe()
		if got := w.portal(t, "list", "--long"); !lastAsleep(got) || w.bootstraps() != before+1 {
			t.Errorf("after a bootstrap owed %s, portal list --long = %q, want it asleep still", owed, got)
		}
		w.assertRunning(t)
		w.assertAsleep(t, name, workDir)
	}

	w.assertOpensAsItWas(t, name, workDir)
	w.awaitFile(t, mark, name+"'s resume command")
}

// An open of a session being snoozed waits for it to end, and brings it back.
func TestOpenOfASessionBeingSnoozedAgainstZmx(t *testing.T) {
	w, name, _, mark := workingWorld(t)
	var opener *portalTerm
	opening := cutShort{Backend: w.dir.Backend, afterKill: func() {}, beforeKill: func() {
		opener = w.terminal(t, "open", name)
		if !harnesstest.PollUntil(t, bootSettle, 20*time.Millisecond, func() bool {
			return strings.Contains(w.log(), "resolve: resolved target="+name+" ")
		}) {
			t.Error("the open never resolved its session")
		}
		// Past its other reads, to its wait for the lock.
		time.Sleep(500 * time.Millisecond)
	}}

	if err := w.snoozer(t, opening, func() {}).Snooze(t.Context(), name); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	w.awaitFile(t, mark, name+"'s resume command")
	opener.awaitAfter(t, 0, keptLine)
	w.assertRunning(t, name)
	if shown := opener.shownSince(0); strings.Contains(shown, "No session found") {
		t.Errorf("the open shows %q, want the session", shown)
	}
	if e, held := w.entry(name); !held || e.Snoozed() || e.Label != "night shift" {
		t.Errorf("entry for %s = %+v, %v; want it awake, its label kept", name, e, held)
	}
}

// z then q leaves no picker to say the snooze failed, so Portal says it to the
// shell.
func TestSnoozeThatFailsAsThePickerClosesAgainstZmx(t *testing.T) {
	w, name, _, _ := workingWorld(t)
	p := w.terminal(t, "open")
	p.awaitAfter(t, 0, "night shift")
	zmxtest.StopDaemon(t, w.dir.Backend, name)

	at := p.mark()
	p.typeIn(t, "zq")

	p.awaitAfter(t, at, "Couldn't snooze night shift: it isn't answering. It's still running.")
	if code := p.exitCode(t); code != 0 {
		t.Errorf("portal exited %d, want 0", code)
	}
}

// shellSingleQuoted is s as one word of a shell's line.
func shellSingleQuoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// snoozer is Portal's own snooze, with the steps the test puts in the way.
func (w *bootWorld) snoozer(t *testing.T, sessions snooze.Sessions, saved func()) snooze.Snoozer {
	t.Helper()
	store, owners := hooks.NewStore(w.hooksFile(t)), hookowner.Judge{Read: proctable.Read}
	return snooze.New(snooze.Config{
		Backend:  sessions,
		StateDir: w.dir.StateDir,
		Index:    sessionindex.In(w.dir.StateDir),
		Hooks:    store,
		Left:     owners.LeftIn(w.dir.Backend, store),
		WorkDir:  owners.WorkDirIn(w.dir.Backend, store),
		Save: func(ctx context.Context, live backend.Session) snooze.Capture {
			last := saver.CaptureLast(ctx, w.dir.Backend, w.dir.StateDir, live)
			saved()
			return last
		},
		Lock: func(ctx context.Context, name string) (func(), error) {
			return runnerreg.New(w.dir.StateDir).LockTake(ctx, name, snooze.LockWait)
		},
		Forget: func(dropped ...sessionindex.Entry) { state.Forget(w.dir.StateDir, store, "tui", dropped...) },
		Via:    "tui",
	})
}

// cutShort is the zmx backend, a snooze through which dies as it asks for the
// kill, before it is sent or after.
type cutShort struct {
	*zmx.Backend
	beforeKill, afterKill func()
}

func (c cutShort) Kill(ctx context.Context, name string) error {
	c.beforeKill()
	err := c.Backend.Kill(ctx, name)
	c.afterKill()
	return err
}

// A snooze cut short after each of its steps loses nothing: the session runs on
// or is asleep, opens as it was either way, and the user's close of it later
// is a close. A kill's steps are a snooze's, up to its last.
func TestSnoozeCutShortLosesNothingAgainstZmx(t *testing.T) {
	cutShortLosesNothing(t, snooze.Snoozer.Snooze)
}

func TestKillCutShortLosesNothingAgainstZmx(t *testing.T) {
	cutShortLosesNothing(t, snooze.Snoozer.Kill)
}

func cutShortLosesNothing(t *testing.T, end func(s snooze.Snoozer, ctx context.Context, name string) error) {
	nothing := func() {}
	for _, tc := range []struct {
		after                        string
		saved, beforeKill, afterKill func()
		asleep                       bool
	}{
		{after: "its capture", saved: func() { runtime.Goexit() }, beforeKill: nothing, afterKill: nothing},
		{after: "its mark", saved: nothing, beforeKill: func() { runtime.Goexit() }, afterKill: nothing},
		{after: "its kill", saved: nothing, beforeKill: nothing, afterKill: func() { runtime.Goexit() }, asleep: true},
	} {
		t.Run("after "+tc.after, func(t *testing.T) {
			w, name, workDir, _ := workingWorld(t)
			dead := make(chan struct{})
			go func() {
				defer close(dead)
				_ = end(w.snoozer(t, cutShort{w.dir.Backend, tc.beforeKill, tc.afterKill}, tc.saved), context.Background(), name)
			}()
			<-dead
			if !state.Snoozing.Raised(w.dir.StateDir, name) {
				t.Fatal("the flag is down, so it wasn't cut short")
			}
			w.awaitPolls(t, 2)

			if tc.asleep {
				w.assertAsleep(t, name, workDir)
				w.assertOpensAsItWas(t, name, workDir)
				w.assertClosedByItsEnd(t, name)
				return
			}
			w.assertRunning(t, name)
			w.lapse(t, name)
			if !harnesstest.PollUntil(t, bootSettle, 20*time.Millisecond, func() bool {
				e, held := w.entry(name)
				return held && !e.Owed && !e.Snoozed()
			}) {
				e, _ := w.entry(name)
				t.Fatalf("entry = %+v once the flag lapsed; want its running session awake\n--- portal.log ---\n%s", e, w.log())
			}
			w.assertOpensAsItWas(t, name, workDir)
			w.end(t, name)
			w.awaitDropped(t, name)
		})
	}
}

// lapse ages name's snoozing flag past its life.
func (w *bootWorld) lapse(t *testing.T, name string) {
	t.Helper()
	path, err := state.Snoozing.Path(w.dir.StateDir, name)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
}

// A kill sent to a session that doesn't answer may land any time later. The
// session is left marked, so it is asleep when it does, and never taken for
// the user's close.
func TestSnoozeWhoseKillLandsLateAgainstZmx(t *testing.T) {
	w, name, workDir, _ := workingWorld(t)
	var daemon int
	stalled := cutShort{Backend: w.dir.Backend, beforeKill: func() { daemon = zmxtest.StopDaemon(t, w.dir.Backend, name) }, afterKill: func() {}}

	err := w.snoozer(t, stalled, func() {}).Snooze(t.Context(), name)

	if !errors.Is(err, snooze.ErrUnconfirmed) {
		t.Fatalf("Snooze = %v, want it unconfirmed", err)
	}
	w.awaitPolls(t, 2)
	if e, held := w.entry(name); !held || !e.Snoozed() {
		t.Errorf("entry = %+v, %v while the kill may land; want it marked", e, held)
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
	w.assertAsleep(t, name, workDir)
	w.flagAfresh(t, name)
	w.assertOpensAsItWas(t, name, workDir)
	w.assertClosedByItsEnd(t, name)
}

// flagAfresh has the snoozing flag that name's snooze or kill left up as good as new,
// however long this test took to come to open it.
func (w *bootWorld) flagAfresh(t *testing.T, name string) {
	t.Helper()
	if err := state.Snoozing.Set(w.dir.StateDir, name); err != nil {
		t.Fatal(err)
	}
}

// assertClosedByItsEnd ends the running session name, as its user's exit does, and holds
// that to being a close: opened again, it is no longer what a snooze or a kill was ending.
func (w *bootWorld) assertClosedByItsEnd(t *testing.T, name string) {
	t.Helper()
	if state.Snoozing.Raised(w.dir.StateDir, name) {
		t.Errorf("%s runs with the flag up of what ended it before", name)
	}
	w.end(t, name)
	w.awaitDropped(t, name)
}
