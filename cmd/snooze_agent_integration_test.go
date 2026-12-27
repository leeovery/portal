//go:build integration

package cmd_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/harnesstest"
)

const ctrlZ = "\x1a"

// attach opens the agent's session on a terminal, and waits for it to connect.
func (a *standIn) attach(t *testing.T) *portalTerm {
	t.Helper()
	p := a.w.terminal(t, "open", a.session)
	p.awaitClients(t, a.session, 1)
	return p
}

// snoozeFrom has p, attached to the agent's session, snooze it, answering yes to
// the question it asks, "" for one it asks nothing of, and waits for the picker's
// keys to act on it.
func (a *standIn) snoozeFrom(t *testing.T, p *portalTerm, asks string) {
	t.Helper()
	at := p.mark()
	p.typeIn(t, altZ)
	if asks != "" {
		p.answer(t, at, asks)
	}
	p.awaitAfter(t, at, "Snoozed "+a.session+". Open it to bring it back.")
	a.w.assertGone(t, a.session)
	if e, held := a.w.entry(a.session); !held || !e.Snoozed() {
		t.Fatalf("entry for %s = %+v, %v; want it snoozed\n--- portal.log ---\n%s", a.session, e, held, a.w.log())
	}
	time.Sleep(pickerRest)
}

// answer has p say yes to the snooze prompt, once that asks since at and has stood
// long enough to take a key.
func (p *portalTerm) answer(t *testing.T, at int, asks string) {
	t.Helper()
	p.awaitAfter(t, at, asks)
	time.Sleep(time.Second)
	p.typeIn(t, "y")
}

// cd has the shell p is attached to work in dir.
func (p *portalTerm) cd(t *testing.T, dir string) {
	t.Helper()
	at := p.mark()
	p.typeIn(t, "cd "+dir+" && printf 'now %s.\\n' \"$PWD\"\r")
	p.awaitAfter(t, at, "now "+dir+".")
}

// An agent goes with its snoozed session and comes back as it is opened, in its
// conversation. Its start hook has the session's command its own again, so
// leaving it still takes the command away.
func TestSnoozedAgentComesBackAndRegistersItselfAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	a := w.agent(t)
	id, _ := a.conversation(t)
	before := w.stored(t, a.session)
	if before.Command != a.resumes(id) || before.Owner == nil {
		t.Fatalf("stored = %+v, want %q with its owner", before, a.resumes(id))
	}

	p := a.attach(t)
	a.snoozeFrom(t, p, "is running. Snoozing ends it.")
	w.awaitPolls(t, 3)
	if asleep := w.stored(t, a.session); asleep.Command != before.Command || asleep.Owner == nil || !asleep.Owner.Nearest.Same(before.Owner.Nearest) {
		t.Errorf("stored = %+v while it sleeps, want it as it was, %+v", asleep, before)
	}

	p.typeIn(t, "\r")

	if got, in := a.conversation(t); got != id || in != a.work {
		t.Errorf("the agent came back in conversation %s in %q, want %s in %q", got, in, id, a.work)
	}
	back := w.stored(t, a.session)
	if back.Command != before.Command || back.Owner == nil || back.Owner.Nearest.Same(before.Owner.Nearest) {
		t.Fatalf("stored = %+v once back, want the same command, the agent brought back its owner", back)
	}
	w.awaitNoFlags(t)
	w.awaitPolls(t, 1)
	w.assertStored(t, a.session, before.Command)

	a.ask(t, "exit")
	if !harnesstest.PollUntil(t, dropSettle, 50*time.Millisecond, func() bool { return w.stored(t, a.session).Command == "" }) {
		t.Errorf("%s's resume command outlived the agent brought back\n--- portal.log ---\n%s", a.session, w.log())
	}
	w.assertRunning(t, a.session)
}

// Its command stands for 2 minutes once an agent is left, holding the saver to
// the directory the agent was in. A snooze meanwhile knows it was left.
func TestSnoozeOnceAnAgentIsLeftComesBackAsAShellAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.keepEnded()
	w.portal(t, "list")
	a := w.agent(t)
	a.conversation(t)
	moved, now := madeDir(t, "moved"), madeDir(t, "now")
	a.ask(t, "move "+moved)
	w.awaitCwd(t, a.session, moved)

	p := a.attach(t)
	a.ask(t, "exit")
	p.cd(t, now)
	w.awaitPolls(t, 2)
	if e, _ := w.entry(a.session); e.Cwd != moved || w.stored(t, a.session).Command == "" {
		t.Fatalf("recorded in %q, resume command %q; want both the agent's until the snooze", e.Cwd, w.stored(t, a.session).Command)
	}

	a.snoozeFrom(t, p, "")
	w.assertStored(t, a.session, "")

	at := p.mark()
	p.typeIn(t, "\r")
	p.awaitClients(t, a.session, 1)
	w.awaitNoFlags(t)
	p.typeIn(t, "printf 'back in %s.\\n' \"$PWD\"\r")
	p.awaitAfter(t, at, "back in "+now+".")
	if said, err := os.ReadFile(filepath.Join(a.dir, standInSaid)); err != nil || strings.Count(string(said), "startup ") != 1 {
		t.Errorf("the agent said %q, %v; want it never started again", said, err)
	}
}

// Suspended, an agent is running still, whatever its shell does meanwhile.
func TestSnoozeOfASuspendedAgentComesBackWhereItWorkedAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	a := w.standIn(t, "")
	a.open(t)
	p := a.attach(t)
	p.typeIn(t, a.line+"\r")
	id, _ := a.conversation(t)
	// Until it is recorded elsewhere, its session may be so new that it is
	// where it was started, whatever the agent does.
	first, moved := madeDir(t, "first"), madeDir(t, "moved")
	a.ask(t, "move "+first)
	w.awaitCwd(t, a.session, first)
	a.ask(t, "move "+moved)

	p.typeIn(t, ctrlZ)
	p.cd(t, madeDir(t, "meanwhile"))
	a.snoozeFrom(t, p, "is suspended. Snoozing ends it.")
	w.assertStored(t, a.session, a.resumes(id))

	p.typeIn(t, "\r")

	if got, in := a.conversation(t); got != id || in != moved {
		t.Errorf("the agent came back in conversation %s in %q, want %s in %q", got, in, id, moved)
	}
	w.awaitNoFlags(t)
}
