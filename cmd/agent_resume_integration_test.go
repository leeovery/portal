//go:build integration

package cmd_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/hookowner"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/state"
)

// stored is the resume command hooks.json holds for the session named name.
func (w *bootWorld) stored(t *testing.T, name string) hooks.Registration {
	t.Helper()
	held, err := hooks.NewStore(w.hooksFile(t)).Load(hooks.ViaInternal)
	if err != nil {
		t.Fatal(err)
	}
	return held[name][hooks.EventOnResume.String()]
}

func (w *bootWorld) assertStored(t *testing.T, name, want string) {
	t.Helper()
	if got := w.stored(t, name).Command; got != want {
		t.Errorf("%s's resume command = %q, want %q\n--- portal.log ---\n%s", name, got, want, w.log())
	}
}

// awaitPolls gives the running saver the time of n of newBootWorld's polls, two
// ticks apart, for a test of what they must not do: nothing says a poll that
// did nothing has been.
func (w *bootWorld) awaitPolls(t *testing.T, n int) {
	t.Helper()
	time.Sleep(time.Duration(n+1) * 2 * time.Second)
}

// awaitCwd waits for the saver to record dir as where name works.
func (w *bootWorld) awaitCwd(t *testing.T, name, dir string) {
	t.Helper()
	var got string
	if !harnesstest.PollUntil(t, dropSettle, 50*time.Millisecond, func() bool {
		e, _ := w.entry(name)
		got = e.Cwd
		return got == dir
	}) {
		t.Fatalf("%s's recorded directory = %q, want %q\n--- portal.log ---\n%s", name, got, dir, w.log())
	}
}

func madeDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(realPath(t, t.TempDir()), name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// An agent's start hook keeps the command of the conversation it is in, and
// leaving the agent takes it away while its session runs on.
func TestAgentStartHookKeepsItsConversationAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	a := w.agent(t)

	first, dir := a.conversation(t)
	if dir != a.work {
		t.Fatalf("the agent started in %q, want %q", dir, a.work)
	}
	w.assertStored(t, a.session, a.resumes(first))

	if said := a.ask(t, "nest"); !strings.HasPrefix(said, "nest startup conv-") {
		t.Fatalf("the agent said %q, want another agent's start and end", said)
	}
	w.assertStored(t, a.session, a.resumes(first))
	if !strings.Contains(w.log(), "hooks: set-skipped op=set-skipped hook_key="+a.session+" ") {
		t.Errorf("portal.log says nothing of the nested agent's\n--- portal.log ---\n%s", w.log())
	}

	cleared := strings.Fields(a.ask(t, "clear"))[1]
	if cleared == first {
		t.Fatalf("a clear kept the conversation %s", first)
	}
	w.assertStored(t, a.session, a.resumes(cleared))

	w.awaitPolls(t, 3)
	w.assertStored(t, a.session, a.resumes(cleared))

	a.ask(t, "exit")
	if !harnesstest.PollUntil(t, dropSettle, 50*time.Millisecond, func() bool { return w.stored(t, a.session).Command == "" }) {
		t.Fatalf("%s's resume command outlived its agent\n--- portal.log ---\n%s", a.session, w.log())
	}
	w.assertRunning(t, a.session)
	if _, held := w.entry(a.session); !held {
		t.Errorf("%s's entry went with its agent, want it kept", a.session)
	}
}

// A command set by hand belongs to no program, so an agent that another started
// can't show it isn't the outer one's.
func TestAgentStartedByAnotherLeavesACommandSetByHandAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	a := w.agent(t)
	a.conversation(t)
	const byHand = "agent --resume by-hand"
	if err := hooks.NewStore(w.hooksFile(t)).Set(a.session, hooks.EventOnResume, hooks.Registration{Command: byHand}, hooks.ViaCLI); err != nil {
		t.Fatal(err)
	}

	a.ask(t, "nest")
	w.assertStored(t, a.session, byHand)
	if !strings.Contains(w.log(), hookowner.ErrUnproved.Error()) {
		t.Errorf("portal.log doesn't say why the nested agent's was not stored\n--- portal.log ---\n%s", w.log())
	}

	cleared := strings.Fields(a.ask(t, "clear"))[1]
	w.assertStored(t, a.session, a.resumes(cleared))
}

// The wrapper stays where it was started, and is what the terminal has in its
// foreground first.
func TestAgentUnderAWrapperIsFollowedToWhereItMovesAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	a := w.agentUnder(t, "/usr/bin/time")
	id, _ := a.conversation(t)
	w.assertStored(t, a.session, a.resumes(id))
	w.awaitCwd(t, a.session, a.work)

	moved := madeDir(t, "moved")
	a.ask(t, "move "+moved)

	w.awaitCwd(t, a.session, moved)
}

// An agent that moves tells nobody, and nothing is attached to its session.
// Asleep, or stopped by a restart, it comes back where it moved to, in its
// conversation.
func TestAgentComesBackWhereItMovedToAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	a := w.agent(t)
	id, _ := a.conversation(t)

	comesBackIn := func(t *testing.T, dir string) {
		t.Helper()
		w.assertStored(t, a.session, a.resumes(id))
		w.terminal(t, "open", a.session)
		if got, in := a.conversation(t); got != id || in != dir {
			t.Errorf("the agent came back in conversation %s in %q, want %s in %q", got, in, id, dir)
		}
		w.awaitNoFlags(t)
	}

	slept := madeDir(t, "slept")
	a.ask(t, "move "+slept)
	w.awaitCwd(t, a.session, slept)
	if err := w.snoozer(t, w.dir.Backend, func() {}).Snooze(t.Context(), a.session); err != nil {
		t.Fatalf("Snooze: %v", err)
	}
	comesBackIn(t, slept)

	restarted := madeDir(t, "restarted")
	a.ask(t, "move "+restarted)
	w.awaitCwd(t, a.session, restarted)
	w.endSaver(t)
	w.end(t, a.session)
	w.env = append(w.env, state.BootTimeEnv+"="+time.Now().Add(-12*time.Second).Format(time.RFC3339Nano))
	w.oweBootstrap(t)
	w.portal(t, "list")
	w.assertRunning(t)
	comesBackIn(t, restarted)
}

// A shutdown ends the agent first. Its session's shell runs on, in the
// directory the session was made in, with the saver polling, until the saver is
// told to flush and the sessions end.
func TestAgentEndedByAShutdownComesBackAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.keepEnded()
	w.portal(t, "list")
	a := w.agent(t)
	id, _ := a.conversation(t)
	moved := madeDir(t, "moved")
	a.ask(t, "move "+moved)
	w.awaitCwd(t, a.session, moved)
	ran := w.awaitSettled(t, a.session)

	a.ask(t, "exit")
	w.awaitPolls(t, 3)
	if got := strings.Split(strings.TrimSpace(w.portal(t, "list", "--long")), "    "); len(got) != 8 || got[4] != "shell" || got[7] != "-" {
		t.Errorf("portal list --long = %q, want a shell once the agent has gone", got)
	}
	w.endSaver(t)
	if e, _ := w.entry(a.session); e.Foreground.Settled != ran {
		t.Errorf("the session is said to have run %+v, want the agent, %+v", e.Foreground, ran)
	}
	w.end(t, a.session)

	w.assertStored(t, a.session, a.resumes(id))
	w.portal(t, "list")
	w.assertRunning(t)
	w.listBy(t, prefs.ModeByState)
	picker := w.terminal(t, "open")
	picker.awaitAfter(t, 0, "was running")
	picker.typeIn(t, "q")
	w.terminal(t, "open", a.session)
	if got, in := a.conversation(t); got != id || in != moved {
		t.Errorf("the agent came back in conversation %s in %q, want %s in %q", got, in, id, moved)
	}
}

// Agents that end at once, their sessions running on, were ended rather than
// left: each keeps its command however long the saver runs, and its owner says
// so for the next.
func TestAgentsEndedAtOnceKeepTheirCommandsAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	agents := map[string]*standIn{}
	for range 3 {
		a := w.agent(t)
		id, _ := a.conversation(t)
		agents[a.resumes(id)] = a
	}
	w.awaitPolls(t, 1)

	for _, a := range agents {
		a.ask(t, "exit")
	}
	for _, a := range agents {
		if !harnesstest.PollUntil(t, dropSettle, 50*time.Millisecond, func() bool {
			owner := w.stored(t, a.session).Owner
			return owner != nil && owner.Kept
		}) {
			t.Fatalf("%s's owner was never marked kept\n--- portal.log ---\n%s", a.session, w.log())
		}
	}
	w.awaitPolls(t, 4)
	for command, a := range agents {
		w.assertStored(t, a.session, command)
	}
}
