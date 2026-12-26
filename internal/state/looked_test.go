package state_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/state"
)

// lookedAt is when dir records the session as last looked at.
func lookedAt(t *testing.T, dir, name string) time.Time {
	t.Helper()
	at, err := state.LookedAt(dir, name)
	if err != nil {
		t.Fatalf("LookedAt(%q) = %v", name, err)
	}
	return at
}

func TestLook(t *testing.T) {
	t.Run("each look is the time it was made at, for its own session", func(t *testing.T) {
		dir := t.TempDir()
		if at := lookedAt(t, dir, "work"); !at.IsZero() {
			t.Errorf("LookedAt before any look = %v, want zero", at)
		}
		var last time.Time
		for range 2 {
			before := time.Now()
			if err := state.Look(dir, "work"); err != nil {
				t.Fatalf("Look = %v", err)
			}
			at := lookedAt(t, dir, "work")
			if at.Before(before.Truncate(time.Microsecond)) || at.After(time.Now()) || !at.After(last) {
				t.Errorf("LookedAt = %v, want the look just made, after %v and %v", at, before, last)
			}
			last = at
			time.Sleep(time.Millisecond)
		}
		if at := lookedAt(t, dir, "WORK"); !at.IsZero() {
			t.Errorf("LookedAt(WORK) = %v, want zero: it's another session", at)
		}
	})

	t.Run("a name that can't name a file is refused", func(t *testing.T) {
		dir := t.TempDir()
		if err := state.Look(dir, "a/b"); err == nil {
			t.Error("Look(a/b) = nil, want a refusal")
		}
		if at, err := state.LookedAt(dir, "a/b"); err == nil || !at.IsZero() {
			t.Errorf("LookedAt(a/b) = %v, %v; want a refusal", at, err)
		}
	})
}

func TestForgetLooks(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"kept", "gone"} {
		if err := state.Look(dir, name); err != nil {
			t.Fatal(err)
		}
	}
	stray := filepath.Join(dir, "looked", ".DS_Store")
	if err := os.WriteFile(stray, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := state.ForgetLooks(dir, func(name string) bool { return name == "kept" }); err != nil {
		t.Fatalf("ForgetLooks = %v", err)
	}

	if at := lookedAt(t, dir, "kept"); at.IsZero() {
		t.Error("the look of a session kept has gone")
	}
	if at := lookedAt(t, dir, "gone"); !at.IsZero() {
		t.Errorf("the look of a session gone stands at %v, want it removed", at)
	}
	if _, err := os.Stat(stray); err != nil {
		t.Errorf("a file that is no session's = %v, want it left", err)
	}
	if err := state.ForgetLooks(t.TempDir(), func(string) bool { return false }); err != nil {
		t.Errorf("ForgetLooks with no look ever made = %v", err)
	}
}
