package cmd

import (
	"testing"

	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// An older build's resume panel runs whatever Portal is installed, so across
// an upgrade its last step is this build's.
func TestStateResumeRecover(t *testing.T) {
	recover := func(t *testing.T, args ...string) (w *hydrateWorld, err error) {
		t.Helper()
		w = newHydrateWorld(t)
		if _, err := state.Hydrating.Clear(w.stateDir, hydrateSession); err != nil {
			t.Fatal(err)
		}
		answered := w.restored()
		answered.Owed = false
		w.seedIndex(t, answered)
		if len(args) == 0 {
			if err := state.ResumePending.Set(w.stateDir, hydrateSession); err != nil {
				t.Fatal(err)
			}
		}
		_, _, err = runRootCmd(t, append([]string{"state", "resume-recover", "--session", hydrateSession}, args...)...)
		return w, err
	}

	t.Run("a session still waiting is owed a restore, so it is left asleep as it ends", func(t *testing.T) {
		w, err := recover(t)
		if err != nil {
			t.Fatalf("resume-recover: %v", err)
		}

		if e, _ := w.entry(t); !e.Owed || e.Label != "api work" {
			t.Errorf("entry = %+v, want it owed, keeping its label", e)
		}
		if !w.hydrating(t) {
			t.Error("the hydrating flag is down, want it up, or a poll listing the session live would repay its mark")
		}
	})

	t.Run("one answered before the upgrade is left as it is, whatever the step is told", func(t *testing.T) {
		w, err := recover(t, "--replies-owed", "1@170000", "--unheard-of")
		if err != nil {
			t.Fatalf("resume-recover: %v", err)
		}

		if e, _ := w.entry(t); e.Owed || w.hydrating(t) {
			t.Errorf("entry = %+v, flagged = %v; want nothing marked", e, w.hydrating(t))
		}
	})

	t.Run("a session with no entry is refused, and nothing is flagged", func(t *testing.T) {
		w := newHydrateWorld(t)
		if _, err := state.Hydrating.Clear(w.stateDir, hydrateSession); err != nil {
			t.Fatal(err)
		}
		if err := state.ResumePending.Set(w.stateDir, hydrateSession); err != nil {
			t.Fatal(err)
		}
		w.seedIndex(t, sessionindex.Entry{Name: "other", CreatedAt: testBoot})

		if _, _, err := runRootCmd(t, "state", "resume-recover", "--session", hydrateSession); err == nil {
			t.Error("resume-recover = nil, want why it can't be left asleep")
		}
		if w.hydrating(t) {
			t.Error("the hydrating flag is up, want it as it was")
		}
	})
}
