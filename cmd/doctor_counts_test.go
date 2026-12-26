package cmd

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/hookstest"
	"github.com/leeovery/portal/internal/state"
)

const (
	statesCheck   = "reported states"
	commandsCheck = "resume commands"
)

// reportingDoctorDeps is a healthy doctor over api, whose program says it is
// working, web, which has said nothing, old, whose program has gone since it
// spoke, and Portal's own saver.
func reportingDoctorDeps(t *testing.T) *DoctorDeps {
	t.Helper()
	dir := t.TempDir()
	program := thisProcess(t)
	gone := program
	gone.PID = 1 << 30
	stageAgents(t, dir, agents.Records{
		"api":           {Created: joinCreated, PID: 1, Mark: agents.Working, Since: joinCreated, Program: program},
		"old":           {Created: joinCreated, PID: 3, Mark: agents.Working, Since: joinCreated, Program: gone},
		"_portal-saver": {Created: joinCreated, PID: 4, Mark: agents.Working, Since: joinCreated, Program: program},
		"ended":         {Created: joinCreated, PID: 5, Mark: agents.Working, Since: joinCreated, Program: program},
	})
	var sessions []backend.Session
	for i, name := range []string{"api", "web", "old", "_portal-saver"} {
		sessions = append(sessions, backend.Session{Name: name, Created: joinCreated, PID: i + 1})
	}
	b := backendtest.New(sessions...)
	return withHealthyRuntime(t, &DoctorDeps{StateDir: dir, ListSessions: b.List, Names: b})
}

func TestDoctorCountsReportedStates(t *testing.T) {
	t.Run("it counts the user's running sessions that say what they are doing", func(t *testing.T) {
		assertCheck(t, findCheck(t, diagnose(t, reportingDoctorDeps(t)), statesCheck), checkInfo, "1 of 3 running sessions")
	})

	for _, tc := range []struct {
		name   string
		change func(t *testing.T, deps *DoctorDeps)
		why    string
	}{
		{"the sessions can't be listed", func(_ *testing.T, deps *DoctorDeps) {
			deps.ListSessions = func(context.Context) ([]backend.Session, error) { return nil, errors.New("list: refused") }
		}, listStandDownPhrase},
		{"agents.json can't be read", func(t *testing.T, deps *DoctorDeps) {
			if err := os.WriteFile(agents.Path(deps.StateDir), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, statesStandDownPhrase},
		{"the state is another zmx dir's", func(t *testing.T, deps *DoctorDeps) {
			if err := state.RecordZmxDir(deps.StateDir, zmx.CanonicalDir(t.TempDir())); err != nil {
				t.Fatal(err)
			}
		}, otherStateStandDownPhrase},
	} {
		t.Run("it is not evaluable when "+tc.name, func(t *testing.T) {
			deps := reportingDoctorDeps(t)
			tc.change(t, deps)
			assertCheck(t, findCheck(t, diagnose(t, deps), statesCheck), checkNotEvaluable, tc.why)
		})
	}

	t.Run("nor with no state dir", func(t *testing.T) {
		assertCheck(t, checkReportedStates("", errors.New("no home"), nil, nil, true), checkNotEvaluable, stateDirStandDownPhrase)
	})
}

func TestDoctorCountsResumeCommands(t *testing.T) {
	count := func(t *testing.T, seed string) checkResult {
		t.Helper()
		store, _ := hookstest.StageStore(t, hookstest.Staging{Seed: seed})
		return findCheck(t, diagnose(t, withHealthyRuntime(t, &DoctorDeps{StateDir: t.TempDir(), HookStore: store})), commandsCheck)
	}

	t.Run("it counts each one stored, however it's written, and nothing else", func(t *testing.T) {
		assertCheck(t, count(t, `{"a":{"on-resume":"npm start"},"b":{"on-resume":{"command":"vim","resume":"eager"}},"c":{"on-exit":"true"}}`), checkInfo, "2 stored")
	})

	t.Run("a file it can't judge is the stale hooks check's to fail", func(t *testing.T) {
		assertCheck(t, count(t, `{`), checkNotEvaluable, hooksFileStandDownPhrase)
	})
}

// Neither count judges, so neither changes the exit code, nor what it counts.
func TestDoctorCountsNeverFail(t *testing.T) {
	deps := reportingDoctorDeps(t)
	path := hookstest.HooksPath(t, t.TempDir())
	deps.HookStore = hooks.NewStore(path)
	before := readFileBytes(t, agents.Path(deps.StateDir))

	out, _, err := runDoctorWith(t, deps)

	if err != nil || !strings.Contains(out.String(), "\n    reported states: 1 of 3 running sessions\n    resume commands: 0 stored\n") {
		t.Errorf("doctor = %v, report:\n%s\nwant a clean exit with both counts", err, out)
	}
	if after := readFileBytes(t, agents.Path(deps.StateDir)); string(after) != string(before) {
		t.Error("agents.json was changed by the diagnosis")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("hooks.json was made (stat err = %v)", err)
	}
}
