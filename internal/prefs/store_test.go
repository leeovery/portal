package prefs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/prefs"
)

func TestLoad(t *testing.T) {
	t.Run("opens on all for a missing prefs file", func(t *testing.T) {
		dir := t.TempDir()
		store := prefs.NewStore(filepath.Join(dir, "nonexistent", "prefs.json"))

		mode, err := store.Load()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if mode != prefs.ModeAll {
			t.Errorf("mode = %v, want ModeAll", mode)
		}
	})

	t.Run("opens on all for an empty prefs file", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "prefs.json")
		if err := os.WriteFile(filePath, []byte(""), 0o644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		store := prefs.NewStore(filePath)
		mode, err := store.Load()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if mode != prefs.ModeAll {
			t.Errorf("mode = %v, want ModeAll", mode)
		}
	})

	t.Run("opens on all for corrupt unparseable JSON", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "prefs.json")
		if err := os.WriteFile(filePath, []byte("{invalid json!!!"), 0o644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		store := prefs.NewStore(filePath)
		mode, err := store.Load()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if mode != prefs.ModeAll {
			t.Errorf("mode = %v, want ModeAll", mode)
		}
	})

	t.Run("opens on all for an unrecognised mode value", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "prefs.json")
		if err := os.WriteFile(filePath, []byte(`{"session_list_mode":"by-galaxy"}`), 0o644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		store := prefs.NewStore(filePath)
		mode, err := store.Load()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if mode != prefs.ModeAll {
			t.Errorf("mode = %v, want ModeAll", mode)
		}
	})
}

func TestRoundTrip(t *testing.T) {
	for _, retired := range []string{"flat", "by-project"} {
		t.Run("reads "+retired+", as an older Portal wrote it, as all", func(t *testing.T) {
			filePath := filepath.Join(t.TempDir(), "prefs.json")
			if err := os.WriteFile(filePath, []byte(`{"session_list_mode":"`+retired+`"}`), 0o644); err != nil {
				t.Fatal(err)
			}
			if mode, err := prefs.NewStore(filePath).Load(); err != nil || mode != prefs.ModeAll {
				t.Errorf("Load = %v, %v, want ModeAll", mode, err)
			}
		})
	}

	t.Run("reads by-tag, as an older Portal wrote it, as by-group", func(t *testing.T) {
		filePath := filepath.Join(t.TempDir(), "prefs.json")
		if err := os.WriteFile(filePath, []byte(`{"session_list_mode":"by-tag"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if mode, err := prefs.NewStore(filePath).Load(); err != nil || mode != prefs.ModeByGroup {
			t.Errorf("Load = %v, %v, want ModeByGroup", mode, err)
		}
	})

	t.Run("round-trips every order", func(t *testing.T) {
		store := prefs.NewStore(filepath.Join(t.TempDir(), "prefs.json"))
		for _, order := range []prefs.SessionListMode{prefs.ModeAll, prefs.ModeByState, prefs.ModeByGroup, prefs.ModeMostRecent} {
			if err := store.Save(order); err != nil {
				t.Fatal(err)
			}
			if mode, err := store.Load(); err != nil || mode != order {
				t.Errorf("%s loads as %s, %v", order, mode, err)
			}
		}
	})

	t.Run("round-trips by-group through Save and Load", func(t *testing.T) {
		dir := t.TempDir()
		store := prefs.NewStore(filepath.Join(dir, "prefs.json"))

		if err := store.Save(prefs.ModeByGroup); err != nil {
			t.Fatalf("unexpected save error: %v", err)
		}

		mode, err := store.Load()
		if err != nil {
			t.Fatalf("unexpected load error: %v", err)
		}
		if mode != prefs.ModeByGroup {
			t.Errorf("mode = %v, want ModeByGroup", mode)
		}
	})

	t.Run("round-trips most recent through Save and Load", func(t *testing.T) {
		dir := t.TempDir()
		store := prefs.NewStore(filepath.Join(dir, "prefs.json"))

		if err := store.Save(prefs.ModeMostRecent); err != nil {
			t.Fatalf("unexpected save error: %v", err)
		}

		mode, err := store.Load()
		if err != nil {
			t.Fatalf("unexpected load error: %v", err)
		}
		if mode != prefs.ModeMostRecent {
			t.Errorf("mode = %v, want ModeMostRecent", mode)
		}
	})
}

func TestSaveWritesAtomically(t *testing.T) {
	t.Run("writes session_list_mode atomically via AtomicWrite", func(t *testing.T) {
		dir := t.TempDir()
		// The parent dir does not exist: only AtomicWrite creates it.
		filePath := filepath.Join(dir, "sub", "prefs.json")
		store := prefs.NewStore(filePath)

		if err := store.Save(prefs.ModeByGroup); err != nil {
			t.Fatalf("unexpected save error: %v", err)
		}

		data, err := os.ReadFile(filePath)
		if err != nil {
			t.Fatalf("failed to read prefs file: %v", err)
		}

		got := string(data)
		if !strings.Contains(got, `"session_list_mode": "by-group"`) {
			t.Errorf("file content = %q, want it to contain session_list_mode by-group", got)
		}

		entries, err := os.ReadDir(filepath.Dir(filePath))
		if err != nil {
			t.Fatalf("failed to read dir: %v", err)
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".atomic-") {
				t.Errorf("leftover temp file: %s", e.Name())
			}
		}
	})
}

func TestModeString(t *testing.T) {
	cases := []struct {
		mode prefs.SessionListMode
		want string
	}{
		{prefs.ModeAll, "all"},
		{prefs.ModeByState, "by-state"},
		{prefs.ModeMostRecent, "most-recent"},
		{prefs.ModeByGroup, "by-group"},
	}
	for _, c := range cases {
		if got := c.mode.String(); got != c.want {
			t.Errorf("mode %d String() = %q, want %q", c.mode, got, c.want)
		}
	}
}
