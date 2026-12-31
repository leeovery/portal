//go:build integration

package cmd_test

import (
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/state"
)

// asleepAgent is an agent whose session has been snoozed as it waited for a reply, and
// that asks, as it is started again, whether its reports are read.
func (w *bootWorld) asleepAgent(t *testing.T) (a *standIn, conversation string) {
	t.Helper()
	w.portal(t, "list")
	a = w.agent(t)
	id, _ := a.conversation(t)
	w.awaitHeard(t, a)
	a.ask(t, "report state=working")
	w.awaitDoing(t, a.session, agents.Working)
	a.ask(t, "report state=done")
	w.awaitDoing(t, a.session, agents.Waiting)
	if got := w.portal(t, "snooze", a.session); got != a.session+"\tsnoozed\n" {
		t.Fatalf("portal snooze printed %q, want %s snoozed", got, a.session)
	}
	w.assertGone(t, a.session)
	a.tell(t, "support")
	return a, id
}

// assertWoken holds the agent to being back in its conversation, told that its reports are
// read, and heard.
func (a *standIn) assertWoken(t *testing.T, conversation string) {
	t.Helper()
	if got, in := a.conversation(t); got != conversation || in != a.work {
		t.Errorf("the agent came back in conversation %s in %q, want %s in %q", got, in, conversation, a.work)
	}
	if got := a.hear(t); got != toldItsReportsAreRead {
		t.Errorf("the agent was told %s, want %s", got, toldItsReportsAreRead)
	}
	a.w.awaitHeard(t, a)
	a.ask(t, "report state=working")
	a.w.awaitDoing(t, a.session, agents.Working)
}

// An agent asks once, as it starts, whether its reports are read. Woken from the list,
// with nobody in its session, it is told they are, and nothing shows a terminal there
// meanwhile.
func TestAgentWokenFromTheListIsHeardAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	a, conversation := w.asleepAgent(t)
	p := w.terminal(t, "open")
	p.awaitAfter(t, 0, zWakes)

	at := p.mark()
	p.typeIn(t, "z")
	w.awaitHeld(t, a.session)
	if out := w.portal(t, "list", "--long"); !strings.Contains(out, "    detached    ") {
		t.Errorf("portal list --long printed %q, want nobody in it", out)
	}

	a.assertWoken(t, conversation)
	if !harnesstest.PollUntil(t, startWait/2, 20*time.Millisecond, func() bool {
		n, err := w.dir.Backend.Attached()
		return err == nil && len(n) == 0
	}) {
		t.Error("the unseen terminal stayed though the agent had asked")
	}
	p.awaitAfter(t, at, "working")
	if shown := p.shownSince(at); strings.Contains(shown, "●") {
		t.Errorf("the picker showed a terminal on it:\n%s", shown)
	}
	w.awaitNoFlags(t)

	// The picker is on it still.
	p.typeIn(t, "\r")
	p.awaitClients(t, a.session, 1)
}

// What tells an agent that it is heard goes on once the picker has closed, though it was
// an open left since that brought it back.
func TestAgentWokenAsThePickerClosesIsHeardAgainstZmx(t *testing.T) {
	for how, closes := range map[string]func(t *testing.T, w *bootWorld, p *portalTerm){
		"quit straight after":        func(t *testing.T, _ *bootWorld, p *portalTerm) { p.typeIn(t, "zq") },
		"quit on its open":           func(t *testing.T, _ *bootWorld, p *portalTerm) { p.typeIn(t, "\rq") },
		"woken as it opened":         func(t *testing.T, _ *bootWorld, p *portalTerm) { p.typeIn(t, "\rzq") },
		"its window closed on the z": func(t *testing.T, _ *bootWorld, p *portalTerm) { p.closeWindow(t, "z") },
		"its window closed on enter": func(t *testing.T, w *bootWorld, p *portalTerm) {
			release, err := state.AcquireBootstrapLock(t.Context(), w.dir.StateDir, attachSettle)
			if err != nil {
				t.Fatal(err)
			}
			defer release() // The open begins only once the picker has gone.
			p.closeWindow(t, "\r")
			time.Sleep(500 * time.Millisecond)
		},
	} {
		t.Run(how, func(t *testing.T) {
			w := newBootWorld(t)
			a, conversation := w.asleepAgent(t)
			p := w.terminal(t, "open")
			p.awaitAfter(t, 0, zWakes)

			closes(t, w, p)

			if code := p.exitCode(t); code != 0 {
				t.Errorf("Portal exited %d, want 0", code)
			}
			a.assertWoken(t, conversation)
			w.assertNobodyHolds(t, a.session)
		})
	}
}
