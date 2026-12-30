package cmd

import (
	"testing"
)

func TestLoadPrefsStore_ComputesAndWritesNothing(t *testing.T) {
	assertLoadsAStoreAndNothingElse(t, "loadPrefsStore", "prefsFilePath", "prefs.NewStore")
}
