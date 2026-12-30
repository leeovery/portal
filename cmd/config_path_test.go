package cmd

import (
	"github.com/leeovery/portal/internal/config"
	"os"
	"path/filepath"
	"testing"
)

func TestConfigFilePath(t *testing.T) {
	t.Run("returns the PORTAL_CONFIG_FILE override when set", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg-config")
		t.Setenv("PORTAL_CONFIG_FILE", "/custom/config.json")

		got, err := configFilePath()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if got != "/custom/config.json" {
			t.Errorf("configFilePath() = %q, want %q", got, "/custom/config.json")
		}
	})

	t.Run("returns the XDG path for config.json when XDG_CONFIG_HOME is set", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		t.Setenv("PORTAL_CONFIG_FILE", "")
		t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg-config")

		got, err := configFilePath()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := filepath.Join("/tmp/xdg-config", "portal", "config.json")
		if got != want {
			t.Errorf("configFilePath() = %q, want %q", got, want)
		}
	})

	t.Run("it resolves config.json under the temp home when XDG_CONFIG_HOME is empty", func(t *testing.T) {
		homeDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		t.Setenv("PORTAL_CONFIG_FILE", "")
		t.Setenv("XDG_CONFIG_HOME", "")

		got, err := configFilePath()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := filepath.Join(homeDir, ".config", "portal", "config.json")
		if got != want {
			t.Errorf("configFilePath() = %q, want %q", got, want)
		}
	})
}

func TestLoadConfigStore(t *testing.T) {
	t.Run("returns a store bound to the resolved path", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "config.json")
		t.Setenv("PORTAL_CONFIG_FILE", path)

		store, err := loadConfigStore()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if store == nil {
			t.Fatal("loadConfigStore() returned nil store")
		}

		if _, err := store.ChangeThemes(func(config.ThemeKeys) config.ThemeKeys { return config.ThemeKeys{Theme: "nord"} }); err != nil {
			t.Fatalf("ChangeThemes failed: %v", err)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("store should write to the resolved path %q: %v", path, err)
		}
	})
}
