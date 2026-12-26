//go:build integration

package cmd_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/leeovery/portal/cmd"
	"github.com/leeovery/portal/internal/harnesstest"
)

// A session made in a worktree keeps its repository as its project, and so its
// group, while it sleeps and once it is back, whether a snooze or a restart put
// it to sleep, and though the worktree has gone meanwhile.
func TestAsleepSessionKeepsItsProjectAndGroupAgainstZmx(t *testing.T) {
	repo, worktree := cmd.RepoWithWorktree(t)
	w := newBootWorld(t)
	prefs := filepath.Join(t.TempDir(), "prefs.json")
	if err := os.WriteFile(prefs, []byte(`{"session_list_mode":"by-group"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	w.env = append(w.env, "PORTAL_PREFS_FILE="+prefs)
	w.portal(t, "group", "link", "evening work", repo)
	name := w.openIn(t, worktree)
	w.awaitDrawn(t, name)

	assertKept := func(t *testing.T, asleep bool) *portalTerm {
		t.Helper()
		if e, held := w.entry(name); !held || e.Project != repo || e.Dir != worktree || e.Owed != asleep {
			t.Errorf("entry for %s = %+v, %v; want it of %s, asleep %v", name, e, held, repo, asleep)
		}
		picker := w.terminal(t, "open")
		picker.awaitAfter(t, 0, "evening work")
		counted := "$ 1"
		if asleep {
			counted = "z 1"
		}
		picker.awaitAfter(t, 0, counted)
		return picker
	}
	bringBack := func(t *testing.T) {
		t.Helper()
		w.terminal(t, "open", name)
		if !harnesstest.PollUntil(t, bootSettle, 20*time.Millisecond, func() bool {
			e, _ := w.entry(name)
			return !e.Owed
		}) {
			t.Fatalf("%s never came back\n--- portal.log ---\n%s", name, w.log())
		}
		w.assertRunning(t, name)
	}

	picker := assertKept(t, false)
	picker.typeIn(t, "z")
	picker.awaitAfter(t, 0, "Open it to bring it back.")
	w.assertGone(t, name)
	if err := os.RemoveAll(worktree); err != nil {
		t.Fatal(err)
	}
	assertKept(t, true)
	bringBack(t)
	assertKept(t, false)

	w.endSaver(t)
	w.end(t, name)
	w.portal(t, "list")
	w.assertRunning(t)
	assertKept(t, true)
	bringBack(t)
	assertKept(t, false)
}
