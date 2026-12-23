package main

import (
	"os"
	"testing"

	"github.com/leeovery/portal/internal/spawn"
)

// These tests stage what run executes; a real command reached by mistake
// panics rather than open a window in the developer's terminal.
func TestMain(m *testing.M) {
	spawn.PoisonAdaptersForTest()
	os.Exit(m.Run())
}
