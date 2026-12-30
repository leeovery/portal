package config_test

import (
	"testing"

	"github.com/leeovery/portal/internal/sourceguardtest"
)

const configPkg = "github.com/leeovery/portal/internal/config"

// config stays a leaf, as prefs does, so internal/tui can import it without a cycle —
// which rules out internal/log and the store logging built on it.
var configMayImport = []string{
	"github.com/leeovery/portal/internal/fileutil",
	"github.com/leeovery/portal/internal/jsonfile",
	"github.com/leeovery/portal/internal/printable",
	"github.com/leeovery/portal/internal/resumemode",
}

func TestConfigIsALeaf(t *testing.T) {
	for _, lane := range sourceguardtest.Lanes() {
		sourceguardtest.AssertDepsWithin(t, configPkg, configMayImport, lane)
	}
}
