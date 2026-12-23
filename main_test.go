package main

import (
	"bytes"
	"errors"
	"fmt"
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
