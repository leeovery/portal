package state_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/state"
)

// raisedAgo raises the session's snoozing flag as if ago before now.
func raisedAgo(t *testing.T, dir, name string, ago time.Duration) {
	t.Helper()
	if err := state.Snoozing.Set(dir, name); err != nil {
		t.Fatal(err)
	}
	path, err := state.Snoozing.Path(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-ago)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestSnoozing(t *testing.T) {
	t.Run("it is raised and lowered, a file of its session's own beside hydrating's", func(t *testing.T) {
		dir := t.TempDir()
		if state.Snoozing.Raised(dir, "api-x7Kd9a") {
			t.Error("raised before it was set")
		}
		if err := state.Snoozing.Set(dir, "api-x7Kd9a"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "snoozing", apiStem)); err != nil {
			t.Errorf("its file: %v", err)
		}
		if !state.Snoozing.Raised(dir, "api-x7Kd9a") || state.Snoozing.Raised(dir, "api-x7Kd9a-2") {
			t.Error("want it raised for its own session alone")
		}
		if was, err := state.Snoozing.Clear(dir, "api-x7Kd9a"); !was || err != nil {
			t.Errorf("Clear = %v, %v; want true, nil", was, err)
		}
		if state.Snoozing.Raised(dir, "api-x7Kd9a") {
			t.Error("raised still once lowered")
		}
	})

	for name, tc := range map[string]struct {
		ago    time.Duration
		raised bool
	}{
		"just raised":       {ago: 0, raised: true},
		"half a minute old": {ago: 30 * time.Second, raised: true},
		"a minute old":      {ago: time.Minute},
		"a day old":         {ago: 24 * time.Hour},
		"raised a moment ahead of a clock set back":   {ago: -30 * time.Second, raised: true},
		"raised a day ahead, by a clock set back far": {ago: -24 * time.Hour},
	} {
		t.Run("one "+name, func(t *testing.T) {
			dir := t.TempDir()
			raisedAgo(t, dir, "a", tc.ago)
			if got := state.Snoozing.Raised(dir, "a"); got != tc.raised {
				t.Errorf("Raised = %v, want %v", got, tc.raised)
			}
		})
	}

	t.Run("raised again, its life begins afresh", func(t *testing.T) {
		dir := t.TempDir()
		raisedAgo(t, dir, "a", time.Hour)
		if err := state.Snoozing.Set(dir, "a"); err != nil {
			t.Fatal(err)
		}
		if !state.Snoozing.Raised(dir, "a") {
			t.Error("Raised = false, want it up again")
		}
	})

	t.Run("one that can't be looked for counts as raised", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "snoozing"), "")
		if !state.Snoozing.Raised(dir, "a") || !state.Snoozing.Raised(dir, "a/b") {
			t.Error("Raised = false, want a doubt to leave the session alone")
		}
	})

	t.Run("those lapsed are listed, and one under way isn't", func(t *testing.T) {
		dir := t.TempDir()
		if got, err := state.Snoozing.Lapsed(dir); len(got) != 0 || err != nil {
			t.Errorf("Lapsed = %v, %v; want none with none ever raised", got, err)
		}
		raisedAgo(t, dir, "web", time.Hour)
		raisedAgo(t, dir, "api", time.Minute)
		raisedAgo(t, dir, "now", 0)
		if got, err := state.Snoozing.Lapsed(dir); !slices.Equal(got, []string{"api", "web"}) || err != nil {
			t.Errorf("Lapsed = %v, %v; want api and web", got, err)
		}
	})
}
