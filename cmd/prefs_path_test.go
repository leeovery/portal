package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrefsFilePath(t *testing.T) {
	t.Run("returns the PORTAL_PREFS_FILE override when set", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg-config")
		t.Setenv("PORTAL_PREFS_FILE", "/custom/prefs.json")

		got, err := prefsFilePath()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if got != "/custom/prefs.json" {
			t.Errorf("prefsFilePath() = %q, want %q", got, "/custom/prefs.json")
		}
	})

	t.Run("returns the XDG path for prefs.json when XDG_CONFIG_HOME is set", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		t.Setenv("PORTAL_PREFS_FILE", "")
		t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg-config")

		got, err := prefsFilePath()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := filepath.Join("/tmp/xdg-config", "portal", "prefs.json")
		if got != want {
			t.Errorf("prefsFilePath() = %q, want %q", got, want)
		}
	})

	t.Run("it resolves prefs.json under the temp home when XDG_CONFIG_HOME is empty", func(t *testing.T) {
		homeDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		t.Setenv("PORTAL_PREFS_FILE", "")
		t.Setenv("XDG_CONFIG_HOME", "")

		got, err := prefsFilePath()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := filepath.Join(homeDir, ".config", "portal", "prefs.json")
		if got != want {
			t.Errorf("prefsFilePath() = %q, want %q", got, want)
		}
	})
}

func TestLoadPrefsStore(t *testing.T) {
	t.Run("returns a store bound to the resolved path", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "prefs.json")
		t.Setenv("PORTAL_PREFS_FILE", path)

		store, err := loadPrefsStore()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if store == nil {
			t.Fatal("loadPrefsStore() returned nil store")
		}

		if err := store.Save(2); err != nil {
			t.Fatalf("Save failed: %v", err)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("store should write to the resolved path %q: %v", path, err)
		}
	})
}
