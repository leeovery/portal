package snooze_test

import (
	"os"
	"testing"

	"github.com/leeovery/portal/internal/xdg"
	"github.com/leeovery/portal/internal/zmxtest"
)

// TestMain poisons every variable a Portal path resolves from, so a test that
// forgets its temp state dir fails loudly instead of writing into the
// developer's real state or reaching their live zmx sessions: the poisoned
// ZMX_DIR sits under /dev/null, so any read of it fails with ENOTDIR.
func TestMain(m *testing.M) {
	errs := []error{
		os.Setenv("ZMX_DIR", zmxtest.PoisonedDir),
		os.Unsetenv("ZMX_SESSION"),
		os.Unsetenv("ZMX_SESSION_PREFIX"),
	}
	for _, name := range xdg.Variables() {
		errs = append(errs, os.Setenv(name, "/nonexistent/portal-test-must-isolate/"+name))
	}
	for _, err := range errs {
		if err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}
