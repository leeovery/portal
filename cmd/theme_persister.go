package cmd

import (
	"log/slog"

	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/jsonfile"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/tui"
)

const themeCommitFailedEvent = "commit failed"

// themePersister lives in cmd because config is a deliberate no-logging leaf and
// the write needs config path resolution. It logs *and* returns: one that only
// logged would leave the picker silently "applied but not persisted".
type themePersister struct {
	store  *config.Store
	logger *slog.Logger
}

var _ tui.ThemePersister = themePersister{}

// newThemePersister binds the store to themeLogger; the logger is not a
// parameter because the rule is bind once per package.
func newThemePersister(store *config.Store) themePersister {
	return themePersister{store: store, logger: themeLogger}
}

func (p themePersister) Themes() (theme.RawKeys, error) {
	keys, err := p.store.LoadThemeKeys()
	return themeRawKeys(keys), err
}

// CommitThemes writes the setting as to makes it of what config.json holds, which it
// returns. slug is the theme it is for, empty for none, and is the log's alone. The
// caller is given the whole error, and the log none of what config.json holds.
func (p themePersister) CommitThemes(slug string, to func(theme.RawKeys) theme.RawKeys) (theme.RawKeys, error) {
	saved, err := p.store.ChangeThemes(func(held config.ThemeKeys) config.ThemeKeys {
		return config.ThemeKeys(to(themeRawKeys(held)))
	})
	if err != nil {
		attrs := []any{"reason", jsonfile.Unquoted(err).Error()}
		if slug != "" {
			attrs = append([]any{"slug", slug}, attrs...)
		}
		log.OrDiscard(p.logger).Warn(themeCommitFailedEvent, attrs...)
		return theme.RawKeys{}, err
	}
	return themeRawKeys(saved), nil
}
