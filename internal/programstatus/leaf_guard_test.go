package programstatus_test

import (
	"testing"

	"github.com/leeovery/portal/internal/sourceguardtest"
)

const programstatusPkg = "github.com/leeovery/portal/internal/programstatus"

// The attach runner, the zmx driver and the daemon share the protocol, and must
// not import each other, so it can only ever depend on the standard library.
func TestProgramStatusPackage_DependsOnTheStandardLibraryAlone(t *testing.T) {
	for _, lane := range sourceguardtest.Lanes() {
		sourceguardtest.AssertDepsWithin(t, programstatusPkg, nil, sourceguardtest.ForbiddingThirdParty(), lane)
	}
}
