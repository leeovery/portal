package cmd

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/resumemode"
	"github.com/leeovery/portal/internal/xdg"
)

// What the user sets is read from config.json alone, and what Portal notes for itself
// from prefs.json alone, whatever either file holds of the other's.
func TestEachFileIsReadForItsOwnAlone(t *testing.T) {
	const everything = `{
		"session_list_mode": "by-group", "folds": {"folded": ["harbour"]}, "preview_open": true,
		"theme": "nord", "theme_light": "nord", "theme_dark": "nord", "resume_mode": "eager",
		"keys": {"detach": "alt+x"}, "agents": [{"name": "scribe", "run": "scribe"}]
	}`

	t.Run("a setting left in prefs.json", func(t *testing.T) {
		setConfigFile(t, "")
		path := setPrefsFile(t, everything)

		store := configStoreForTest(t)
		if keys, err := store.LoadThemeKeys(); err != nil || keys != (config.ThemeKeys{}) {
			t.Errorf("the theme is %+v, %v, want none", keys, err)
		}
		if agents := listedAgents(store); agents != nil {
			t.Errorf("the agents are %v, want none", agents)
		}
		if got := installResumeMode(); got != resumemode.Default {
			t.Errorf("the resume mode is %v, want the default", got)
		}
		if got, want := attachBindings("api-x7Kd9a").String(), attachkeys.Defaults().String(); got != want {
			t.Errorf("the attach keys are %s, want %s", got, want)
		}
		if deps := resolveDoctorDeps(); checkAgents(deps.ConfigStore).detail != "none listed" {
			t.Errorf("doctor finds agents: %q", checkAgents(deps.ConfigStore).detail)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != everything {
			t.Errorf("prefs.json is %s, %v, want it as it was", got, err)
		}
	})

	t.Run("a convenience in config.json", func(t *testing.T) {
		setPrefsFile(t, "")
		setConfigFile(t, everything)

		store, err := loadPrefsStore()
		if err != nil {
			t.Fatal(err)
		}
		mode, _ := store.Load()
		folds, _ := store.LoadFolds()
		open, _ := store.LoadPreviewOpen()
		if mode != prefs.ModeAll || len(folds.Folded) != 0 || open {
			t.Errorf("the picker opens %v, %+v, preview %v, want every default", mode, folds, open)
		}
		if keys, _ := configStoreForTest(t).LoadThemeKeys(); keys.Theme != "nord" {
			t.Errorf("the theme is %+v, want nord", keys)
		}
	})
}

// A path left out of the poison is the developer's own to a test that forgets it.
func TestThePackagePoisonsEveryPath(t *testing.T) {
	for _, name := range slices.DeleteFunc(xdg.Variables(), func(name string) bool { return name == "XDG_CONFIG_HOME" }) {
		if got := os.Getenv(name); !strings.HasPrefix(got, "/nonexistent/") {
			t.Errorf("%s = %q in this package's tests, want it poisoned", name, got)
		}
	}
}
