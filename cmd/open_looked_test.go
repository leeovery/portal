package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/programstatus"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/state"
)

// before is long enough ago to tell a look made since from one staged.
var before = time.Now().Add(-time.Hour).Truncate(time.Second)

// lookedBefore stages the sessions as last looked at then, so a look at one
// shows.
func lookedBefore(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := state.Look(dir, name); err != nil {
			t.Fatal(err)
		}
		unlook(t, dir, name)
	}
}

// unlook takes back every look at name since before.
func unlook(t *testing.T, dir, name string) {
	t.Helper()
	path, err := state.SessionFlag("looked").Path(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, before, before); err != nil {
		t.Fatal(err)
	}
}

// lookedSince reports whether name has been looked at since before.
func lookedSince(t *testing.T, dir, name string) bool {
	t.Helper()
	at, err := state.LookedAt(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	return at.After(before)
}

func TestAnAttachIsALookAtItsSession(t *testing.T) {
	const name = "api-x7Kd9a"

	t.Run("as it begins, and again as it ends", func(t *testing.T) {
		_, rec := stageAttach(t, name)
		dir := isolateStateDir(t)
		lookedBefore(t, dir, name)
		var opened bool
		rec.answer(runResult{ended: func() {
			opened = lookedSince(t, dir, name)
			unlook(t, dir, name)
		}, out: runner.Outcome{Action: attachkeys.DetachToShell}})

		if err := openSession(contextCommand(), name); err != nil {
			t.Fatal(err)
		}

		if !opened {
			t.Error("opening it was no look")
		}
		if !lookedSince(t, dir, name) {
			t.Error("leaving it was no look")
		}
	})

	t.Run("not once zmx may have moved the terminal on to another", func(t *testing.T) {
		_, rec := stageAttach(t, name)
		dir := isolateStateDir(t)
		lookedBefore(t, dir, name)
		rec.answer(runResult{ended: func() { unlook(t, dir, name) }, out: runner.Outcome{Action: attachkeys.DetachToShell, Unsure: true}})

		if err := openSession(contextCommand(), name); err != nil {
			t.Fatal(err)
		}

		if lookedSince(t, dir, name) {
			t.Error("leaving was a look at a session the terminal may have left before")
		}
	})

	t.Run("not one that never began", func(t *testing.T) {
		_, rec := stageAttach(t, name)
		dir := isolateStateDir(t)
		lookedBefore(t, dir, name)
		rec.answer(runResult{err: errors.New("no pseudo-terminal")})

		if err := openSession(contextCommand(), name); err == nil {
			t.Fatal("openSession = nil, want the attach's failure")
		}

		if lookedSince(t, dir, name) {
			t.Error("an attach that failed was a look")
		}
	})

	t.Run("nor any of Portal's own", func(t *testing.T) {
		dir := isolateStateDir(t)
		look("_portal-saver")

		if at, err := state.LookedAt(dir, "_portal-saver"); err != nil || !at.IsZero() {
			t.Errorf("LookedAt = %v, %v; want none", at, err)
		}
	})

	t.Run("one that can't be recorded is logged, and the session opens all the same", func(t *testing.T) {
		sink := logtest.Install(t)
		_, rec := stageAttach(t, name)
		dir := isolateStateDir(t)
		if err := os.WriteFile(filepath.Join(dir, "looked"), nil, 0o600); err != nil {
			t.Fatal(err)
		}

		if err := openSession(contextCommand(), name); err != nil {
			t.Fatal(err)
		}

		rec.onlyRun(t)
		if got := len(sink.Records().Matching("attach", "look unrecorded")); got != 2 {
			t.Errorf("logged %d looks unrecorded, want the opening's and the leaving's", got)
		}
	})
}

func TestAnExecIsALookAtTheSessionItOpensAndTheOneItLeaves(t *testing.T) {
	t.Run("a terminal the runner can't attach", func(t *testing.T) {
		_, rec := stageAttach(t, "api-x7Kd9a")
		dir := isolateStateDir(t)
		lookedBefore(t, dir, "api-x7Kd9a")
		rec.answer(runResult{err: runner.ErrNoTerminal})

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatal(err)
		}

		if !lookedSince(t, dir, "api-x7Kd9a") {
			t.Error("opening it was no look")
		}
	})

	t.Run("a switch from inside a session", func(t *testing.T) {
		fake, rec := stageAttach(t, "api-x7Kd9a", "blog-c3d4", "docs-e5f6")
		dir := isolateStateDir(t)
		lookedBefore(t, dir, "api-x7Kd9a", "blog-c3d4", "docs-e5f6")
		fake.SetCurrent("blog-c3d4")

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatal(err)
		}

		rec.onlyExec(t)
		if !lookedSince(t, dir, "api-x7Kd9a") || !lookedSince(t, dir, "blog-c3d4") {
			t.Error("the switch was no look at the session it opened, or at the one it left")
		}
		if lookedSince(t, dir, "docs-e5f6") {
			t.Error("a session nobody opened was looked at")
		}
	})
}

// An agent that has ended its turn waits whether or not its session is opened and
// left, while it is there. Gone, it waits for that alone. That a preview is
// neither is soleCallers', since only an attach can look.
func TestAWaitingAgentOnceItsSessionIsOpenedAndLeft(t *testing.T) {
	const name = "api-x7Kd9a"
	waiting := agents.Doing{Mark: agents.Waiting, Since: before}
	for title, tt := range map[string]struct {
		program func(t *testing.T) backend.Process
		want    agents.Doing
	}{
		"there still, it waits since its turn ended": {thisProcess, waiting},
		"gone, it is a shell":                        {endedProgram, agents.Doing{}},
	} {
		t.Run(title, func(t *testing.T) {
			fake, _ := stageAttach(t)
			fake.Add(backend.Session{Name: name, Created: joinCreated, PID: 4242})
			dir := isolateStateDir(t)
			stageAgents(t, dir, agents.Records{name: heardRecord(programstatus.Done, before, tt.program(t))})
			assertDoing := func(when string, want agents.Doing) {
				t.Helper()
				read, err := agents.In(dir).Read()
				if err != nil {
					t.Fatal(err)
				}
				if got := read.Doing(name, joinCreated, 4242); got.Mark != want.Mark || !got.Since.Equal(want.Since) {
					t.Errorf("%s, it is %v since %v, want %v since %v", when, got.Mark, got.Since, want.Mark, want.Since)
				}
			}

			assertDoing("unopened", waiting)
			if err := openSession(contextCommand(), name); err != nil {
				t.Fatal(err)
			}
			if !lookedSince(t, dir, name) {
				t.Fatal("opened and left, it was never looked at")
			}
			assertDoing("opened and left", tt.want)
		})
	}
}
