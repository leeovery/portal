// Portal is the agent-aware session manager for your terminal, a Go CLI over zmx.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/leeovery/portal/cmd"
	"github.com/leeovery/portal/cmd/bootstrap"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/scratch"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/xdg"
)

// Test seams; production never reassigns them.
var (
	executeFunc            = cmd.Execute
	errOut       io.Writer = os.Stderr
	released               = cmd.Released
	checkScratch           = scratch.Check
)

func main() { os.Exit(start()) }

// start readies the process and runs the CLI, returning its exit code.
func start() int {
	// First of all: a refused build must have opened, made and moved nothing,
	// and what follows opens the log.
	if err := refusal(); err != nil {
		_, _ = fmt.Fprintln(errOut, err)
		return 2
	}

	// Before anything resolves a path, so every process this one starts
	// inherits the meaning a relative one has here. Its error is resolution's
	// own, which every later resolution of that variable reports.
	_ = xdg.AbsoluteEnv()

	// Must run before any other portal code so every logger routes through the
	// configured handler. Both errors are tolerated: logging must never block
	// startup, and an empty stateDir degrades Init to a stderr handler.
	stateDir, _ := state.Dir()
	processRole := log.ResolveProcessRole(os.Args[1:])
	_ = log.Init(stateDir, cmd.Version(), processRole)

	return run()
}

// refusal is why this build may not run here, nil when it may: a release runs
// anywhere, any other on scratch paths alone.
func refusal() error {
	if released() {
		return nil
	}
	return checkScratch()
}

// run executes the CLI, recovering a panic, and writes the process's one
// terminal marker: exit or panic. It deliberately never exits, leaving main to
// own process termination.
func run() (code int) {
	defer func() {
		if r := recover(); r != nil {
			log.Panicked(r)
			code = 2
		}
	}()

	err := executeFunc()
	if err != nil {
		code = classify(err)
	}
	log.Close(code, loggedFailure(err))
	return code
}

// loggedFailure is err as the exit marker carries it: nothing for one whose exit
// code alone answers, as current's outside a session is, one with no word of a
// resume command in it, and a fatal with the cause its message leaves out.
func loggedFailure(err error) error {
	if cmd.IsSilentExitError(err) {
		return nil
	}
	fatal, ok := errors.AsType[*bootstrap.FatalError](err)
	if !ok || fatal.Cause == nil || strings.Contains(err.Error(), fatal.Cause.Error()) {
		return cmd.LoggedFailure(err)
	}
	return fmt.Errorf("%w (%w)", err, fatal.Cause)
}

// classify maps an Execute error to a process exit code, printing it to stderr
// unless the error is one whose message has already been surfaced elsewhere.
func classify(err error) int {
	if _, ok := errors.AsType[*bootstrap.FatalError](err); ok {
		// Execute already wrote the user-facing message.
		return 1
	}

	if !cmd.IsSilentExitError(err) {
		// The final diagnostic sink: a write failure here has nowhere to go.
		_, _ = fmt.Fprintln(errOut, err)
	}

	if exit, ok := errors.AsType[*cmd.ExitCodeError](err); ok {
		return exit.Code
	}
	if _, ok := errors.AsType[*cmd.UsageError](err); ok {
		return 2
	}
	return 1
}
