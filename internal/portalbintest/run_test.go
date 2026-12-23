package portalbintest_test

import (
	"errors"
	"io/fs"
	"os"
	"testing"

	"github.com/leeovery/portal/internal/portalbintest"
)

func TestMain(m *testing.M) { os.Exit(portalbintest.Run(m.Run)) }

func TestRun_RemovesTheBinarysDirectoryOnceTheTestsEnd(t *testing.T) {
	var dir string
	code := portalbintest.Run(func() int {
		var err error
		if dir, err = portalbintest.MakeDir(); err != nil {
			t.Errorf("make the binary's directory: %v", err)
		}
		return 7
	})

	if code != 7 {
		t.Errorf("Run = %d, want the tests' own code, 7", code)
	}
	if _, err := os.Stat(dir); dir == "" || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stat the binary's directory once they ended = %v, want it gone", err)
	}
}
