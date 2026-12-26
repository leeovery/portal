package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/cmd"
	"github.com/leeovery/portal/cmd/bootstrap"
	"github.com/leeovery/portal/internal/logtest"
)

func withSeams(t *testing.T, execute func() error) *bytes.Buffer {
	t.Helper()
	// The markers run writes go to no real handler.
	logtest.Install(t)

	origExecute := executeFunc
	origErrOut := errOut
	t.Cleanup(func() {
		executeFunc = origExecute
		errOut = origErrOut
	})

	buf := &bytes.Buffer{}
	executeFunc = execute
	errOut = buf
	return buf
}

func TestRun(t *testing.T) {
	t.Run("it returns code 0 on a clean Execute", func(t *testing.T) {
		buf := withSeams(t, func() error { return nil })

		code := run()

		if code != 0 {
			t.Errorf("code = %d, want 0", code)
		}
		if got := buf.String(); got != "" {
			t.Errorf("stderr = %q, want empty", got)
		}
	})

	t.Run("it returns code 1 on an ordinary Execute error and prints it to stderr", func(t *testing.T) {
		buf := withSeams(t, func() error { return errors.New("boom") })

		code := run()

		if code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
		if got := buf.String(); got != "boom\n" {
			t.Errorf("stderr = %q, want %q", got, "boom\n")
		}
	})

	t.Run("it returns code 2 on a UsageError", func(t *testing.T) {
		buf := withSeams(t, func() error { return cmd.NewUsageError("bad usage") })

		code := run()

		if code != 2 {
			t.Errorf("code = %d, want 2", code)
		}
		if got := buf.String(); got != "bad usage\n" {
			t.Errorf("stderr = %q, want %q", got, "bad usage\n")
		}
	})

	t.Run("it returns code 1 on a FatalError without duplicating stderr", func(t *testing.T) {
		buf := withSeams(t, func() error {
			return bootstrap.NewFatal("Portal failed to raise the restoring flag", errors.New("cause"))
		})

		code := run()

		if code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
		if got := buf.String(); got != "" {
			t.Errorf("stderr = %q, want empty (no duplication)", got)
		}
	})

	t.Run("it suppresses stderr for an IsSilentExitError", func(t *testing.T) {
		buf := withSeams(t, func() error { return cmd.ErrDoctorUnhealthy })

		code := run()

		if code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
		if got := buf.String(); got != "" {
			t.Errorf("stderr = %q, want empty (silent exit)", got)
		}
	})

	t.Run("it exits with an attach's code, silently", func(t *testing.T) {
		buf := withSeams(t, func() error {
			return fmt.Errorf("open: %w", &cmd.ExitCodeError{Code: 130})
		})

		code := run()

		if code != 130 {
			t.Errorf("code = %d, want the attach's 130", code)
		}
		if got := buf.String(); got != "" {
			t.Errorf("stderr = %q, want empty (silent exit)", got)
		}
	})

	t.Run("it recovers a panic to code 2", func(t *testing.T) {
		withSeams(t, func() error { panic("kaboom") })

		code := run()

		if code != 2 {
			t.Errorf("code = %d, want 2", code)
		}
	})
}

func TestStart_ARefusedBuildRunsNothing(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), "state")
	t.Setenv("PORTAL_STATE_DIR", stateDir)
	buf := withSeams(t, func() error {
		t.Error("the CLI ran")
		return nil
	})
	withBuild(t, false, func() error { return errors.New("no scratch here") })

	if code := start(); code != 2 {
		t.Errorf("start() = %d, want 2", code)
	}
	if got := buf.String(); got != "no scratch here\n" {
		t.Errorf("stderr = %q, want the refusal on one line", got)
	}
	if _, err := os.Stat(stateDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stat the state dir = %v, want nothing made there", err)
	}
}

func TestRefusal_AReleaseIsNeverChecked(t *testing.T) {
	withBuild(t, true, func() error {
		t.Error("a release was checked for scratch paths")
		return errors.New("refused")
	})

	if err := refusal(); err != nil {
		t.Errorf("refusal() = %v, want a release to run anywhere", err)
	}
}

// withBuild has main take this build for a release or not, and check as given.
func withBuild(t *testing.T, isRelease bool, check func() error) {
	t.Helper()
	origReleased, origCheck := released, checkScratch
	t.Cleanup(func() { released, checkScratch = origReleased, origCheck })
	released, checkScratch = func() bool { return isRelease }, check
}
