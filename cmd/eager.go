package cmd

import (
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/resumemode"
)

// eagerSessions reads hooks.json and prefs.json, once, for which sessions a
// restart brings back: those whose resume command is eager, by its own mode or
// the install's.
func eagerSessions() (func(session string) bool, error) {
	store, err := loadHookStore()
	if err != nil {
		return nil, err
	}
	registered, err := store.Load(hooks.ViaInternal)
	if err != nil {
		return nil, err
	}
	install := installResumeMode()
	return func(session string) bool {
		r, ok := registered[session][string(hooks.EventOnResume)]
		return ok && r.Command != "" && resumemode.Resolve(r.Resume, install) == resumemode.Eager
	}, nil
}

// installResumeMode is the install's resume mode. A prefs store that cannot be
// built, and a read that fails, both take the shipped default: an asleep
// session comes back in a keystroke, while a command the user did not want run
// cannot be taken back.
func installResumeMode() resumemode.Mode {
	store, err := loadPrefsStoreNoMigrate()
	if err != nil {
		return installResumeModeOf(nil)
	}
	return installResumeModeOf(store)
}

// The read error is discarded: LoadResumeMode answers resumemode.Default beside it.
func installResumeModeOf(store *prefs.Store) resumemode.Mode {
	if store == nil {
		return resumemode.Default
	}
	mode, _ := store.LoadResumeMode()
	return mode
}
