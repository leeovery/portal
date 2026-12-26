package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

const asleepCheck = "asleep sessions"

// asleepDoctorDeps is a healthy doctor over a state directory saving entries,
// the backend holding live.
func asleepDoctorDeps(t *testing.T, live []string, entries ...sessionindex.Entry) *DoctorDeps {
	t.Helper()
	dir := t.TempDir()
	saveIndex(t, dir, entries...)
	sessions := make([]backend.Session, 0, len(live))
	for _, name := range live {
		sessions = append(sessions, backend.Session{Name: name})
	}
	b := backendtest.New(sessions...)
	return withHealthyRuntime(t, &DoctorDeps{StateDir: dir, ListSessions: b.List, Names: b})
}

// countedPresence counts the asks whether the saver runs.
type countedPresence struct {
	*saverAnswers
	asked int
}

func (c *countedPresence) Present(ctx context.Context) (bool, error) {
	c.asked++
	return c.saverAnswers.Present(ctx)
}

func TestDoctorCountsAsleepSessions(t *testing.T) {
	t.Run("it counts each saved session that isn't running and would come back", func(t *testing.T) {
		deps := asleepDoctorDeps(t, []string{"api"},
			sessionindex.Entry{Name: "notes", CreatedAt: savedBeforeBoot},
			sessionindex.Entry{Name: "api", CreatedAt: savedBeforeBoot},
			sessionindex.Entry{Name: "ended", CreatedAt: testBoot.Add(time.Hour)},
			sessionindex.Entry{Name: "work"},
		)

		got := findCheck(t, diagnose(t, deps), asleepCheck)

		assertCheck(t, got, checkInfo, "2 sessions asleep")
	})

	// zmx finds a session by statting its socket, so on a filesystem that
	// folds case the live Notes holds notes's name.
	t.Run("it leaves out a session another spelling of whose name is live", func(t *testing.T) {
		deps := asleepDoctorDeps(t, []string{"Notes"},
			sessionindex.Entry{Name: "notes", CreatedAt: savedBeforeBoot},
			sessionindex.Entry{Name: "work", CreatedAt: savedBeforeBoot},
		)

		got := findCheck(t, diagnose(t, deps), asleepCheck)

		assertCheck(t, got, checkInfo, "1 session asleep")
	})

	// With no saver running, the next bootstrap marks every saved session not
	// live owed.
	t.Run("with no saver running it counts every saved session not live, Portal's own aside", func(t *testing.T) {
		deps := asleepDoctorDeps(t, []string{"api"},
			sessionindex.Entry{Name: "notes", CreatedAt: savedBeforeBoot},
			sessionindex.Entry{Name: "api", CreatedAt: testBoot.Add(time.Hour)},
			sessionindex.Entry{Name: "ended", CreatedAt: testBoot.Add(time.Hour)},
			sessionindex.Entry{Name: "_portal-saver", CreatedAt: testBoot.Add(time.Hour)},
		)
		deps.Saver = &saverAnswers{present: false}

		got := findCheck(t, diagnose(t, deps), asleepCheck)

		assertCheck(t, got, checkInfo, "2 sessions asleep")
	})

	t.Run("it reads the saver check's own answer, asking the saver nothing more", func(t *testing.T) {
		deps := asleepDoctorDeps(t, nil, sessionindex.Entry{Name: "ended", CreatedAt: testBoot.Add(time.Hour)})
		saver := &countedPresence{saverAnswers: &saverAnswers{present: false}}
		deps.Saver = saver

		got := findCheck(t, diagnose(t, deps), asleepCheck)

		assertCheck(t, got, checkInfo, "1 session asleep")
		if saver.asked != 1 {
			t.Errorf("asked whether the saver runs %d times, want once", saver.asked)
		}
	})

	t.Run("a saver it can't read counts as running, counting only what is asleep either way", func(t *testing.T) {
		deps := asleepDoctorDeps(t, nil,
			sessionindex.Entry{Name: "notes", CreatedAt: savedBeforeBoot},
			sessionindex.Entry{Name: "ended", CreatedAt: testBoot.Add(time.Hour)},
		)
		deps.Saver = &saverAnswers{err: errors.New("zmx: refused")}

		got := findCheck(t, diagnose(t, deps), asleepCheck)

		assertCheck(t, got, checkInfo, "1 session asleep")
	})

	t.Run("it judges the boot without the claim rule that logs a boot time it can't read", func(t *testing.T) {
		deps := asleepDoctorDeps(t, nil, sessionindex.Entry{Name: "notes", CreatedAt: savedBeforeBoot})
		withFuncSeam(t, &claimRule, func(dir string, names func(string) error) sessionindex.Rule {
			t.Error("doctor built claimRule, which warns of a boot time it can't read, want silentClaimRule")
			return testClaimRule(dir, names)
		})

		findCheck(t, diagnose(t, deps), asleepCheck)
	})

	t.Run("it counts none, making nothing, in a state dir not made yet", func(t *testing.T) {
		deps := asleepDoctorDeps(t, []string{"api"})
		deps.StateDir = filepath.Join(t.TempDir(), "state")

		assertCheck(t, findCheck(t, diagnose(t, deps), asleepCheck), checkInfo, "0 sessions asleep")
		if _, err := os.Stat(deps.StateDir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the count made the state dir (stat err = %v)", err)
		}
	})

	for _, tc := range []struct {
		name   string
		change func(t *testing.T, deps *DoctorDeps)
		why    string
	}{
		{"the sessions can't be listed", func(_ *testing.T, deps *DoctorDeps) {
			deps.ListSessions = func(context.Context) ([]backend.Session, error) { return nil, errors.New("list: refused") }
		}, listStandDownPhrase},
		{"sessions.json can't be read", func(t *testing.T, deps *DoctorDeps) {
			writeSessionsJSON(t, deps.StateDir, []byte("{"))
		}, indexStandDownPhrase},
		{"the state is another zmx dir's, so the sessions were listed elsewhere", func(t *testing.T, deps *DoctorDeps) {
			if err := state.RecordZmxDir(deps.StateDir, zmx.CanonicalDir(t.TempDir())); err != nil {
				t.Fatal(err)
			}
		}, otherStateStandDownPhrase},
		{"the state's zmx-dir record can't be read", func(t *testing.T, deps *DoctorDeps) {
			if err := os.WriteFile(state.ZmxDirRecordPath(deps.StateDir), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, otherStateStandDownPhrase},
	} {
		t.Run("it is not evaluable when "+tc.name, func(t *testing.T) {
			deps := asleepDoctorDeps(t, nil, sessionindex.Entry{Name: "work", CreatedAt: savedBeforeBoot})
			tc.change(t, deps)

			assertCheck(t, findCheck(t, diagnose(t, deps), asleepCheck), checkNotEvaluable, tc.why)
		})
	}

	t.Run("it is not evaluable with no state dir, nor with no backend to judge names by", func(t *testing.T) {
		b := backendtest.New()
		assertCheck(t, checkAsleep(t.Context(), "", errors.New("no home"), nil, nil, true, b, saverPresence{}), checkNotEvaluable, stateDirStandDownPhrase)
		assertCheck(t, checkAsleep(t.Context(), t.TempDir(), nil, nil, nil, true, nil, saverPresence{}), checkNotEvaluable, "could not use the zmx dir")
	})

	t.Run("it never fails the exit code, and reads sessions.json without changing it", func(t *testing.T) {
		deps := asleepDoctorDeps(t, nil, sessionindex.Entry{Name: "work", CreatedAt: savedBeforeBoot})
		before := readFileBytes(t, sessionindex.Path(deps.StateDir))

		out, _, err := runDoctorWith(t, deps)

		if err != nil || !strings.Contains(out.String(), "\n    "+asleepCheck+": 1 session asleep\n") {
			t.Errorf("doctor = %v, report:\n%s\nwant a clean exit counting work", err, out)
		}
		if after := readFileBytes(t, sessionindex.Path(deps.StateDir)); string(after) != string(before) {
			t.Errorf("sessions.json changed by diagnosis\nbefore: %s\nafter:  %s", before, after)
		}
	})
}
