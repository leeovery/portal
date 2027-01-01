//go:build integration

package cmd_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/portaltest"
	"github.com/leeovery/portal/internal/programstatus"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/zmxtest"
)

// hearSettle bounds a wait on what an agent reported reaching the states file,
// which its writer keeps to a write a second.
const hearSettle = 15 * time.Second

// doing is what the session named name is judged to be doing now, as every
// reader judges it.
func (w *bootWorld) doing(t *testing.T, name string) agents.Doing {
	t.Helper()
	s, err := w.dir.Backend.Session(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	read, err := agents.In(w.dir.StateDir).Read()
	if err != nil {
		t.Fatal(err)
	}
	return read.Doing(name, s.Created, s.PID)
}

func (w *bootWorld) awaitDoing(t *testing.T, name string, want agents.Mark) {
	t.Helper()
	var got agents.Mark
	if !harnesstest.PollUntil(t, hearSettle, 20*time.Millisecond, func() bool {
		got = w.doing(t, name).Mark
		return got == want
	}) {
		held, _ := os.ReadFile(agents.Path(w.dir.StateDir))
		t.Fatalf("%s is %v, want %v\nagents.json: %s\n--- portal.log ---\n%s", name, got, want, held, w.log())
	}
}

// heardAgent is an agent whose session the daemon listens to by now: its reports
// before that are lost.
func (w *bootWorld) heardAgent(t *testing.T) *standIn {
	t.Helper()
	a := w.agent(t)
	a.conversation(t)
	w.awaitHeard(t, a)
	return a
}

// awaitHeard waits for the daemon to listen to the session a runs in, and leaves
// a idle.
func (w *bootWorld) awaitHeard(t *testing.T, a *standIn) {
	t.Helper()
	if !harnesstest.PollUntil(t, hearSettle, 100*time.Millisecond, func() bool {
		a.ask(t, "report state=idle")
		return w.doing(t, a.session).Mark == agents.Waiting
	}) {
		held, _ := os.ReadFile(agents.Path(w.dir.StateDir))
		t.Fatalf("the agent in %s was never heard\nagents.json: %s\n--- portal.log ---\n%s", a.session, held, w.log())
	}
}

// assertAsksToSnooze holds portal snooze to leaving name running, at work as it
// is.
func (w *bootWorld) assertAsksToSnooze(t *testing.T, name string) {
	t.Helper()
	if out, err := w.command("snooze", name).CombinedOutput(); err == nil || !strings.Contains(string(out), "its program is working") {
		t.Errorf("portal snooze = %v, %s; want it left, its program working", err, out)
	}
	w.assertRunning(t, name)
}

// staysDoing holds name to what it is doing for a few of the listener's looks,
// writes and retries.
func (w *bootWorld) staysDoing(t *testing.T, name string, want agents.Mark) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if got := w.doing(t, name).Mark; got != want {
			t.Fatalf("%s is %v, want it %v still", name, got, want)
		}
	}
}

func (w *bootWorld) assertNobodyHolds(t *testing.T, name string) {
	t.Helper()
	if held, err := backend.Held(t.Context(), w.dir.Backend, name); held || err != nil {
		t.Errorf("Held = %v, %v with only the daemon listening, want nobody there", held, err)
	}
	if n, err := w.dir.Backend.Attached(); n[name] != (backend.Terminals{}) || err != nil {
		t.Errorf("Attached = %v, %v with only the daemon listening, want no terminal", n, err)
	}
}

// What an agent reports is heard with nobody attached, and by a daemon made
// since, none of its words kept however much is logged.
func TestDaemonHearsWhatAnAgentIsDoingAgainstZmx(t *testing.T) {
	t.Setenv("PORTAL_LOG_LEVEL", "debug")
	w := newBootWorld(t)
	w.portal(t, "list")
	portaltest.AssertLogLevelResolved(t, state.PortalLog(w.dir.StateDir), w.saverPID(t), "debug")
	a := w.heardAgent(t)

	a.ask(t, "report state=working:message=U2VjcmV0")
	w.awaitDoing(t, a.session, agents.Working)
	w.assertNobodyHolds(t, a.session)
	a.ask(t, "report state=blocked:kind=permission:id=lint-run")
	w.awaitDoing(t, a.session, agents.Asking)
	asking := w.doing(t, a.session)

	w.endSaver(t)
	w.portal(t, "list")
	if now := w.doing(t, a.session); now != asking {
		t.Errorf("a daemon started since has it doing %+v, want what it was, %+v", now, asking)
	}
	w.staysDoing(t, a.session, agents.Asking)
	a.ask(t, "report state=working:id=lint-run")
	w.awaitDoing(t, a.session, agents.Working)
	a.ask(t, "report state=done")
	w.staysDoing(t, a.session, agents.Working)
	a.ask(t, "report state=clear:id=lint-run")
	w.awaitDoing(t, a.session, agents.Waiting)

	// Opened, done again with the terminal there, and left, it waits all along.
	waiting := w.doing(t, a.session)
	p := a.attach(t)
	if now := w.doing(t, a.session); now != waiting {
		t.Errorf("opened, it is %+v, want %+v as before", now, waiting)
	}
	a.ask(t, "report state=done:message=VHdpY2U=")
	var again agents.Doing
	if !harnesstest.PollUntil(t, hearSettle, 20*time.Millisecond, func() bool {
		again = w.doing(t, a.session)
		return again.Mark == agents.Waiting && again.Since.After(waiting.Since)
	}) {
		t.Fatalf("done again, it is %+v, want it waiting since later than %v", again, waiting.Since)
	}
	p.typeIn(t, altD)
	p.awaitAfter(t, 0, pickerMark)
	if now := w.doing(t, a.session); now != again {
		t.Errorf("left, it is %+v, want %+v as before", now, again)
	}

	a.ask(t, "report state=working")
	w.awaitDoing(t, a.session, agents.Working)
	a.ask(t, "crash")
	w.awaitDoing(t, a.session, agents.Shell)
	w.assertRunning(t, a.session)

	held, err := os.ReadFile(agents.Path(w.dir.StateDir))
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(agents.Path(w.dir.StateDir)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("agents.json is %v, %v; want it its owner's alone", info.Mode(), err)
	}
	for _, word := range []string{"U2VjcmV0", "Secret", "permission", "lint-run", "VHdpY2U"} {
		if bytes.Contains(held, []byte(word)) || strings.Contains(w.log(), word) {
			t.Errorf("%q, a word of the agent's, was kept", word)
		}
	}
}

// An agent may have the terminal with another program, which nothing tells it
// from: one its output is piped to, or a helper that a script runs beside it.
func TestAnAgentBesideAnotherProgramIsHeardAgainstZmx(t *testing.T) {
	for name, runs := range map[string]func(t *testing.T, a *standIn){
		"its output piped to one": func(t *testing.T, a *standIn) {
			a.open(t, "-e", a.line+" | /usr/bin/tee "+filepath.Join(t.TempDir(), "log"))
		},
		"a script's helper, which outlives it, though not for long": func(t *testing.T, a *standIn) {
			script := filepath.Join(t.TempDir(), "run")
			if err := os.WriteFile(script, []byte("/bin/sleep 60 &\n"+a.line+"\n:\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			a.open(t)
			// Typed at a prompt, so that the script is a job of its own.
			a.attach(t).typeIn(t, "/bin/sh "+script+"\r")
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newBootWorld(t)
			w.portal(t, "list")
			a := w.standIn(t, "")
			runs(t, a)
			a.conversation(t)
			w.awaitHeard(t, a)
			a.ask(t, "report state=working")
			w.awaitDoing(t, a.session, agents.Working)
			w.assertAsksToSnooze(t, a.session)
			a.ask(t, "report state=blocked:id=part")
			w.awaitDoing(t, a.session, agents.Asking)
			asking := w.doing(t, a.session)

			w.endSaver(t)
			w.portal(t, "list")
			w.staysDoing(t, a.session, agents.Asking)
			a.ask(t, "report state=working")
			w.staysDoing(t, a.session, agents.Asking)
			if now := w.doing(t, a.session); now != asking {
				t.Errorf("a daemon started since has it doing %+v, want what it was, %+v", now, asking)
			}

			a.ask(t, "crash")
			w.awaitDoing(t, a.session, agents.Shell)
			w.assertRunning(t, a.session)
			// Said to be working as it was killed, with the helper there still.
			if got := w.portal(t, "snooze", a.session); got != a.session+"\tsnoozed\n" {
				t.Errorf("portal snooze printed %q, want it snoozed, nothing there at work", got)
			}
		})
	}
}

// Suspended for another, an agent says nothing, and is what it was once it has
// the terminal again.
func TestAnAgentSuspendedForAnotherIsWhatItWasOnceBackAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	first, second := w.standIn(t, ""), w.standIn(t, "")
	first.open(t)
	second.session = first.session
	p := first.attach(t)
	p.typeIn(t, first.line+"\r")
	first.conversation(t)
	w.awaitHeard(t, first)
	first.ask(t, "report state=working")
	first.ask(t, "report state=blocked:id=part")
	w.awaitDoing(t, first.session, agents.Asking)
	asking := w.doing(t, first.session)

	p.typeIn(t, ctrlZ)
	p.typeIn(t, second.line+"\r")
	second.conversation(t)
	second.ask(t, "report state=clear")
	second.ask(t, "report state=idle")
	w.awaitDoing(t, first.session, agents.Waiting)
	w.assertAsksToSnooze(t, first.session)
	w.endSaver(t)
	w.portal(t, "list")
	w.staysDoing(t, first.session, agents.Waiting)
	// Its last word waits out the rest after the one before, so it has gone by
	// the time that is traced.
	second.ask(t, "report state=blocked")
	second.ask(t, "report state=clear")
	second.ask(t, "exit")
	w.staysDoing(t, first.session, agents.Asking)
	p.typeIn(t, "fg\r")

	w.awaitDoing(t, first.session, agents.Asking)
	if now := w.doing(t, first.session); now != asking {
		t.Errorf("back, having said nothing, it is doing %+v, want what it was, %+v", now, asking)
	}
	first.ask(t, "report state=clear:id=part")
	w.awaitDoing(t, first.session, agents.Working)
	w.assertAsksToSnooze(t, first.session)
}

// What an agent says from the background once another has reported may be
// nobody's, so a snooze asks whatever it said last.
func TestAnAgentInTheBackgroundMayBeAtWorkAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	first, second := w.standIn(t, ""), w.standIn(t, "")
	first.open(t)
	second.session = first.session
	p := first.attach(t)
	p.typeIn(t, first.line+"\r")
	first.conversation(t)
	w.awaitHeard(t, first)
	first.ask(t, "report state=idle")
	w.awaitDoing(t, first.session, agents.Waiting)

	p.typeIn(t, ctrlZ)
	p.typeIn(t, second.line+"\r")
	second.conversation(t)
	second.ask(t, "report state=blocked")
	w.awaitDoing(t, first.session, agents.Asking)
	second.ask(t, "exit")
	w.awaitDoing(t, first.session, agents.Waiting)
	p.typeIn(t, "bg\r")
	first.ask(t, "report state=working")
	// Long enough for it to be traced: it is nobody's, so nothing shows it.
	w.staysDoing(t, first.session, agents.Waiting)

	if out, err := w.command("snooze", first.session).CombinedOutput(); err == nil || !strings.Contains(string(out), "nothing says whether its program is working") {
		t.Errorf("portal snooze = %v, %s; want it left, since nothing can tell", err, out)
	}
	w.assertRunning(t, first.session)
}

// What an agent finished stands after it, though it went with part of it still
// asking.
func TestAnAgentKilledAsPartOfItAsksHadFinishedAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	a := w.heardAgent(t)
	a.ask(t, "report state=done")
	a.ask(t, "report state=blocked:id=helper")
	w.awaitDoing(t, a.session, agents.Asking)

	a.ask(t, "crash")
	w.awaitDoing(t, a.session, agents.Waiting)
	w.staysDoing(t, a.session, agents.Waiting)
}

// An agent stopped by an error with nobody there is news until its session is
// opened, though it has gone and the daemon has started again since.
func TestAnAgentsErrorOutlastsItUntilItsSessionIsOpenedAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	a := w.heardAgent(t)
	a.ask(t, "report state=error")
	w.awaitDoing(t, a.session, agents.Asking)
	erred := w.doing(t, a.session)

	a.ask(t, "crash")
	w.staysDoing(t, a.session, agents.Asking)
	w.endSaver(t)
	w.portal(t, "list")
	if now := w.doing(t, a.session); now != erred {
		t.Errorf("a daemon started since has it doing %+v, want what it was, %+v", now, erred)
	}

	a.attach(t)
	w.awaitDoing(t, a.session, agents.Shell)
	w.assertRunning(t, a.session)
}

// Every open is a take, which drops every client of the session, the daemon's
// connection among them.
func TestDaemonHearsOnThroughATakeAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	a := w.heardAgent(t)
	a.ask(t, "report state=working")
	w.awaitDoing(t, a.session, agents.Working)

	first := a.attach(t)
	mark := first.mark()
	opened := time.Now()
	second := w.terminal(t, "open", a.session)
	first.awaitTaken(t, mark, a.session, "")
	second.awaitClients(t, a.session, 1)
	t.Logf("the second terminal was attached %s after it was asked for", time.Since(opened).Round(time.Millisecond))

	a.ask(t, "report state=blocked:kind=question")
	w.awaitDoing(t, a.session, agents.Asking)
	first.awaitClients(t, a.session, 1)
	if log := w.log(); strings.Contains(log, "take failed") {
		t.Errorf("a take was held up by the daemon's own connection\n--- portal.log ---\n%s", log)
	}
}

// The daemon's connection is no terminal, so the command of a session being
// opened still waits for one.
func TestHydrateAwaitsATerminalWithTheSessionHeardAgainstZmx(t *testing.T) {
	w := newRestoreWorld(t, buildPortalBinary(t))
	w.register(t, map[string]any{restoredSession: map[string]string{hooks.EventOnResume.String(): "touch " + hookMark}})
	w.restore(t, restoredSession, nil, "--await-terminal")
	l, err := w.b.Listen(t.Context(), restoredSession)
	if err != nil {
		t.Fatal(err)
	}
	over := make(chan struct{})
	var ended error
	go func() {
		defer close(over)
		ended = l.Hear(func(programstatus.Report) {})
	}()
	t.Cleanup(func() {
		_ = l.Close()
		<-over
	})
	w.awaitHydrated(t, restoredSession)

	time.Sleep(2 * time.Second)
	if w.hookRan() {
		t.Fatal("the resume command ran with the session only listened to, want it waiting for a terminal")
	}
	select {
	case <-over:
		t.Fatalf("the listening ended with %v, so the test proves nothing", ended)
	default:
	}

	attached := time.Now()
	zmxtest.Attach(t, w.b, restoredSession)
	if !harnesstest.PollUntil(t, attachSettle, 20*time.Millisecond, w.hookRan) {
		t.Fatal("the resume command never ran once a terminal held the session")
	}
	t.Logf("the resume command ran %s after a terminal came", time.Since(attached).Round(time.Millisecond))
}

// An agent printing and reporting without end is heard to its last word, and
// takes neither the daemon from its saving nor the disk more than a write a
// second.
func TestDaemonHearsAnAgentPrintingWithoutEndAgainstZmx(t *testing.T) {
	const lasts = 6 * time.Second
	w := newBootWorld(t)
	w.portal(t, "list")
	a, quiet := w.heardAgent(t), w.heardAgent(t)
	moved := madeDir(t, "moved")

	writes, stopCounting := countWrites(t, agents.Path(w.dir.StateDir))
	began := time.Now()
	a.tell(t, "flood "+lasts.String())
	quiet.ask(t, "report state=blocked")
	w.awaitDoing(t, quiet.session, agents.Asking)
	quiet.ask(t, "move "+moved)
	w.awaitCwd(t, quiet.session, moved)
	if took := time.Since(began); took >= lasts {
		t.Errorf("the quiet session was heard and saved only after %s, once the flood was over", took)
	}
	a.hear(t)
	over := time.Now()
	w.awaitDoing(t, a.session, agents.Asking)
	if late := time.Since(over); late > 5*time.Second {
		t.Errorf("the last report was heard %s after it was printed, want the listener keeping up", late)
	}
	stopCounting()
	if most := int(time.Since(began)/time.Second) + 2; writes() > most {
		t.Errorf("agents.json was written %d times in %s, want no more than about once a second", writes(), time.Since(began))
	}

	pid := w.saverPID(t)
	ended := time.Now()
	if err := zmxtest.Signal(w.dir.Backend, pid, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	w.awaitSaverExit(t, pid)
	t.Logf("the daemon flushed and ended in %s", time.Since(ended).Round(time.Millisecond))
}

// countWrites counts the files that come to be at path, one to a write, until
// stop is called.
func countWrites(t *testing.T, path string) (count func() int, stop func()) {
	t.Helper()
	stopped, done := make(chan struct{}), make(chan struct{})
	n := 0
	go func() {
		defer close(done)
		var last os.FileInfo
		for {
			select {
			case <-stopped:
				return
			case <-time.After(10 * time.Millisecond):
			}
			if info, err := os.Stat(path); err == nil && (last == nil || !os.SameFile(last, info)) {
				n, last = n+1, info
			}
		}
	}()
	stop = func() {
		select {
		case <-stopped:
		default:
			close(stopped)
		}
		<-done
	}
	t.Cleanup(stop)
	return func() int { return n }, stop
}

// Portal answers that an agent's reports are read, ahead of the terminal's own
// answers; with no terminal there zmx answers as it did, though the session is
// listened to.
func TestAnAgentIsToldItsReportsAreReadAgainstZmx(t *testing.T) {
	const terminalIs = "\x1b[?62;22c"
	w := newBootWorld(t)
	w.portal(t, "list")
	a := w.heardAgent(t)
	a.ask(t, "report state=working")
	w.awaitDoing(t, a.session, agents.Working)

	if got := a.ask(t, "support"); strings.Contains(got, "7501") || !strings.Contains(got, `\x1b[?`) {
		t.Errorf("with no terminal the agent was told %s, want only zmx's own answer", got)
	}

	p := a.attach(t)
	a.tell(t, "support")
	p.awaitRaw(t, asksTerminal)
	p.typeIn(t, terminalIs)
	const want = `support "\x1b]7501;?:states=idle,working,done,blocked,error:kinds=permission,question,auth\x1b\\\x1b[?62;22c"`
	if got := a.hear(t); got != want {
		t.Errorf("the agent was told %s, want %s", got, want)
	}
	if p.shows(asksSupport) {
		t.Error("the terminal was asked too, and may answer as well")
	}
	a.ask(t, "report state=blocked")
	p.awaitRaw(t, "\x1b]7501;state=blocked\x1b\\")
}

// shows reports whether the terminal has been written want, its escapes and
// all.
func (p *portalTerm) shows(want string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return bytes.Contains(p.out.Bytes(), []byte(want))
}

func (p *portalTerm) awaitRaw(t *testing.T, want string) {
	t.Helper()
	if !harnesstest.PollUntil(t, attachSettle, 5*time.Millisecond, func() bool { return p.shows(want) }) {
		t.Fatalf("the terminal was never written %q", want)
	}
}

// A session's record goes with its entry.
func TestWhatASessionWasDoingGoesWithItAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	a := w.heardAgent(t)
	p := a.attach(t)
	p.typeIn(t, altD)
	// The detach is a look too, recorded by the time the picker shows.
	p.awaitAfter(t, 0, pickerMark)
	a.ask(t, "report state=error")
	w.awaitDoing(t, a.session, agents.Asking)
	looked := func() bool {
		at, err := state.LookedAt(w.dir.StateDir, a.session)
		return err == nil && !at.IsZero()
	}
	if !looked() {
		t.Fatal("the look at it isn't recorded, so the test proves nothing")
	}

	w.portal(t, "kill", a.session)

	if !harnesstest.PollUntil(t, hearSettle, 50*time.Millisecond, func() bool {
		held, err := agents.Load(w.dir.StateDir)
		return err == nil && len(held) == 0 && !looked()
	}) {
		held, _ := os.ReadFile(agents.Path(w.dir.StateDir))
		t.Errorf("agents.json = %s once the session was killed, want its record gone, and its look", held)
	}
}
