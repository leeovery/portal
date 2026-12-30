package cmd

import (
	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/xdg"
)

func loadProjectStore() (*project.Store, error) {
	path, err := projectsFilePath()
	if err != nil {
		return nil, err
	}
	return project.NewStore(path), nil
}

func projectsFilePath() (string, error) {
	return xdg.ConfigFilePath(xdg.OSEnv, xdg.ProjectsFile)
}

// loadConfigStore must stay inert: it is on doctor's read-only path, on every
// attach's, for its keys, and on every bootstrap's, for what is eager.
func loadConfigStore() (*config.Store, error) {
	path, err := configFilePath()
	if err != nil {
		return nil, err
	}
	return config.NewStore(path), nil
}

func configFilePath() (string, error) {
	return xdg.ConfigFilePath(xdg.OSEnv, xdg.ConfigFile)
}

// loadPrefsStore is as inert as loadConfigStore.
func loadPrefsStore() (*prefs.Store, error) {
	path, err := prefsFilePath()
	if err != nil {
		return nil, err
	}
	return prefs.NewStore(path), nil
}

func prefsFilePath() (string, error) {
	return xdg.ConfigFilePath(xdg.OSEnv, xdg.PrefsFile)
}

// themeRawKeys is the one place config's theme keys map onto the theme package's.
// Spelled at a call site the triple is positional, and a one-word slip there
// would invert every user's light and dark palettes.
func themeRawKeys(k config.ThemeKeys) theme.RawKeys {
	return theme.NewRawKeys(k.Theme, k.Light, k.Dark)
}

// It returns a path and nothing more — never creating, seeding or stat-ing the
// directory, whose absence is the common case.
func themesDirPath() (string, error) {
	return xdg.ConfigDirPath(xdg.OSEnv, xdg.ThemesDir)
}
