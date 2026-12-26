package main_test

// TestMain points every path of Portal's nowhere and poisons ZMX_DIR, so a
// test that misses its isolation reaches nothing of the developer's.

import (
	"fmt"
	"os"
	"testing"

	"github.com/leeovery/portal/internal/portalbintest"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/xdg"
	"github.com/leeovery/portal/internal/zmxtest"
)

func TestMain(m *testing.M) {
	// Before a test scrubs HOME, which go would find its caches by.
	errs := []error{
		portalbintest.PinToolchainCaches(),
		os.Setenv("ZMX_DIR", zmxtest.PoisonedDir),
		os.Unsetenv("ZMX_SESSION"),
		os.Unsetenv("ZMX_SESSION_PREFIX"),
	}
	for _, name := range xdg.Variables() {
		errs = append(errs, os.Setenv(name, "/nonexistent/portal-test-must-isolate-"+name))
	}
	for _, err := range errs {
		if err != nil {
			fmt.Fprintf(os.Stderr, "scratchportal tests: isolate the environment: %v\n", err)
			os.Exit(1)
		}
	}
	spawn.PoisonAdaptersForTest()
	os.Exit(portalbintest.Run(m.Run))
}
