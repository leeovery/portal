//go:build integration

package cmd_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/commitlock"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/hookstest"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/zmxtest"
)

func hooksBody(t *testing.T, w *bootWorld) string {
	t.Helper()
	return string(hookstest.HooksFileBytes(t, w.hooksFile(t)))
}

// stagePanel makes the session name as a build that had a resume panel left
// one waiting on it: its flag raised, and its shell running the panel's
// waiting step, here a shell under portal's name whose script is its first
// argument, state.
func (w *bootWorld) stagePanel(t *testing.T, name string) {
	t.Helper()
	dir := t.TempDir()
	portal := filepath.Join(dir, "portal")
	if err := os.Symlink("/bin/bash", portal); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state"), []byte("printf '\\033[?1049hthe panel'\nsleep 600\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := state.ResumePending.Set(w.dir.StateDir, name); err != nil {
		t.Fatal(err)
	}
	const chain = `"$1" state resume-wait --command true --session "$2"; exec sleep 600`
	live, err := w.dir.Backend.Create(t.Context(), name, dir, []string{"/bin/sh", "-c", chain, "sh", portal, name})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	if _, err := sessionindex.Update(w.dir.StateDir, "cli", func(idx *sessionindex.Index) error {
		_, err := idx.Claim(name, dir, live.Created, live.PID, state.ClaimRule(w.dir.StateDir, w.dir.Backend.ValidateName))
		return err
	}); err != nil {
		t.Fatalf("save %s: %v", name, err)
	}
	w.awaitDrawn(t, name)
}

// saveTranscript has name's entry name a transcript ending on keptLine, and
// returns its path.
func (w *bootWorld) saveTranscript(t *testing.T, name string) string {
	t.Helper()
	e, held := w.entry(name)
	if !held {
		t.Fatalf("%s has no entry", name)
	}
	file, err := state.SessionScrollbackFile(name, e.CreatedAt, e.PID)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(w.dir.StateDir, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("$ make\r\n"+keptLine+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := sessionindex.Update(w.dir.StateDir, "cli", func(idx *sessionindex.Index) error {
		idx.SetScrollback(name, file)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return path
}

// The first start after the upgrade finds sessions still waiting on the older
// build's resume panel. It ends each and leaves it asleep, with everything
// saved for it, and leaves alone one that had been answered.
func TestUpgradePutsASessionOnItsResumePanelToSleepAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	mark := filepath.Join(t.TempDir(), "hook-ran")
	w.stagePanel(t, "waiting")
	transcript := w.saveTranscript(t, "waiting")
	w.hook(t, "waiting", "touch "+mark, "lazy")
	if _, err := w.dir.Backend.Create(t.Context(), "answered", t.TempDir(), []string{"/bin/sh", "-c", "exec sleep 600"}); err != nil {
		t.Fatal(err)
	}
	if err := state.ResumePending.Set(w.dir.StateDir, "answered"); err != nil {
		t.Fatal(err)
	}
	daemon := zmxtest.Daemon(t, w.dir.Backend, "answered")

	listed := w.portal(t, "list", "--long")

	w.assertRunning(t, "answered")
	if got := zmxtest.Daemon(t, w.dir.Backend, "answered"); got != daemon {
		t.Errorf("the answered session runs under %d, want %d, never touched", got, daemon)
	}
	lines := strings.Split(strings.TrimSpace(listed), "\n")
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "waiting ") || !strings.HasSuffix(last, " asleep") {
		t.Errorf("portal list --long =\n%s\nwant waiting last, asleep", listed)
	}
	if e, held := w.entry("waiting"); !held || !e.Owed || e.Asleep.By != sessionindex.AsleepByStop || e.ScrollbackFile == "" {
		t.Errorf("waiting's entry = %+v, %v; want it owed a restore, a stop's, its transcript named", e, held)
	}
	if saved, err := os.ReadFile(transcript); err != nil || !strings.Contains(string(saved), keptLine) {
		t.Errorf("waiting's transcript = %q, %v; want it as it was saved", saved, err)
	}
	if body := hooksBody(t, w); !strings.Contains(body, `"waiting"`) {
		t.Errorf("hooks.json = %s, want waiting's hook kept", body)
	}
	w.awaitNoFlags(t)
	if _, err := os.Stat(mark); err == nil {
		t.Error("the resume command ran as its session was put to sleep")
	}

	t.Run("opening it then runs its resume command over its transcript", func(t *testing.T) {
		p := w.terminal(t, "open", "waiting")

		w.awaitFile(t, mark, "waiting's resume command")
		p.awaitAfter(t, 0, keptLine)
	})
}

// Nobody snoozed a session a restart left waiting on the panel, so one whose
// resume command has been set eager since comes back as after any restart.
func TestUpgradeBringsBackAnEagerSessionOnItsResumePanelAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	mark := filepath.Join(t.TempDir(), "hook-ran")
	w.stagePanel(t, "waiting")
	w.saveTranscript(t, "waiting")
	w.hook(t, "waiting", "touch "+mark, "eager")

	w.portal(t, "list")

	w.awaitFile(t, mark, "waiting's resume command")
	w.awaitNoFlags(t)
	w.assertRunning(t, "waiting")
	if e, held := w.entry("waiting"); !held || e.Owed || e.LeftAsleep() {
		t.Errorf("waiting's entry = %+v, %v; want it awake", e, held)
	}
}

// An older build's panel runs whatever Portal is installed, so the last step
// of its chain may be this build's before any command has bootstrapped it.
func TestThePanelsLastStepLeavesItsSessionAsleepAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	name := w.open(t)
	w.saveTranscript(t, name)
	if err := state.ResumePending.Set(w.dir.StateDir, name); err != nil {
		t.Fatal(err)
	}

	if out, err := w.command("state", "resume-recover", "--session", name).CombinedOutput(); err != nil {
		t.Fatalf("state resume-recover: %v\n%s", err, out)
	}
	w.assertGone(t, name)

	watched := w.open(t)
	w.end(t, watched)
	w.awaitDropped(t, watched)
	if e, held := w.entry(name); !held || !e.Owed || e.Asleep.By != sessionindex.AsleepByStop {
		t.Errorf("entry for %s = %+v, %v; want it kept, owed, a stop's\n--- portal.log ---\n%s", name, e, held, w.log())
	}
	if listed := w.portal(t, "list", "--long"); !strings.HasPrefix(listed, name+" ") || !strings.HasSuffix(listed, " asleep\n") {
		t.Errorf("portal list --long = %q, want %s asleep", listed, name)
	}
}

// The last step's shell ends as the step does, and the session with it, so
// one that can't be marked asleep is handed its login shell in that shell's
// place. Ended, it would read as closed, and the saver would drop it.
func TestThePanelsLastStepKeepsASessionItCannotMarkAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	const name = "waiting"
	run, modes := filepath.Join(t.TempDir(), "run"), filepath.Join(t.TempDir(), "modes")
	const chain = `stty -icanon -echo -isig; echo the panel; while [ ! -e "$1" ]; do sleep 0.05; done
"$2" state resume-recover --session "$3"
s=$?; exit $s`
	isolated := append([]string{"/bin/sh", "-c", `exec /usr/bin/env -i ZMX_SESSION="$ZMX_SESSION" "$@"`, "sh"}, w.env...)
	live, err := w.dir.Backend.Create(t.Context(), name, t.TempDir(), append(isolated, "/bin/sh", "-c", chain, "sh", run, w.binary, name))
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	if _, err := sessionindex.Update(w.dir.StateDir, "cli", func(idx *sessionindex.Index) error {
		_, err := idx.Claim(name, "", live.Created, live.PID, state.ClaimRule(w.dir.StateDir, w.dir.Backend.ValidateName))
		return err
	}); err != nil {
		t.Fatalf("save %s: %v", name, err)
	}
	w.awaitDrawn(t, name)
	if err := state.ResumePending.Set(w.dir.StateDir, name); err != nil {
		t.Fatal(err)
	}

	// Held for longer than the step waits for it.
	lock := commitlock.HoldForTest(t, w.dir.StateDir)
	if err := os.WriteFile(run, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !harnesstest.PollUntil(t, bootSettle, 20*time.Millisecond, func() bool {
		return strings.Contains(w.log(), "hydrate: session not put to sleep, so it has its shell session="+name+" ")
	}) {
		t.Fatalf("the step never gave up on marking %s\n--- portal.log ---\n%s", name, w.log())
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}

	client := zmxtest.Attach(t, w.dir.Backend, name)
	client.Type(t, "stty -a > "+modes+".part; mv "+modes+".part "+modes+"\r")
	w.awaitFile(t, modes, name+"'s login shell, reading what is typed")
	got, err := os.ReadFile(modes)
	if err != nil {
		t.Fatal(err)
	}
	for _, off := range []string{"-icanon", "-echo ", "-isig"} {
		if strings.Contains(string(got), off) {
			t.Errorf("its terminal's modes hold %s, want the ones a shell needs back:\n%s", off, got)
		}
	}
	watched := w.open(t)
	w.end(t, watched)
	w.awaitDropped(t, watched)
	w.assertRunning(t, name)
	if e, held := w.entry(name); !held || e.Owed {
		t.Errorf("entry for %s = %+v, %v; want it kept, its session running on\n--- portal.log ---\n%s", name, e, held, w.log())
	}
	w.awaitNoFlags(t)
}
