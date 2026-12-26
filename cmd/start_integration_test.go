//go:build integration

package cmd_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/zmxtest"
)

// toldItsReportsAreRead is what an agent that asked as it started says it was
// told: Portal's answer, then what the terminal is, as zmx itself says it.
const toldItsReportsAreRead = `support "\x1b]7501;?:states=idle,working,done,blocked,error:kinds=permission,question,auth\x1b\\\x1b[?62;22c"`

// startWait is how long portal start stays for a program that never asks.
const startWait = 10 * time.Second

// startedColumns is the one line portal start printed.
func startedColumns(t *testing.T, out string) (name, folder, did string) {
	t.Helper()
	columns := strings.Split(strings.TrimSuffix(out, "\n"), "\t")
	if len(columns) != 3 || strings.Contains(columns[2], "\n") {
		t.Fatalf("portal start printed %q, want one line of three columns", out)
	}
	return columns[0], columns[1], columns[2]
}

// awaitHeld waits for a terminal to hold name.
func (w *bootWorld) awaitHeld(t *testing.T, name string) {
	t.Helper()
	if !harnesstest.PollUntil(t, bootSettle, 10*time.Millisecond, func() bool {
		held, err := backend.Held(t.Context(), w.dir.Backend, name)
		return err == nil && held
	}) {
		t.Fatalf("no terminal ever held %s\n--- portal.log ---\n%s", name, w.log())
	}
}

// An agent asks once, as it starts, whether its reports are read. Started with
// nobody watching, it is told they are, and is heard from then on.
func TestStartedAgentIsHeardWithNobodyWatchingAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")

	// It asks as the first thing it does, and is started with no terminal
	// anywhere: portal's own output is a pipe.
	a := w.standIn(t, "")
	a.tell(t, "support")
	began := time.Now()
	name, folder, did := startedColumns(t, w.portal(t, "start", "-p", a.work, "--label", "night shift", "--", a.line))
	took := time.Since(began)
	a.session = name

	if folder != a.work || did != "new" {
		t.Errorf("portal start said %q in %q, want it new in %s", did, folder, a.work)
	}
	if e, held := w.entry(name); !held || e.Label != "night shift" {
		t.Errorf("entry for %s = %+v, %v; want it labelled", name, e, held)
	}
	a.conversation(t)
	if got := a.hear(t); got != toldItsReportsAreRead {
		t.Errorf("the agent was told %s, want %s", got, toldItsReportsAreRead)
	}
	if took >= startWait {
		t.Errorf("portal start took %s, want it gone once the agent had asked", took)
	}
	w.assertNobodyHolds(t, name)
	a.ask(t, "report state=working")
	w.awaitDoing(t, name, agents.Working)

	// Its resume command starts it again, heard again.
	a.ask(t, "report state=done")
	w.awaitDoing(t, name, agents.Finished)
	if got := w.portal(t, "snooze", "night shift"); got != name+"\tsnoozed\n" {
		t.Errorf("portal snooze printed %q, want %s snoozed", got, name)
	}
	w.assertGone(t, name)
	a.tell(t, "support")
	again, folder, did := startedColumns(t, w.portal(t, "start", "-s", name))
	if again != name || folder != a.work || did != "brought back" {
		t.Errorf("portal start said %q %q in %q, want %s brought back in %s", again, did, folder, name, a.work)
	}
	a.conversation(t)
	if got := a.hear(t); got != toldItsReportsAreRead {
		t.Errorf("brought back, the agent was told %s, want %s", got, toldItsReportsAreRead)
	}
	a.ask(t, "report state=working")
	w.awaitDoing(t, name, agents.Working)
	w.assertNobodyHolds(t, name)
}

// A person who opens a session while Portal's unseen terminal is on it gets it
// at once, at their own size, and keeps it.
func TestOpenOfASessionJustStartedAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	work := filepath.Join(realPath(t, t.TempDir()), "proj")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}

	began := time.Now()
	run := w.start(t, "start", "-p", work, "--", "echo ready-$((6*7)); exec cat")
	var name string
	if !harnesstest.PollUntil(t, bootSettle, 10*time.Millisecond, func() bool {
		name, _, _ = strings.Cut(run.read(t, run.stdout), "\t")
		return name != ""
	}) {
		t.Fatalf("portal start printed nothing\n%s", run.read(t, run.stderr))
	}
	w.awaitHeld(t, name)

	p := w.terminal(t, "open", name)
	p.awaitAfter(t, 0, "ready-42")
	p.awaitClients(t, name, 1)
	at := p.mark()
	p.typeIn(t, "mine\r")
	p.awaitAfter(t, at, "mine")

	if _, stderr, err := run.wait(t); err != nil {
		t.Errorf("portal start: %v\n%s", err, stderr)
	}
	if took := time.Since(began); took >= startWait {
		t.Errorf("the open was served and portal start gone after %s, want both long before the %s it may stay", took, startWait)
	}
	p.awaitClients(t, name, 1)
	at = p.mark()
	p.typeIn(t, "still mine\r")
	p.awaitAfter(t, at, "still mine")
	w.assertRunning(t, name)
}

// Nothing of a session already running changes, whoever is in it, and the
// terminal portal start is typed in stays where it is.
func TestStartMovesNoTerminalAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	home, other := w.open(t), w.open(t)
	at, there := w.terminal(t, "open", home), w.terminal(t, "open", other)
	at.showsSession(t, home, 20)
	there.showsSession(t, other, 20)
	shown := there.mark()
	before, err := w.dir.Backend.Session(t.Context(), other)
	if err != nil {
		t.Fatal(err)
	}

	marked := filepath.Join(t.TempDir(), "started")
	line := fmt.Sprintf("PATH=%s:$PATH %s start -s %s -p %s -- true > %s; echo rc-$?\r",
		filepath.Dir(zmxtest.Binary(t)), w.binary, other, before.Dir, marked)
	from := at.mark()
	at.typeIn(t, line)
	at.awaitAfter(t, from, "rc-2")
	at.typeIn(t, strings.Replace(line, " -- true", "", 1))
	at.awaitAfter(t, from, "rc-0")

	at.showsSession(t, home, 21)
	after, err := w.dir.Backend.Session(t.Context(), other)
	if err != nil || after != before {
		t.Errorf("the running session = %+v, %v; want it as it was, %+v", after, err, before)
	}
	if got := there.shownSince(shown); got != "" {
		t.Errorf("the terminal in the running session was drawn %q, want nothing", got)
	}
	there.showsSession(t, other, 22)
	said, err := os.ReadFile(marked)
	if err != nil || !strings.HasPrefix(string(said), other+"\t"+before.Dir+"\talready running\n") || !strings.HasSuffix(string(said), "\tnew\n") {
		t.Errorf("portal start printed %q, %v; want %s already running, then one new", said, err, other)
	}
}

// The words after -- reach the program as they were given, whatever shell they
// pass through.
func TestStartPassesItsCommandOnUntouchedAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	out := filepath.Join(t.TempDir(), "args")
	given := []string{"it's", "$HOME", "`id`", "a  b", "", "*", `back\slash`, "line\nbreak", "--label"}

	w.portal(t, append([]string{"start", "-p", t.TempDir(), "--", "/bin/sh", "-c", `printf '%s\0' "$@" > "$0.new"; mv "$0.new" "$0"`, out}, given...)...)

	w.awaitFile(t, out, "the command's arguments")
	got, err := os.ReadFile(out)
	if want := strings.Join(given, "\x00") + "\x00"; err != nil || string(got) != want {
		t.Errorf("the program was given %q, %v; want %q", got, err, want)
	}
}

// A session nobody opens takes a login's environment, not that of whoever ran
// Portal, which may be an agent with an editor that answers for its user. What
// a person opens keeps taking their shell's.
func TestASessionNobodyOpensTakesNoneOfItsCallersEnvironmentAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.env = append(w.env, "GIT_EDITOR=true", "COLORTERM=truecolor")

	// It starts the saver, as the first command after a restart does.
	name, _, _ := startedColumns(t, w.portal(t, "start", "-p", t.TempDir()))
	theirs := w.open(t)

	saver, err := proctable.ReadArgs(w.saverPID(t))
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(saver.Env, "GIT_EDITOR=true") || !slices.Contains(saver.Env, "COLORTERM=truecolor") {
		var names []string
		for _, kv := range saver.Env {
			name, _, _ := strings.Cut(kv, "=")
			names = append(names, name)
		}
		t.Errorf("the saver's environment holds %q, want a login's alone", names)
	}
	for session, want := range map[string]string{name: "editor-none truecolor", theirs: "editor-true truecolor"} {
		zmxtest.Attach(t, w.dir.Backend, session).Type(t, "echo \"editor-${GIT_EDITOR-none} $COLORTERM\"\r")
		awaitSessionHistory(t, w.dir.Backend, session, want, func(h string) bool { return strings.Contains(ansi.Strip(h), want) })
	}
}

// A command start runs has what the user's profile sets, as in a new terminal
// window, and nothing of its caller's. So does the login shell after it.
func TestStartedCommandHasTheUsersProfileAgainstZmx(t *testing.T) {
	for shell, profile := range map[string]string{"/bin/zsh": ".zprofile", "/bin/bash": ".bash_profile"} {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			w := newBootWorld(t)
			home := t.TempDir()
			w.env = append(w.env, "HOME="+home, "SHELL="+shell, "GIT_EDITOR=true")
			reads, saw := filepath.Join(home, "reads"), filepath.Join(home, "saw")
			if err := os.WriteFile(filepath.Join(home, profile), []byte("export FROM_PROFILE=yes\necho read >> '"+reads+"'\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			name, _, _ := startedColumns(t, w.portal(t, "start", "-p", t.TempDir(), "--",
				`echo "$FROM_PROFILE ${GIT_EDITOR-none}" > '`+saw+`.new'; mv '`+saw+`.new' '`+saw+`'`))

			w.awaitFile(t, saw, "the command's variables")
			if got, err := os.ReadFile(saw); err != nil || string(got) != "yes none\n" {
				t.Errorf("the command saw %q, %v; want the profile's variable and not the caller's", got, err)
			}
			zmxtest.Attach(t, w.dir.Backend, name).Type(t, "echo \"after-$FROM_PROFILE-${GIT_EDITOR-none}\"\r")
			awaitSessionHistory(t, w.dir.Backend, name, "the shell after it", func(h string) bool { return strings.Contains(ansi.Strip(h), "after-yes-none") })
			if got, err := os.ReadFile(reads); err != nil || strings.Count(string(got), "read") != 2 {
				t.Errorf("the profile was read as %q, %v; want once for the command and once for the login shell after it", got, err)
			}
		})
	}
}

// A resume command has the environment its session is made in, whoever brings
// it back, since its shell reads no profile. The login shell after it reads one,
// so in a session nobody opened it has nothing of the caller's.
func TestOnlyASessionAPersonOpensKeepsTheirEnvironmentPastItsResumeCommandAgainstZmx(t *testing.T) {
	const ask = "echo \"editor-${GIT_EDITOR-none}\"\r"
	typeInto := func(t *testing.T, w *bootWorld, name string) { zmxtest.Attach(t, w.dir.Backend, name).Type(t, ask) }
	for name, tc := range map[string]struct {
		mode  string
		bring func(t *testing.T, w *bootWorld, name string) (typeIn func())
		after string
	}{
		"by a bootstrap": {"eager", func(t *testing.T, w *bootWorld, name string) func() {
			w.portal(t, "list")
			return func() { typeInto(t, w, name) }
		}, "editor-none"},
		"by portal start": {"lazy", func(t *testing.T, w *bootWorld, name string) func() {
			w.portal(t, "start", "-s", name)
			return func() { typeInto(t, w, name) }
		}, "editor-none"},
		"by a person opening it": {"lazy", func(t *testing.T, w *bootWorld, name string) func() {
			p := w.terminal(t, "open", "-s", name)
			return func() { p.typeIn(t, ask) }
		}, "editor-true"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newBootWorld(t)
			w.env = append(w.env, "GIT_EDITOR=true")
			w.save(t, "work")
			saw := filepath.Join(t.TempDir(), "saw")
			w.hook(t, "work", `echo "${GIT_EDITOR-none}" > '`+saw+`.new'; mv '`+saw+`.new' '`+saw+`'`, tc.mode)

			typeIn := tc.bring(t, w, "work")

			w.awaitFile(t, saw, "the resume command's variable")
			if got, err := os.ReadFile(saw); err != nil || string(got) != "true\n" {
				t.Errorf("the resume command saw %q, %v; want the caller's", got, err)
			}
			typeIn()
			awaitSessionHistory(t, w.dir.Backend, "work", tc.after, func(h string) bool { return strings.Contains(ansi.Strip(h), tc.after) })
		})
	}
}

// Cut short while it waits for a program that never asks, start goes at once,
// and what it made runs on.
func TestStartCutShortLeavesWhatItMadeRunningAgainstZmx(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			w := newBootWorld(t)
			w.portal(t, "list")
			run := w.start(t, "start", "-p", t.TempDir(), "--", "exec sleep 600")
			var name string
			if !harnesstest.PollUntil(t, bootSettle, 10*time.Millisecond, func() bool {
				name, _, _ = strings.Cut(run.read(t, run.stdout), "\t")
				return name != ""
			}) {
				t.Fatalf("portal start printed nothing\n%s", run.read(t, run.stderr))
			}
			w.awaitHeld(t, name)

			cut := time.Now()
			if err := run.cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			out, _, _ := run.wait(t)

			if took := time.Since(cut); took >= startWait/2 {
				t.Errorf("it went %s after the signal, want at once", took)
			}
			if made, _, did := startedColumns(t, out); made != name || did != "new" {
				t.Errorf("it printed %q, want %s new", out, name)
			}
			w.assertRunning(t, name)
			w.assertNobodyHolds(t, name)
		})
	}
}

// An agent opened with its session asks its question once the terminal opening
// it is there to answer.
func TestOpenedAgentAsksOnceItsTerminalIsThereAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	a := w.standIn(t, "")
	a.tell(t, "support")

	p := w.terminal(t, "open", "-p", a.work, "-e", a.line)

	p.awaitRaw(t, asksTerminal)
	p.typeIn(t, "\x1b[?62;22c")
	a.conversation(t)
	if got := a.hear(t); got != toldItsReportsAreRead {
		t.Errorf("the agent was told %s, want %s", got, toldItsReportsAreRead)
	}
}
