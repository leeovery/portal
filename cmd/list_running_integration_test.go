//go:build integration

package cmd_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/zmxtest"
)

// awaitForeground waits for the saver to record program, or with none a shell at
// its prompt, as what has name's terminal.
func (w *bootWorld) awaitForeground(t *testing.T, name, program string) {
	t.Helper()
	var got sessionindex.Entry
	if !harnesstest.PollUntil(t, dropSettle, 50*time.Millisecond, func() bool {
		got, _ = w.entry(name)
		return got.Foreground.Program == program && got.Foreground.Prompt == (program == "")
	}) {
		t.Fatalf("%s's foreground = %+v, want %q there\n--- portal.log ---\n%s", name, got.Foreground, program, w.log())
	}
}

// awaitSettled waits for a program to have settled as what name runs.
func (w *bootWorld) awaitSettled(t *testing.T, name string) foreground.State {
	t.Helper()
	var got sessionindex.Entry
	if !harnesstest.PollUntil(t, dropSettle, 50*time.Millisecond, func() bool {
		got, _ = w.entry(name)
		return got.Foreground.Settled.Program != ""
	}) {
		t.Fatalf("%s's foreground = %+v, want a program settled there\n--- portal.log ---\n%s", name, got.Foreground, w.log())
	}
	return got.Foreground.Settled
}

// assertListedAs holds list --long, with one session, to its state and program.
func (w *bootWorld) assertListedAs(t *testing.T, state, program string) {
	t.Helper()
	got := strings.Split(strings.TrimSpace(w.portal(t, "list", "--long")), "    ")
	if len(got) != 8 || got[4] != state || got[7] != program {
		t.Errorf("portal list --long = %q, want its state %q and its program %q", got, state, program)
	}
}

// A program that reports nothing is named, by its name alone, while it runs, and
// its session is a shell once it has ended.
func TestTheProgramASessionRunsIsNamedAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	name := w.open(t)
	client := zmxtest.Attach(t, w.dir.Backend, name)
	w.awaitForeground(t, name, "")
	client.Type(t, "/bin/sleep 1000\r")
	w.awaitForeground(t, name, "sleep")
	w.assertListedAs(t, "running", "sleep")

	client.Type(t, "\x03")
	w.awaitForeground(t, name, "")
	w.assertListedAs(t, "shell", "-")
}

// A script is one program from its start to its end, whatever it runs and
// between that, over several polls, and as it waits at a read.
func TestAScriptIsNamedThroughoutAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	name := w.open(t)
	client := zmxtest.Attach(t, w.dir.Backend, name)
	script, asked := filepath.Join(t.TempDir(), "deploy.sh"), filepath.Join(t.TempDir(), "asked")
	body := "#!/bin/bash\nfor i in {1..40}; do /bin/sleep 0.2; done\n: > '" + asked + "'\nread answer\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	reading := func() bool {
		_, err := os.Stat(asked)
		return err == nil
	}

	w.awaitForeground(t, name, "")
	client.Type(t, "'"+script+"'\r")
	w.awaitForeground(t, name, "deploy.sh")
	if !harnesstest.PollUntil(t, dropSettle, 100*time.Millisecond, func() bool {
		w.assertListedAs(t, "running", "deploy.sh")
		return reading()
	}) {
		t.Fatal("the script never came to its read")
	}
	w.awaitPolls(t, 2)
	w.awaitForeground(t, name, "deploy.sh")
	w.assertListedAs(t, "running", "deploy.sh")

	client.Type(t, "yes\r")
	w.awaitForeground(t, name, "")
	w.assertListedAs(t, "shell", "-")
}

// A program with no resume command ends first in a shutdown too, and its shell
// is polled at its prompt until the sessions go. It is what the session ran.
func TestAProgramEndedByAShutdownWasRunningAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.keepEnded()
	w.portal(t, "list")
	name := w.open(t)
	client := zmxtest.Attach(t, w.dir.Backend, name)
	w.awaitForeground(t, name, "")
	client.Type(t, "/bin/sleep 1000\r")
	ran := w.awaitSettled(t, name)

	client.Type(t, "\x03")
	w.awaitPolls(t, 3)
	w.assertListedAs(t, "shell", "-")
	w.endSaver(t)
	if e, _ := w.entry(name); ran.Program != "sleep" || e.Foreground.Settled != ran {
		t.Errorf("the session is said to have run %+v, want sleep, %+v", e.Foreground, ran)
	}
	w.end(t, name)

	w.portal(t, "list")
	w.assertRunning(t)
	w.listBy(t, prefs.ModeByState)
	w.terminal(t, "open").awaitAfter(t, 0, "was running")
}

// A program left in a shell typed inside the session leaves a prompt that isn't
// the session's own process's, which the next poll finds: its row waits for
// nothing more, though what it would say after a stop does.
func TestAProgramLeftInAShellInsideASessionAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.keepEnded()
	w.portal(t, "list")
	name := w.open(t)
	client := zmxtest.Attach(t, w.dir.Backend, name)
	w.awaitForeground(t, name, "")
	client.Type(t, "/bin/bash --norc --noprofile\r")
	w.awaitPolls(t, 1)
	w.assertListedAs(t, "shell", "-")
	client.Type(t, "/bin/sleep 1000\r")
	ran := w.awaitSettled(t, name)
	w.assertListedAs(t, "running", "sleep")

	client.Type(t, "\x03")
	w.awaitPolls(t, 2)
	w.assertListedAs(t, "shell", "-")
	if e, _ := w.entry(name); e.Foreground.Settled != ran {
		t.Errorf("the session's foreground = %+v, want %+v settled there still", e.Foreground, ran)
	}
}
