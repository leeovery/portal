//go:build integration

package cmd_test

import (
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/agents"
)

// portal snooze ends only what it is given, leaves an agent at work, and what
// it puts to sleep comes back as it was.
func TestSnoozeCommandAgainstZmx(t *testing.T) {
	w, name, workDir, mark := workingWorld(t)
	other := w.open(t)
	a := w.heardAgent(t)
	a.ask(t, "report state=working")
	w.awaitDoing(t, a.session, agents.Working)

	out, err := w.command("snooze", "night shift", a.session).CombinedOutput()

	if err == nil || !strings.HasPrefix(string(out), name+"\tsnoozed\n") || !strings.Contains(string(out), a.session+" was left running: its program is working") {
		t.Errorf("portal snooze = %v\n%s\nwant %s snoozed, and the agent at work left and said to be", err, out, name)
	}
	w.assertAsleep(t, name, workDir)
	w.assertRunning(t, other, a.session)
	w.staysDoing(t, a.session, agents.Working)

	if got := w.portal(t, "snooze", "--force", a.session); got != a.session+"\tsnoozed\n" {
		t.Errorf("portal snooze --force printed %q, want the agent's session snoozed", got)
	}
	w.assertRunning(t, other)
	if got := w.portal(t, "snooze", name); got != name+"\talready asleep\n" {
		t.Errorf("portal snooze of one asleep printed %q, want it said to be", got)
	}
	w.assertOpensAsItWas(t, name, workDir)
	w.awaitFile(t, mark, name+"'s resume command")
}

// Snoozed from inside, the session's end takes the snooze's own terminal with it, and
// it is recorded asleep all the same. The Portal attached to it says so.
func TestSnoozeCommandFromInsideItsSessionAgainstZmx(t *testing.T) {
	w, name, workDir, _ := workingWorld(t)
	p := w.terminal(t, "open", name)
	p.awaitClients(t, name, 1)
	p.awaitAfter(t, 0, keptLine)

	mark := p.mark()
	p.typeIn(t, w.binary+" snooze \"$ZMX_SESSION\"\r")

	p.awaitAfter(t, mark, "⏾ Snoozed")
	w.assertAsleep(t, name, workDir)
	if log := w.log(); strings.Contains(log, "snooze failed") {
		t.Errorf("the snooze failed as its own session ended\n--- portal.log ---\n%s", log)
	}
}
