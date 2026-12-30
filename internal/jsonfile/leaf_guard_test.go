package jsonfile_test

import (
	"testing"

	"github.com/leeovery/portal/internal/sourceguardtest"
)

// jsonfile stays a leaf, since config and prefs, which are built on it, do.
func TestJSONFileIsALeaf(t *testing.T) {
	for _, lane := range sourceguardtest.Lanes() {
		sourceguardtest.AssertDepsWithin(t, "github.com/leeovery/portal/internal/jsonfile", []string{"github.com/leeovery/portal/internal/fileutil"}, lane)
	}
}
