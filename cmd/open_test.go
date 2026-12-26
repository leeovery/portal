package cmd

import (
	"bytes"
	"context"
	"errors"
	"image/color"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

type testAliasLookup struct {
	aliases map[string]string
}

func (t *testAliasLookup) Get(name string) (string, bool) {
	path, ok := t.aliases[name]
	return path, ok
}

func (t *testAliasLookup) Keys() []string {
	keys := make([]string, 0, len(t.aliases))
	for name := range t.aliases {
		keys = append(keys, name)
	}
	slices.Sort(keys)
	return keys
}

type testZoxideQuerier struct {
	result string
	err    error
}

func (t *testZoxideQuerier) Query(terms string) (string, error) {
	return t.result, t.err
}

type testDirValidator struct {
	existing map[string]bool
}

func (t *testDirValidator) Exists(path string) bool {
	return t.existing[path]
}

type testSessionLister struct {
	names []string
	err   error
}

func (t *testSessionLister) ListSessionNames() ([]string, error) {
	return t.names, t.err
}

func TestOpenCommand_PathArgument_NonExistentPath(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	resetRootCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetErr(buf)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"open", "/nonexistent/path/that/does/not/exist"})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected error for non-existent path, got nil")
	}

	want := "Directory not found: /nonexistent/path/that/does/not/exist"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

func TestOpenCommand_PathArgument_FileNotDirectory(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	dir := t.TempDir()
	filePath := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(filePath, []byte("content"), 0o644); err != nil {
		t.Fatalf("failed to create file: %v", err)
	}

	resetRootCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetErr(buf)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"open", filePath})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected error for file path, got nil")
	}

	want := "not a directory: " + filePath
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

func TestOpenCommand_PathArgument_SkipsTUI(t *testing.T) {
	if !resolver.IsPathArgument(".") {
		t.Error("expected IsPathArgument(\".\") to return true")
	}
	if !resolver.IsPathArgument("./subdir") {
		t.Error("expected IsPathArgument(\"./subdir\") to return true")
	}
	if !resolver.IsPathArgument("~/Code") {
		t.Error("expected IsPathArgument(\"~/Code\") to return true")
	}
	if resolver.IsPathArgument("myproject") {
		t.Error("expected IsPathArgument(\"myproject\") to return false")
	}
}

func TestOpenCommand_QueryResolution_AliasNotFound(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{"myapp": "/nonexistent/alias/path"}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	resetRootCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetErr(buf)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"open", "myapp"})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected error for non-existent alias path, got nil")
	}

	want := "Directory not found: /nonexistent/alias/path"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

func TestOpenCommand_QueryResolution_ZoxideNotFound(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{result: "/gone/zoxide/dir"},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	resetRootCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetErr(buf)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"open", "myquery"})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected error for non-existent zoxide path, got nil")
	}

	want := "Directory not found: /gone/zoxide/dir"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

func TestOpenCommand_SessionNameHit_RoutesToSessionConnector(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{names: []string{"api-x7Kd9a"}},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	var connectedTo string
	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, name string) error {
		connectedTo = name
		return nil
	})

	pathCalled := false
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error {
		pathCalled = true
		return nil
	})

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "api-x7Kd9a"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if connectedTo != "api-x7Kd9a" {
		t.Errorf("openSessionFunc called with %q, want %q", connectedTo, "api-x7Kd9a")
	}
	if pathCalled {
		t.Error("openPathFunc must not be called for a session-name hit")
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called for a session-name hit")
	}
}

func TestOpenCommand_SessionPin_ExactHit_RoutesToConnector(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{names: []string{"api-x7Kd9a"}},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	var connectedTo string
	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, name string) error {
		connectedTo = name
		return nil
	})

	pathCalled := false
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error {
		pathCalled = true
		return nil
	})

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-s", "api-x7Kd9a"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if connectedTo != "api-x7Kd9a" {
		t.Errorf("openSessionFunc called with %q, want %q", connectedTo, "api-x7Kd9a")
	}
	if pathCalled {
		t.Error("openPathFunc must not be called for a -s pin (never mints)")
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called for a -s pin (never opens the picker)")
	}
}

func TestOpenCommand_BareSessionAttach_WithCommand_UsageError(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{names: []string{"dev"}},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	sessionCalled := false
	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, _ string) error {
		sessionCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "dev", "-e", "claude"})
	err := rootCmd.Execute()

	if err == nil {
		t.Fatal("expected usage error, got nil")
	}
	want := "a command (-e/--) can only run in a newly-created session, not an existing one"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if _, ok := errors.AsType[*UsageError](err); !ok {
		t.Errorf("expected *UsageError (exit 2), got %T", err)
	}
	if sessionCalled {
		t.Error("openSessionFunc must not be called: no attach may happen when a command targets an existing session")
	}
}

func TestOpenCommand_BareSessionAttach_WithDashDashCommand_UsageError(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{names: []string{"dev"}},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	sessionCalled := false
	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, _ string) error {
		sessionCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "dev", "--", "claude"})
	err := rootCmd.Execute()

	if err == nil {
		t.Fatal("expected usage error, got nil")
	}
	want := "a command (-e/--) can only run in a newly-created session, not an existing one"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if _, ok := errors.AsType[*UsageError](err); !ok {
		t.Errorf("expected *UsageError (exit 2), got %T", err)
	}
	if sessionCalled {
		t.Error("openSessionFunc must not be called: no attach may happen when a command targets an existing session")
	}
}

func TestOpenCommand_SessionPin_WithCommand_UsageError(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{names: []string{"dev"}},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	sessionCalled := false
	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, _ string) error {
		sessionCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-s", "dev", "-e", "claude"})
	err := rootCmd.Execute()

	if err == nil {
		t.Fatal("expected usage error, got nil")
	}
	want := "a command (-e/--) can only run in a newly-created session, not an existing one"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if _, ok := errors.AsType[*UsageError](err); !ok {
		t.Errorf("expected *UsageError (exit 2), got %T", err)
	}
	if sessionCalled {
		t.Error("openSessionFunc must not be called: no attach may happen when a command targets a -s pinned session")
	}
}

func TestOpenCommand_SessionPin_Glob_HardFailsNoFirstMatch(t *testing.T) {
	// Under `go test` the multi-target gate is inert (the test binary's argv
	// holds no "open" token), so a glob-bearing -s reaches ResolveSessionPin
	// directly — where it must hard-fail loudly rather than attach the first
	// match. Glob fan-out is the burst's job alone.
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{names: []string{"api-1", "api-2"}},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	attached := false
	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, _ string) error {
		attached = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-s", "api-*"})
	err := rootCmd.Execute()

	if err == nil {
		t.Fatal("expected hard-fail error for a glob-bearing -s value at the single-pin, got nil")
	}
	if want := "No session found: api-*"; err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if attached {
		t.Error("openSessionFunc must not be called — a multi-match glob must not collapse to the first match")
	}
}

func TestOpenCommand_SessionPin_Miss_HardFailsNoPicker(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{names: []string{"web-abc"}},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	pathCalled := false
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error {
		pathCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-s", "api"})
	err := rootCmd.Execute()

	if err == nil {
		t.Fatal("expected hard-fail error for a -s miss, got nil")
	}
	want := "No session found: api"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called on a -s miss")
	}
	if pathCalled {
		t.Error("openPathFunc must not be called on a -s miss")
	}
	if _, ok := errors.AsType[*UsageError](err); ok {
		t.Error("-s miss error must be a plain error, not a *UsageError")
	}
}

func TestOpenCommand_SessionPin_EmitsNoResolveLine(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{names: []string{"dev"}},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, _ string) error { return nil })

	sink := logtest.Install(t)

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-s", "dev"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if recs := sink.Records().Matching("resolve", "resolved"); len(recs) != 0 {
		t.Fatalf("expected no resolve records for a -s pin, got %d", len(recs))
	}
}

func TestOpenCommand_PathPin_Mints_NoPicker(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	dir := t.TempDir()

	var mintedPath string
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, path string, _ []string) error {
		mintedPath = path
		return nil
	})

	sessionCalled := false
	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, _ string) error {
		sessionCalled = true
		return nil
	})

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-p", dir})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if mintedPath != dir {
		t.Errorf("openPathFunc minted %q, want %q", mintedPath, dir)
	}
	if sessionCalled {
		t.Error("openSessionFunc must not be called for a -p pin (never attaches)")
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called for a -p pin (never opens the picker)")
	}
}

func TestOpenCommand_PathPin_GlobNamedDir_Mints(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	tmp := t.TempDir()
	globDir := filepath.Join(tmp, "foo[1]")
	if err := os.Mkdir(globDir, 0o755); err != nil {
		t.Fatalf("failed to create glob-named dir: %v", err)
	}

	var mintedPath string
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, path string, _ []string) error {
		mintedPath = path
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-p", globDir})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if mintedPath != globDir {
		t.Errorf("openPathFunc minted %q, want %q", mintedPath, globDir)
	}
}

func TestOpenCommand_PathPin_Miss_HardFailsNoPicker(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	missDir := filepath.Join(t.TempDir(), "does-not-exist")

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	pathCalled := false
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error {
		pathCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-p", missDir})
	err := rootCmd.Execute()

	if err == nil {
		t.Fatal("expected hard-fail error for a -p miss, got nil")
	}
	want := "Directory not found: " + missDir
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called on a -p miss")
	}
	if pathCalled {
		t.Error("openPathFunc must not be called on a -p miss (never mints)")
	}
	if _, ok := errors.AsType[*UsageError](err); ok {
		t.Error("-p miss error must be a plain error, not a *UsageError")
	}
}

func TestOpenCommand_PathPin_ThreadsCommandIntoMint(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	dir := t.TempDir()

	var gotPath string
	var gotCommand []string
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, path string, command []string) error {
		gotPath = path
		gotCommand = command
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-p", dir, "-e", "claude"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotPath != dir {
		t.Errorf("minted path = %q, want %q", gotPath, dir)
	}
	wantCmd := []string{"claude"}
	if !slices.Equal(gotCommand, wantCmd) {
		t.Errorf("threaded command = %v, want %v", gotCommand, wantCmd)
	}
}

func TestOpenCommand_PathPin_EmitsNoResolveLine(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	dir := t.TempDir()

	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error { return nil })

	sink := logtest.Install(t)

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-p", dir})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if recs := sink.Records().Matching("resolve", "resolved"); len(recs) != 0 {
		t.Fatalf("expected no resolve records for a -p pin, got %d", len(recs))
	}
}

func TestOpenCommand_AliasPin_Mints_NoPicker(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	dir := t.TempDir()

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{names: []string{"myapp"}},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{"myapp": dir}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{dir: true}},
	})

	var mintedPath string
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, path string, _ []string) error {
		mintedPath = path
		return nil
	})

	sessionCalled := false
	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, _ string) error {
		sessionCalled = true
		return nil
	})

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-a", "myapp"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if mintedPath != dir {
		t.Errorf("openPathFunc minted %q, want %q", mintedPath, dir)
	}
	if sessionCalled {
		t.Error("openSessionFunc must not be called for a -a pin (bypasses the shadowing session, never attaches)")
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called for a -a pin (never opens the picker)")
	}
}

func TestOpenCommand_AliasPin_UnknownKey_HardFailsNoPicker(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{"known": "/code/known"}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	pathCalled := false
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error {
		pathCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-a", "nope"})
	err := rootCmd.Execute()

	if err == nil {
		t.Fatal("expected hard-fail error for a -a unknown key, got nil")
	}
	want := "No alias found: nope"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called on a -a unknown-key miss")
	}
	if pathCalled {
		t.Error("openPathFunc must not be called on a -a unknown-key miss")
	}
	if _, ok := errors.AsType[*UsageError](err); ok {
		t.Error("-a unknown-key error must be a plain error, not a *UsageError")
	}
}

func TestOpenCommand_AliasPin_ThreadsCommandIntoMint(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	dir := t.TempDir()

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{"myapp": dir}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{dir: true}},
	})

	var gotPath string
	var gotCommand []string
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, path string, command []string) error {
		gotPath = path
		gotCommand = command
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-a", "myapp", "-e", "claude"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotPath != dir {
		t.Errorf("minted path = %q, want %q", gotPath, dir)
	}
	wantCmd := []string{"claude"}
	if !slices.Equal(gotCommand, wantCmd) {
		t.Errorf("threaded command = %v, want %v", gotCommand, wantCmd)
	}
}

func TestOpenCommand_AliasPin_EmitsNoResolveLine(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	dir := t.TempDir()

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{"myapp": dir}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{dir: true}},
	})

	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error { return nil })

	sink := logtest.Install(t)

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-a", "myapp"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if recs := sink.Records().Matching("resolve", "resolved"); len(recs) != 0 {
		t.Fatalf("expected no resolve records for a -a pin, got %d", len(recs))
	}
}

func TestOpenCommand_ZoxidePin_Mints_NoPicker(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	dir := t.TempDir()

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{result: dir},
		DirValidator:  &testDirValidator{existing: map[string]bool{dir: true}},
	})

	var mintedPath string
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, path string, _ []string) error {
		mintedPath = path
		return nil
	})

	sessionCalled := false
	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, _ string) error {
		sessionCalled = true
		return nil
	})

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-z", "proj"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if mintedPath != dir {
		t.Errorf("openPathFunc minted %q, want %q", mintedPath, dir)
	}
	if sessionCalled {
		t.Error("openSessionFunc must not be called for a -z pin (never attaches)")
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called for a -z pin (never opens the picker)")
	}
}

func TestOpenCommand_ZoxidePin_NotInstalled_ErrorsNoPicker(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrZoxideNotInstalled},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	pathCalled := false
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error {
		pathCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-z", "proj"})
	err := rootCmd.Execute()

	if err == nil {
		t.Fatal("expected an error when zoxide is not installed, got nil")
	}
	if !errors.Is(err, resolver.ErrZoxideNotInstalled) {
		t.Fatalf("expected ErrZoxideNotInstalled, got %v", err)
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called when zoxide is not installed")
	}
	if pathCalled {
		t.Error("openPathFunc must not be called when zoxide is not installed")
	}
}

func TestOpenCommand_ZoxidePin_NoMatch_HardFailsNoPicker(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	pathCalled := false
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error {
		pathCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-z", "nope"})
	err := rootCmd.Execute()

	if err == nil {
		t.Fatal("expected hard-fail error for a -z no-match, got nil")
	}
	want := "No zoxide match for: nope"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called on a -z no-match")
	}
	if pathCalled {
		t.Error("openPathFunc must not be called on a -z no-match")
	}
	if _, ok := errors.AsType[*UsageError](err); ok {
		t.Error("-z no-match error must be a plain error, not a *UsageError")
	}
}

func TestOpenCommand_ZoxidePin_ThreadsCommandIntoMint(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	dir := t.TempDir()

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{result: dir},
		DirValidator:  &testDirValidator{existing: map[string]bool{dir: true}},
	})

	var gotPath string
	var gotCommand []string
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, path string, command []string) error {
		gotPath = path
		gotCommand = command
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-z", "proj", "-e", "claude"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotPath != dir {
		t.Errorf("minted path = %q, want %q", gotPath, dir)
	}
	wantCmd := []string{"claude"}
	if !slices.Equal(gotCommand, wantCmd) {
		t.Errorf("threaded command = %v, want %v", gotCommand, wantCmd)
	}
}

func TestOpenCommand_ZoxidePin_EmitsNoResolveLine(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	dir := t.TempDir()

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{result: dir},
		DirValidator:  &testDirValidator{existing: map[string]bool{dir: true}},
	})

	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error { return nil })

	sink := logtest.Install(t)

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-z", "proj"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if recs := sink.Records().Matching("resolve", "resolved"); len(recs) != 0 {
		t.Fatalf("expected no resolve records for a -z pin, got %d", len(recs))
	}
}

func newTestOpenCmd() (*cobra.Command, *cobra.Command) {
	child := &cobra.Command{
		Use:  "open",
		Args: cobra.ArbitraryArgs,
	}
	child.Flags().StringP("exec", "e", "", "command to execute in the new session")

	root := &cobra.Command{Use: "portal", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(child)

	return root, child
}

func TestParseCommandArgs(t *testing.T) {
	tests := []struct {
		name         string
		args         []string // args to set on the root command (e.g. ["open", "-e", "claude"])
		wantCmd      []string
		wantDest     string
		wantErr      string
		wantUsageErr bool
	}{
		{
			name:     "no flags produces nil command",
			args:     []string{"open"},
			wantCmd:  nil,
			wantDest: "",
		},
		{
			name:     "destination only produces nil command",
			args:     []string{"open", "myproject"},
			wantCmd:  nil,
			wantDest: "myproject",
		},
		{
			name:     "parses -e flag into command slice",
			args:     []string{"open", "-e", "claude"},
			wantCmd:  []string{"claude"},
			wantDest: "",
		},
		{
			name:     "parses --exec flag into command slice",
			args:     []string{"open", "--exec", "claude"},
			wantCmd:  []string{"claude"},
			wantDest: "",
		},
		{
			name:     "destination parsed correctly with -e flag",
			args:     []string{"open", "-e", "claude", "myproject"},
			wantCmd:  []string{"claude"},
			wantDest: "myproject",
		},
		{
			name:     "parses -- args into command slice",
			args:     []string{"open", "--", "claude", "--resume"},
			wantCmd:  []string{"claude", "--resume"},
			wantDest: "",
		},
		{
			name:     "destination parsed correctly with -- syntax",
			args:     []string{"open", "myproject", "--", "claude", "--resume", "--model", "opus"},
			wantCmd:  []string{"claude", "--resume", "--model", "opus"},
			wantDest: "myproject",
		},
		{
			name:         "-e with empty string produces exit code 2",
			args:         []string{"open", "-e", ""},
			wantErr:      "-e/--exec value must not be empty",
			wantUsageErr: true,
		},
		{
			name:         "-- with no arguments produces exit code 2",
			args:         []string{"open", "--"},
			wantErr:      "no command specified after --",
			wantUsageErr: true,
		},
		{
			name:         "both -e and -- produces exit code 2",
			args:         []string{"open", "-e", "vim", "--", "claude", "--resume"},
			wantErr:      "cannot use both -e/--exec and -- to specify a command",
			wantUsageErr: true,
		},
		{
			name:         "-- with destination but no command args produces exit code 2",
			args:         []string{"open", "myproject", "--"},
			wantErr:      "no command specified after --",
			wantUsageErr: true,
		},
		{
			name:         "both -e and -- with multiple targets produces exit code 2",
			args:         []string{"open", "api", "web", "-e", "vim", "--", "claude"},
			wantErr:      "cannot use both -e/--exec and -- to specify a command",
			wantUsageErr: true,
		},
		{
			name:         "-e empty with multiple targets produces exit code 2",
			args:         []string{"open", "api", "web", "-e", ""},
			wantErr:      "-e/--exec value must not be empty",
			wantUsageErr: true,
		},
		{
			name:         "-- with multiple targets but no command args produces exit code 2",
			args:         []string{"open", "api", "web", "--"},
			wantErr:      "no command specified after --",
			wantUsageErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, child := newTestOpenCmd()

			var gotCmd []string
			var gotDest string
			var gotErr error

			child.RunE = func(cmd *cobra.Command, args []string) error {
				c, d, err := parseCommandArgs(cmd, args)
				gotCmd = c
				gotDest = d
				gotErr = err
				return err
			}

			root.SetArgs(tt.args)
			err := root.Execute()

			if tt.wantErr != "" {
				if gotErr == nil && err == nil {
					t.Fatalf("expected error %q, got nil", tt.wantErr)
				}
				errMsg := ""
				if gotErr != nil {
					errMsg = gotErr.Error()
				} else {
					errMsg = err.Error()
				}
				if errMsg != tt.wantErr {
					t.Errorf("error = %q, want %q", errMsg, tt.wantErr)
				}
				if tt.wantUsageErr {
					checkErr := gotErr
					if checkErr == nil {
						checkErr = err
					}
					if _, ok := errors.AsType[*UsageError](checkErr); !ok {
						t.Errorf("expected UsageError for exit code 2, got %T", checkErr)
					}
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotErr != nil {
				t.Fatalf("unexpected parse error: %v", gotErr)
			}

			if tt.wantCmd == nil {
				if gotCmd != nil {
					t.Errorf("command = %v, want nil", gotCmd)
				}
			} else {
				if len(gotCmd) != len(tt.wantCmd) {
					t.Fatalf("command = %v, want %v", gotCmd, tt.wantCmd)
				}
				for i, arg := range gotCmd {
					if arg != tt.wantCmd[i] {
						t.Errorf("command[%d] = %q, want %q", i, arg, tt.wantCmd[i])
					}
				}
			}

			if gotDest != tt.wantDest {
				t.Errorf("destination = %q, want %q", gotDest, tt.wantDest)
			}
		})
	}
}

type stubProjectStore struct {
	projects []project.Project
}

func (s *stubProjectStore) Load() (project.Catalog, error) {
	return project.Catalog{Projects: s.projects}, nil
}
func (s *stubProjectStore) CleanStale() ([]project.Project, error) {
	return s.projects, nil
}
func (s *stubProjectStore) Remove(_, _ string) error { return nil }

type stubSessionKiller struct{}

func (s *stubSessionKiller) KillSession(_ string) error { return nil }

type stubSessionLabeller struct{}

func (s *stubSessionLabeller) SetLabel(_, _ string) error { return nil }

type stubTUISessionCreator struct{}

func (s *stubTUISessionCreator) CreateFromDir(_ string, _ []string) (string, error) {
	return "stub-session", nil
}

type stubProjectEditor struct{}

func (s *stubProjectEditor) Rename(_, _, _ string) error { return nil }

func (s *stubProjectEditor) SetExistingGroup(_, _, _ string) (project.GroupChange, error) {
	return project.GroupChange{}, nil
}

func (s *stubProjectEditor) SetNewGroup(_, _, _ string) (project.GroupChange, error) {
	return project.GroupChange{}, nil
}

func (s *stubProjectEditor) ClearGroup(_, _ string) (project.GroupChange, error) {
	return project.GroupChange{}, nil
}

type stubAliasEditor struct {
	aliases map[string]string
}

func (s *stubAliasEditor) Load() (map[string]string, error) {
	result := make(map[string]string)
	maps.Copy(result, s.aliases)
	return result, nil
}
func (s *stubAliasEditor) SetAndSave(name, path, _ string) error {
	if s.aliases == nil {
		s.aliases = make(map[string]string)
	}
	s.aliases[name] = path
	return nil
}
func (s *stubAliasEditor) DeleteNaming(name, _ string, _ func(string) bool) (string, error) {
	delete(s.aliases, name)
	return "", nil
}

func testPickerDeps() tui.Deps {
	return tui.Deps{
		Lister:       fakePickerLister(),
		Killer:       &stubSessionKiller{},
		Labeller:     &stubSessionLabeller{},
		ProjectStore: &stubProjectStore{},
		Creator:      &stubTUISessionCreator{},
		CWD:          "/home/user",
	}
}

func TestBuildTUIModel(t *testing.T) {
	t.Run("no command and no filter creates default model", func(t *testing.T) {
		deps := testPickerDeps()

		m := buildTUIModel(deps, pickerLanding{}, nil)

		if m.Selected() != "" {
			t.Errorf("Selected() = %q, want empty", m.Selected())
		}
		if m.InitialFilter() != "" {
			t.Errorf("InitialFilter() = %q, want empty", m.InitialFilter())
		}
		if m.StartingSession() {
			t.Error("StartingSession() = true, want false")
		}
		if m.CurrentSession() != "" {
			t.Errorf("CurrentSession() = %q, want empty", m.CurrentSession())
		}
		if m.ActivePage() != tui.PageSessions {
			t.Errorf("ActivePage() = %d, want PageSessions (0)", m.ActivePage())
		}
	})

	t.Run("a command opens it on the new-session card", func(t *testing.T) {
		deps := testPickerDeps()

		m := buildTUIModel(deps, pickerLanding{}, []string{"claude"})

		if !m.StartingSession() {
			t.Error("StartingSession() = false, want true")
		}
		if m.ActivePage() != tui.PageSessions {
			t.Errorf("ActivePage() = %d, want PageSessions", m.ActivePage())
		}
		wantCmd := []string{"claude"}
		gotCmd := m.Command()
		if len(gotCmd) != len(wantCmd) {
			t.Fatalf("Command() = %v, want %v", gotCmd, wantCmd)
		}
		for i, arg := range gotCmd {
			if arg != wantCmd[i] {
				t.Errorf("Command()[%d] = %q, want %q", i, arg, wantCmd[i])
			}
		}
	})

	t.Run("filter creates model with initial filter", func(t *testing.T) {
		deps := testPickerDeps()

		m := buildTUIModel(deps, pickerLanding{filter: "myapp"}, nil)

		if m.InitialFilter() != "myapp" {
			t.Errorf("InitialFilter() = %q, want %q", m.InitialFilter(), "myapp")
		}
		if m.StartingSession() {
			t.Error("StartingSession() = true, want false")
		}
	})

	t.Run("a command and a filter open it on the card with the filter typed", func(t *testing.T) {
		deps := testPickerDeps()

		m := buildTUIModel(deps, pickerLanding{filter: "myapp"}, []string{"claude"})

		sized, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		if view := ansi.Strip(sized.View().Content); m.InitialFilter() != "" || !strings.Contains(view, "/ myapp") {
			t.Errorf("InitialFilter() = %q, want the filter typed in the card:\n%s", m.InitialFilter(), view)
		}
		if !m.StartingSession() {
			t.Error("StartingSession() = false, want true")
		}
		if m.ActivePage() != tui.PageSessions {
			t.Errorf("ActivePage() = %d, want PageSessions", m.ActivePage())
		}
	})

	t.Run("the current session name passes to the model", func(t *testing.T) {
		deps := testPickerDeps()
		deps.CurrentSession = "my-session"

		m := buildTUIModel(deps, pickerLanding{}, nil)

		if m.CurrentSession() != "my-session" {
			t.Errorf("CurrentSession() = %q, want %q", m.CurrentSession(), "my-session")
		}
	})

	t.Run("cwd wired correctly", func(t *testing.T) {
		deps := testPickerDeps()
		deps.CWD = "/home/user/projects"

		m := buildTUIModel(deps, pickerLanding{}, nil)

		if m.CWD() != "/home/user/projects" {
			t.Errorf("CWD() = %q, want %q", m.CWD(), "/home/user/projects")
		}
	})

	t.Run("project and alias editors wired enables a project's card", func(t *testing.T) {
		projects := []project.Project{
			{Path: "/code/portal", Name: "portal"},
		}
		deps := testPickerDeps()
		deps.ProjectStore = &stubProjectStore{projects: projects}
		deps.ProjectEditor = &stubProjectEditor{}
		deps.AliasEditor = &stubAliasEditor{aliases: map[string]string{}}

		m := buildTUIModel(deps, pickerLanding{}, nil)

		var model tea.Model = m
		// Build arms the first-paint gate, so View renders a blank frame until OSC
		// 11 detection resolves. Deliver the reply as the live program does, or the
		// asserted content is never painted.
		model, _ = model.Update(tea.BackgroundColorMsg{Color: color.RGBA{R: 0x0b, G: 0x0c, B: 0x14, A: 0xff}})
		model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		model, _ = model.Update(tui.SessionsMsg{Sessions: []tui.Session{{Name: "portal-a1b2", Dir: "/code/portal"}}})
		model, _ = model.Update(tui.ProjectsLoadedMsg{Projects: projects})

		model, _ = model.Update(tea.KeyPressMsg{Code: 'e', Text: "e"})

		view := model.View().Content
		if !strings.Contains(view, "Edit project") {
			t.Errorf("e opened no card with the editors wired:\n%s", view)
		}
	})
}

func TestBuildTUIModel_Bootstrapping(t *testing.T) {
	t.Run("bootstrapping starts on loading page", func(t *testing.T) {
		deps := testPickerDeps()
		deps.ProgressReceiver = idleBootstrap

		m := buildTUIModel(deps, pickerLanding{}, nil)

		if m.ActivePage() != tui.PageLoading {
			t.Errorf("ActivePage() = %d, want PageLoading (%d)", m.ActivePage(), tui.PageLoading)
		}
		if !m.Bootstrapping() {
			t.Error("Bootstrapping() = false, want true")
		}
	})

	t.Run("not bootstrapping starts on the list", func(t *testing.T) {
		deps := testPickerDeps()

		m := buildTUIModel(deps, pickerLanding{}, nil)

		if m.ActivePage() != tui.PageSessions {
			t.Errorf("ActivePage() = %d, want PageSessions (%d)", m.ActivePage(), tui.PageSessions)
		}
		if m.Bootstrapping() {
			t.Error("Bootstrapping() = true, want false")
		}
	})

	t.Run("by default starts on the list", func(t *testing.T) {
		deps := testPickerDeps()

		m := buildTUIModel(deps, pickerLanding{}, nil)

		if m.ActivePage() != tui.PageSessions {
			t.Errorf("ActivePage() = %d, want PageSessions (%d)", m.ActivePage(), tui.PageSessions)
		}
	})

	t.Run("bootstrapping preserves other options", func(t *testing.T) {
		deps := testPickerDeps()
		deps.CurrentSession = "dev"
		deps.ProgressReceiver = idleBootstrap

		m := buildTUIModel(deps, pickerLanding{}, nil)

		if !m.Bootstrapping() {
			t.Error("Bootstrapping() = false, want true")
		}
		if m.CurrentSession() != "dev" {
			t.Errorf("CurrentSession() = %q, want %q", m.CurrentSession(), "dev")
		}
	})
}

func TestProcessTUIResult(t *testing.T) {
	t.Run("clean exit without selection returns nil", func(t *testing.T) {
		m := tui.New(fakePickerLister())
		connector := &mockSessionConnector{}

		err := processTUIResult(m, connector)

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if connector.connectedTo != "" {
			t.Errorf("connector should not be called on clean exit, but was called with %q", connector.connectedTo)
		}
	})

	t.Run("selected session name forwarded to connector", func(t *testing.T) {
		sessions := []tui.Session{
			{Name: "dev"},
		}
		m := tui.NewModelWithSessions(sessions)
		updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		m = updated.(tui.Model)
		updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(tui.Model)

		connector := &mockSessionConnector{}

		err := processTUIResult(m, connector)

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if connector.connectedTo != "dev" {
			t.Errorf("connector called with %q, want %q", connector.connectedTo, "dev")
		}
	})
}

func TestOpenCommand_TotalMiss_HardFails(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "blog"})
	err := rootCmd.Execute()

	if err == nil {
		t.Fatal("expected hard-fail error for total miss, got nil")
	}
	want := "nothing resolved for 'blog' — try -f blog"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called on a total miss")
	}
	if _, ok := errors.AsType[*UsageError](err); ok {
		t.Error("miss error must be a plain error, not a *UsageError")
	}
}

func TestOpenCommand_ResolveLog_SessionHit(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{names: []string{"dev"}},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, _ string) error { return nil })

	sink := logtest.Install(t)

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "dev"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	r := sink.Records().Matching("resolve", "resolved").Only(t, "resolve resolved record")
	if r.Level != slog.LevelInfo {
		t.Errorf("resolve record level = %v, want INFO", r.Level)
	}
	assertResolveAttr(t, r, "target", "dev")
	assertResolveAttr(t, r, "domain", "session")
	assertResolveAttr(t, r, "resolved_path", "dev")
}

func TestOpenCommand_ResolveLog_ZoxideMint(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{result: "/Users/leo/Code/blog"},
		DirValidator:  &testDirValidator{existing: map[string]bool{"/Users/leo/Code/blog": true}},
	})

	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error { return nil })

	sink := logtest.Install(t)

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "blog"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	r := sink.Records().Matching("resolve", "resolved").Only(t, "resolve resolved record")
	if r.Level != slog.LevelInfo {
		t.Errorf("resolve record level = %v, want INFO", r.Level)
	}
	assertResolveAttr(t, r, "target", "blog")
	assertResolveAttr(t, r, "domain", "zoxide")
	assertResolveAttr(t, r, "resolved_path", "/Users/leo/Code/blog")
}

func TestOpenCommand_ResolveLog_Miss(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	sink := logtest.Install(t)

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "blog"})
	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected hard-fail error for total miss, got nil")
	}
	want := "nothing resolved for 'blog' — try -f blog"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}

	r := sink.Records().Matching("resolve", "resolved").Only(t, "resolve resolved record")
	if r.Level != slog.LevelInfo {
		t.Errorf("resolve record level = %v, want INFO", r.Level)
	}
	assertResolveAttr(t, r, "target", "blog")
	assertResolveAttr(t, r, "domain", "miss")
	assertResolveAttr(t, r, "resolved_path", "")
}

func TestOpenCommand_ResolveLog_GlobEmitsNoLine(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{names: []string{"dev-1", "dev-2"}},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	withFuncSeam(t, &runOpenBurstFunc, func(_ *cobra.Command, _ []spawn.Surface, _ []resolver.QueryResult, _ []string) error { return nil })

	withFuncSeam(t, &openRawArgs, func() []string { return []string{"portal", "open", "dev*"} })

	sink := logtest.Install(t)

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "dev*"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if recs := sink.Records().Matching("resolve", "resolved"); len(recs) != 0 {
		t.Fatalf("expected no resolve records for a glob target, got %d", len(recs))
	}
}

func TestEmitResolveDecision_Helper(t *testing.T) {
	t.Run("non-glob target emits exactly one resolve line", func(t *testing.T) {
		sink := logtest.Install(t)

		emitResolveDecision("dev", &resolver.SessionResult{Name: "dev", Domain: "session"})

		rec := sink.Records().Matching("resolve", "resolved").Only(t, "resolve resolved record")
		if rec.Level != slog.LevelInfo {
			t.Errorf("resolve record level = %v, want INFO", rec.Level)
		}
		assertResolveAttr(t, rec, "target", "dev")
		assertResolveAttr(t, rec, "domain", "session")
		assertResolveAttr(t, rec, "resolved_path", "dev")
	})

	t.Run("glob target emits no line (gate lives in the helper)", func(t *testing.T) {
		sink := logtest.Install(t)

		emitResolveDecision("dev*", &resolver.SessionResult{Name: "dev-1", Domain: "glob"})

		if recs := sink.Records().Matching("resolve", "resolved"); len(recs) != 0 {
			t.Fatalf("expected no resolve records for a glob target, got %d", len(recs))
		}
	})
}

func TestOpenCommand_BareProjectName_MintsNeverAttaches(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{names: []string{"api-x7Kd9a"}},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{"api": "/Users/leo/Code/api"}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{"/Users/leo/Code/api": true}},
	})

	var mintedPath string
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, path string, _ []string) error {
		mintedPath = path
		return nil
	})

	sessionCalled := false
	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, _ string) error {
		sessionCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "api"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if mintedPath != "/Users/leo/Code/api" {
		t.Errorf("openPathFunc minted %q, want %q", mintedPath, "/Users/leo/Code/api")
	}
	if sessionCalled {
		t.Error("openSessionFunc must not be called for a bare project name (no reattach)")
	}
}

func TestOpenCommand_CommandThreadsIntoMintedTarget(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	withOpenDeps(t, OpenDeps{
		SessionLister: &testSessionLister{},
		AliasLookup:   &testAliasLookup{aliases: map[string]string{"api": "/Users/leo/Code/api"}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{"/Users/leo/Code/api": true}},
	})

	var gotPath string
	var gotCommand []string
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, path string, command []string) error {
		gotPath = path
		gotCommand = command
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "api", "--", "vim", "."})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotPath != "/Users/leo/Code/api" {
		t.Errorf("minted path = %q, want %q", gotPath, "/Users/leo/Code/api")
	}
	wantCmd := []string{"vim", "."}
	if !slices.Equal(gotCommand, wantCmd) {
		t.Errorf("threaded command = %v, want %v", gotCommand, wantCmd)
	}
}

type recordingFilterLister struct {
	names  []string
	called bool
}

func (r *recordingFilterLister) ListSessionNames() ([]string, error) {
	r.called = true
	return r.names, nil
}

func TestOpenCommand_Filter_OpensPickerPrefilteredAndSkipsResolution(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	lister := &recordingFilterLister{}
	withOpenDeps(t, OpenDeps{
		SessionLister: lister,
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	var gotLanding pickerLanding
	var gotCommand []string
	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, landing pickerLanding, command []string) error {
		tuiCalled = true
		gotLanding = landing
		gotCommand = command
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-f", "blog"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !tuiCalled {
		t.Fatal("openTUIFunc must be called for -f")
	}
	if got, want := shapeOfLanding(gotLanding), (landingShape{filter: "blog"}); got != want {
		t.Errorf("landing = %+v, want %+v", got, want)
	}
	if gotCommand != nil {
		t.Errorf("command = %v, want nil", gotCommand)
	}
	if lister.called {
		t.Error("query resolver must not be consulted for a -f invocation (resolution skipped)")
	}
}

func TestOpenCommand_Filter_WithPositionalTarget_UsageError(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	lister := &recordingFilterLister{}
	withOpenDeps(t, OpenDeps{
		SessionLister: lister,
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-f", "blog", "api"})
	err := rootCmd.Execute()

	if err == nil {
		t.Fatal("expected usage error, got nil")
	}
	want := "cannot use -f/--filter with a target or a domain pin (-s/-p/-z/-a)"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if _, ok := errors.AsType[*UsageError](err); !ok {
		t.Errorf("expected *UsageError (exit 2), got %T", err)
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called when -f conflicts with a positional target")
	}
	if lister.called {
		t.Error("query resolver must not be consulted on a -f/target conflict")
	}
}

func TestOpenCommand_Filter_WithPin_UsageError(t *testing.T) {
	cases := []struct {
		name string
		flag string
		val  string
	}{
		{"session pin", "-s", "api"},
		{"path pin", "-p", "~/Code/api"},
		{"zoxide pin", "-z", "api"},
		{"alias pin", "-a", "api"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

			lister := &recordingFilterLister{}
			withOpenDeps(t, OpenDeps{
				SessionLister: lister,
				AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
				Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
				DirValidator:  &testDirValidator{existing: map[string]bool{}},
			})

			tuiCalled := false
			withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
				tuiCalled = true
				return nil
			})

			sessionCalled := false
			withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, _ string) error {
				sessionCalled = true
				return nil
			})

			pathCalled := false
			withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error {
				pathCalled = true
				return nil
			})

			resetRootCmd()
			rootCmd.SetArgs([]string{"open", "-f", "blog", tc.flag, tc.val})
			err := rootCmd.Execute()

			if err == nil {
				t.Fatal("expected usage error, got nil")
			}
			want := "cannot use -f/--filter with a target or a domain pin (-s/-p/-z/-a)"
			if err.Error() != want {
				t.Errorf("error = %q, want %q", err.Error(), want)
			}
			if _, ok := errors.AsType[*UsageError](err); !ok {
				t.Errorf("expected *UsageError (exit 2), got %T", err)
			}
			if tuiCalled {
				t.Error("openTUIFunc must not be called when -f conflicts with a pin")
			}
			if sessionCalled || pathCalled {
				t.Error("no resolution outcome (attach/mint) may fire on a -f/pin conflict")
			}
			if lister.called {
				t.Error("query resolver must not be consulted on a -f/pin conflict")
			}
		})
	}
}

func TestOpenCommand_Filter_WithMultiplePins_UsageError(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	lister := &recordingFilterLister{}
	withOpenDeps(t, OpenDeps{
		SessionLister: lister,
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-f", "blog", "-s", "api", "-p", "~/Code/new"})
	err := rootCmd.Execute()

	if err == nil {
		t.Fatal("expected usage error, got nil")
	}
	want := "cannot use -f/--filter with a target or a domain pin (-s/-p/-z/-a)"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if _, ok := errors.AsType[*UsageError](err); !ok {
		t.Errorf("expected *UsageError (exit 2), got %T", err)
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called when -f conflicts with pins")
	}
	if lister.called {
		t.Error("query resolver must not be consulted on a -f/pins conflict")
	}
}

func TestOpenCommand_Filter_EmptyValue_UsageError(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, _ pickerLanding, _ []string) error {
		tuiCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-f", ""})
	err := rootCmd.Execute()

	if err == nil {
		t.Fatal("expected usage error, got nil")
	}
	want := "-f/--filter value must not be empty"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if _, ok := errors.AsType[*UsageError](err); !ok {
		t.Errorf("expected *UsageError (exit 2), got %T", err)
	}
	if tuiCalled {
		t.Error("openTUIFunc must not be called for an empty -f value")
	}
}

func TestOpenCommand_NoArgs_NoFilter_LaunchesPicker(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	var gotLanding pickerLanding
	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, landing pickerLanding, _ []string) error {
		tuiCalled = true
		gotLanding = landing
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !tuiCalled {
		t.Fatal("openTUIFunc must be called for no-arg open")
	}
	if got := shapeOfLanding(gotLanding); got != (landingShape{}) {
		t.Errorf("landing = %+v, want the zero landing", got)
	}
}

func TestOpenCommand_CommandNoTarget_ExecFlag_OpensProjectsPicker(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	lister := &recordingFilterLister{}
	withOpenDeps(t, OpenDeps{
		SessionLister: lister,
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	var gotLanding pickerLanding
	var gotCommand []string
	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, landing pickerLanding, command []string) error {
		tuiCalled = true
		gotLanding = landing
		gotCommand = command
		return nil
	})

	sessionCalled := false
	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, _ string) error {
		sessionCalled = true
		return nil
	})

	pathCalled := false
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error {
		pathCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-e", "claude"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("open -e <cmd> with no target must NOT be a usage error, got: %v", err)
	}

	if !tuiCalled {
		t.Fatal("openTUIFunc must be called for a command with no target (the picker on its new-session card)")
	}
	if got := shapeOfLanding(gotLanding); got != (landingShape{}) {
		t.Errorf("landing = %+v, want the zero landing", got)
	}
	wantCmd := []string{"claude"}
	if !slices.Equal(gotCommand, wantCmd) {
		t.Errorf("command = %v, want %v (handed to the picker)", gotCommand, wantCmd)
	}
	if sessionCalled || pathCalled {
		t.Error("no resolution outcome (attach/mint) may fire on the no-target command path — the command-on-attach guard must not run")
	}
	if lister.called {
		t.Error("query resolver must not be consulted on the no-target command path (resolution skipped)")
	}
}

func TestOpenCommand_CommandNoTarget_DashDash_OpensProjectsPicker(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	lister := &recordingFilterLister{}
	withOpenDeps(t, OpenDeps{
		SessionLister: lister,
		AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
		Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
		DirValidator:  &testDirValidator{existing: map[string]bool{}},
	})

	var gotLanding pickerLanding
	var gotCommand []string
	tuiCalled := false
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, landing pickerLanding, command []string) error {
		tuiCalled = true
		gotLanding = landing
		gotCommand = command
		return nil
	})

	sessionCalled := false
	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, _ string) error {
		sessionCalled = true
		return nil
	})

	pathCalled := false
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, _ string, _ []string) error {
		pathCalled = true
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "--", "claude"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("open -- <cmd> with no target must NOT be a usage error, got: %v", err)
	}

	if !tuiCalled {
		t.Fatal("openTUIFunc must be called for a -- command with no target (the picker on its new-session card)")
	}
	if got := shapeOfLanding(gotLanding); got != (landingShape{}) {
		t.Errorf("landing = %+v, want the zero landing", got)
	}
	wantCmd := []string{"claude"}
	if !slices.Equal(gotCommand, wantCmd) {
		t.Errorf("command = %v, want %v (handed to the picker)", gotCommand, wantCmd)
	}
	if sessionCalled || pathCalled {
		t.Error("no resolution outcome (attach/mint) may fire on the no-target command path — the command-on-attach guard must not run")
	}
	if lister.called {
		t.Error("query resolver must not be consulted on the no-target command path (resolution skipped)")
	}
}

func TestOpenCommand_Filter_ThreadsCommandToPicker(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	var gotLanding pickerLanding
	var gotCommand []string
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, landing pickerLanding, command []string) error {
		gotLanding = landing
		gotCommand = command
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-f", "web", "-e", "claude"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got, want := shapeOfLanding(gotLanding), (landingShape{filter: "web"}); got != want {
		t.Errorf("landing = %+v, want %+v", got, want)
	}
	wantCmd := []string{"claude"}
	if !slices.Equal(gotCommand, wantCmd) {
		t.Errorf("command = %v, want %v", gotCommand, wantCmd)
	}
}

func TestOpenCommand_Filter_ThreadsDashDashCommandToPicker(t *testing.T) {
	withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})

	var gotLanding pickerLanding
	var gotCommand []string
	withFuncSeam(t, &openTUIFunc, func(_ *cobra.Command, landing pickerLanding, command []string) error {
		gotLanding = landing
		gotCommand = command
		return nil
	})

	resetRootCmd()
	rootCmd.SetArgs([]string{"open", "-f", "web", "--", "claude"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got, want := shapeOfLanding(gotLanding), (landingShape{filter: "web"}); got != want {
		t.Errorf("landing = %+v, want %+v", got, want)
	}
	wantCmd := []string{"claude"}
	if !slices.Equal(gotCommand, wantCmd) {
		t.Errorf("command = %v, want %v", gotCommand, wantCmd)
	}
}

func assertResolveAttr(t *testing.T, rec logtest.Record, key, want string) {
	t.Helper()
	if got := rec.AttrString(t, key); got != want {
		t.Errorf("resolve record %q = %q, want %q", key, got, want)
	}
}

// Mirrors the production handler's closed process-lifecycle message set.
var lifecycleBypassMessages = map[string]bool{
	"start": true,
	"exit":  true,
	"exec":  true,
	"panic": true,
}

// Models the production WARN gate plus the lifecycle bypass, without exporting
// the production handler. It gates, then forwards whatever survives to a
// logtest.Sink: the gate is the part a Sink cannot model, since a Sink admits
// every level. log.For binds the component attr through WithAttrs rather than
// putting it on the record, so the gate must remember its accumulated attrs to
// see it.
type warnBypassHandler struct {
	inner slog.Handler
	attrs []slog.Attr
}

func newWARNBypassHandler() (*warnBypassHandler, *logtest.Sink) {
	sink := &logtest.Sink{}
	return &warnBypassHandler{inner: sink}, sink
}

// Mirrors the production coarse INFO-floor pre-gate, so an INFO lifecycle
// record reaches Handle instead of being dropped by slog.
func (h *warnBypassHandler) Enabled(_ context.Context, level slog.Level) bool {
	floor := min(slog.LevelInfo, slog.LevelWarn)
	return level >= floor
}

func (h *warnBypassHandler) Handle(ctx context.Context, r slog.Record) error {
	bypass := h.component(r) == "process" && lifecycleBypassMessages[r.Message]
	if !bypass && r.Level < slog.LevelWarn {
		return nil
	}
	return h.inner.Handle(ctx, r)
}

func (h *warnBypassHandler) component(r slog.Record) string {
	var found string
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "component" {
			found = a.Value.Resolve().String()
			return false
		}
		return true
	})
	if found != "" {
		return found
	}
	for _, a := range h.attrs {
		if a.Key == "component" {
			return a.Value.Resolve().String()
		}
	}
	return ""
}

func (h *warnBypassHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	merged := make([]slog.Attr, len(h.attrs)+len(attrs))
	copy(merged, h.attrs)
	copy(merged[len(h.attrs):], attrs)
	return &warnBypassHandler{inner: h.inner.WithAttrs(attrs), attrs: merged}
}

func (h *warnBypassHandler) WithGroup(string) slog.Handler { return h }

func TestExecMarker_VisibleAtWARN(t *testing.T) {
	// Not logtest.Install: the point of the test is the production level gate,
	// and a logtest.Sink admits every level. The gate forwards what survives
	// into the sink, so the records still read back through the Sink API.
	h, sink := newWARNBypassHandler()
	log.SetTestHandler(t, h)
	_, rec := stageAttach(t, "api-x7Kd9a")
	rec.answer(runResult{err: runner.ErrNoTerminal})

	if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
		t.Fatalf("openSession: %v", err)
	}

	r := sink.Records().Matching("process", "exec").Only(t, "process exec record")
	if target := r.AttrString(t, "target"); target != "zmx" {
		t.Errorf("target attr = %q, want %q", target, "zmx")
	}
}

type countingSessionLister struct {
	names []string
	calls int
}

func (c *countingSessionLister) ListSessionNames() ([]string, error) {
	c.calls++
	return c.names, nil
}

// A malformed --ack is a usage error ahead of resolution and any connect: a
// window that can't write its receipt must not open a session the burst then
// counts as failed.
func TestOpenCommand_Ack_MalformedIsAUsageError(t *testing.T) {
	for _, value := range []string{"notcolon", "b1:", ":t1", "", "../b1:t1", "b1:t1/x", "b-1:t1"} {
		t.Run(value, func(t *testing.T) {
			withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})
			lister := &countingSessionLister{names: []string{"dev"}}
			withOpenDeps(t, OpenDeps{
				SessionLister: lister,
				AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
				Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
				DirValidator:  &testDirValidator{existing: map[string]bool{"/tmp": true}},
			})
			withFuncSeam(t, &openSessionFunc, func(*cobra.Command, string) error {
				t.Error("open attached a session for a malformed --ack")
				return nil
			})

			resetRootCmd()
			rootCmd.SetArgs([]string{"open", "-s", "dev", "--ack", value})
			err := rootCmd.Execute()

			if usage, ok := errors.AsType[*UsageError](err); !ok || usage.Error() != "open: --ack must be <batch>:<token>" {
				t.Errorf("error = %v, want the --ack usage error", err)
			}
			if lister.calls != 0 {
				t.Errorf("sessions listed %d times, want none: --ack is refused before resolution", lister.calls)
			}
		})
	}
}

// A window a burst spawned names one surface: a line acking more than one
// would ack one and drop the rest.
func TestOpenCommand_Ack_BesideMoreThanOneTargetIsAUsageError(t *testing.T) {
	for name, argv := range map[string][]string{
		"two positionals":           {"dev", "api", "--ack", "b1:t1"},
		"two session pins":          {"-s", "dev", "-s", "api", "--ack", "b1:t1"},
		"a positional and a pin":    {"dev", "-s", "api", "--ack", "b1:t1"},
		"a pin and a glob":          {"-s", "dev", "-s", "a*", "--ack", "b1:t1"},
		"a positional, acked first": {"--ack", "b1:t1", "dev", "api"},
	} {
		t.Run(name, func(t *testing.T) {
			withBootstrapDeps(t, BootstrapDeps{Orchestrator: &nopRunner{}})
			lister := &countingSessionLister{names: []string{"dev", "api"}}
			withOpenDeps(t, OpenDeps{
				SessionLister: lister,
				AliasLookup:   &testAliasLookup{aliases: map[string]string{}},
				Zoxide:        &testZoxideQuerier{err: resolver.ErrNoMatch},
				DirValidator:  &testDirValidator{existing: map[string]bool{}},
			})
			withFuncSeam(t, &openRawArgs, func() []string { return append([]string{"portal", "open"}, argv...) })
			withFuncSeam(t, &openSessionFunc, func(*cobra.Command, string) error {
				t.Error("open attached a session for --ack beside more than one target")
				return nil
			})
			withFuncSeam(t, &runOpenBurstFunc, func(*cobra.Command, []spawn.Surface, []resolver.QueryResult, []string) error {
				t.Error("open burst for --ack beside more than one target")
				return nil
			})

			executeOpenExpectingUsage(t, "open: cannot use --ack with more than one target", argv...)

			if lister.calls != 0 {
				t.Errorf("sessions listed %d times, want none: the line is refused before resolution", lister.calls)
			}
		})
	}
}

func TestOpenCommand_Ack_FlagIsHidden(t *testing.T) {
	f := openCmd.Flags().Lookup("ack")
	if f == nil {
		t.Fatal("open command has no --ack flag")
	}
	if !f.Hidden {
		t.Error("--ack flag must be hidden (MarkHidden), but Hidden == false")
	}
}
