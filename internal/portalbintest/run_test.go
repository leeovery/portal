package portalbintest_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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

func TestRun_KeepsTheBinaryWhereTempDirsGo(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("GOTMPDIR", tmp)

	portalbintest.Run(func() int {
		if dir, err := portalbintest.MakeDir(); err != nil || filepath.Dir(dir) != tmp {
			t.Errorf("the binary's directory = %q, %v; want it in GOTMPDIR, %s", dir, err, tmp)
		}
		return 0
	})
}
