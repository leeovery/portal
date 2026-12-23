package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/leeovery/portal/cmd/bootstrap"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/spf13/cobra"
)

func TestPersistentPreRunE_EmitsWarningsToStderrOnCLIPath(t *testing.T) {
	runner := &recordingRunner{
		warnings: []bootstrap.Warning{
			bootstrap.SaverDownWarning(),
			bootstrap.CorruptSessionsJSONWarning("/scratch/state/portal.log"),
		},
	}
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: runner})

	withBackendDeps(t, BackendDeps{Backend: backendtest.New()})

	resetRootCmd()
	var stderr bytes.Buffer
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs([]string{"list"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	got := stderr.String()
	wantLines := []string{
		"Portal save daemon failed to start — sessions won't be captured.",
		"Run `portal doctor` for details.",
		"Portal state file unusable — restoration skipped; it will try again on the next command.",
		"Check `portal doctor` or /scratch/state/portal.log.",
	}
	for _, want := range wantLines {
		if !strings.Contains(got, want+"\n") {
			t.Errorf("stderr missing line %q\nfull stderr:\n%s", want, got)
		}
	}

	saverIdx := strings.Index(got, "Portal save daemon failed")
	corruptIdx := strings.Index(got, "Portal state file unusable")
	if saverIdx < 0 || corruptIdx < 0 {
		t.Fatalf("expected both warnings in stderr; got %q", got)
	}
	if saverIdx >= corruptIdx {
		t.Errorf("saver warning must precede corrupt-index; saverIdx=%d, corruptIdx=%d", saverIdx, corruptIdx)
	}
}

func TestPersistentPreRunE_DoesNotEmitWarningsForOpenWithNoArgs(t *testing.T) {
	assertPickerPathWritesNoWarnings(t, "open")
}

// assertPickerPathWritesNoWarnings pins that a picker launch writes nothing to
// the terminal the picker claims: its bootstrap is deferred, and the warnings
// ride the progress pipe's terminal event to the notice band.
func assertPickerPathWritesNoWarnings(t *testing.T, args ...string) {
	t.Helper()
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error { return nil })
	withBackendDeps(t, BackendDeps{Backend: backendtest.New()})

	runner := &recordingRunner{
		warnings: []bootstrap.Warning{bootstrap.SaverDownWarning()},
	}
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: runner})

	resetRootCmd()
	var stderr bytes.Buffer
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs(args)
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if stderr.Len() != 0 {
		t.Errorf("stderr must be empty on the picker path; got %q", stderr.String())
	}
	if runner.calls != 0 {
		t.Errorf("orchestrator calls = %d before the picker, want 0 (deferred)", runner.calls)
	}
}

func TestPersistentPreRunE_EmitsWarningsForOpenWithPositionalArg(t *testing.T) {
	runner := &recordingRunner{
		warnings: []bootstrap.Warning{bootstrap.SaverDownWarning()},
	}
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: runner})
	withBackendDeps(t, BackendDeps{Backend: backendtest.New()})

	// Resolution fails on the non-existent path; warning emission happens before
	// RunE, so that failure is irrelevant here.
	resetRootCmd()
	var stderr bytes.Buffer
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs([]string{"open", "/nonexistent/path-for-test"})
	_ = rootCmd.Execute()

	if !strings.Contains(stderr.String(), "Portal save daemon failed") {
		t.Errorf("stderr should contain SaverDownWarning on `open <path>` (CLI shape); got %q", stderr.String())
	}
}

func TestPersistentPreRunE_DoesNotEmitWarningsForOpenWithSearchForm(t *testing.T) {
	assertPickerPathWritesNoWarnings(t, "open", "/port")
}
