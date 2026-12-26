package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/hookinput"
	"github.com/leeovery/portal/internal/hookowner"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

var hooksLogger = log.For("hooks")

// handoverWait bounds the wait for a hook's input, which a program that hands
// nothing over may leave open: the program waits on its hook as it starts.
const handoverWait = 5 * time.Second

var errNothingHanded = fmt.Errorf("nothing was handed over within %s", handoverWait)

// readProcess is proctable.Read; tests stage a table of their own.
var readProcess = proctable.Read

// commandOwner judges which program a resume command belongs to.
func commandOwner() hookowner.Judge { return hookowner.Judge{Read: readProcess} }

// ranFromHook reports whether cmd, as Execute ran it, is a hook set a
// program's own start hook runs. A line refused before all its flags were read
// is told by its words.
func ranFromHook(cmd *cobra.Command) bool {
	if pathBelowRoot(cmd) != "hook set" {
		return false
	}
	if asked, err := cmd.Flags().GetBool(fromHookFlagName); err == nil && asked {
		return true
	}
	return !commandLineAccepted && slices.ContainsFunc(openRawArgs(), asksFromHook)
}

// asksFromHook reports whether arg is the flag a start hook's line has, in
// either of the ways it can be set.
func asksFromHook(arg string) bool {
	flag, value, given := strings.Cut(arg, "=")
	if flag != "--"+fromHookFlagName {
		return false
	}
	asked, err := strconv.ParseBool(value)
	return !given || err == nil && asked
}

// logNotHandedOver records why a start hook's hook set stored nothing, which
// is all it says of it.
func logNotHandedOver(err error) {
	level := hooksLogger.Warn
	if errors.Is(err, errNotInSession) || errors.Is(err, hookowner.ErrOwnerRunning) {
		level = hooksLogger.Info
	}
	level("set-skipped", "op", "set-skipped", "hook_key", currentName(), "error", err, "via", hooks.ViaCLI.String())
}

// setHandedOver stores, for the session this process runs in, the resume
// command registration makes of what a program's start hook hands over on
// input, as the program's own. It stores nothing it has a doubt of: a command
// under the wrong session, or in place of the session's own, loses a
// conversation.
func setHandedOver(ctx context.Context, input io.Reader, registration hooks.Registration) (err error) {
	defer panicAsError(&err)
	name := currentName()
	if name == "" {
		return errNotInSession
	}
	if registration.Command, err = handedOver(registration.Command, input); err != nil {
		return err
	}
	b, err := sessionBackend()
	if err != nil {
		return err
	}
	live, err := liveSessionAskedTwice(ctx, b, name)
	if err != nil {
		return err
	}
	owners := commandOwner()
	lineage, err := owners.Lineage(os.Getpid(), live.PID)
	if err != nil {
		return err
	}
	registration.Owner = lineage.Owner()
	return claimForHook(b, live, func(store *hooks.Store) error {
		held, err := store.Load(hooks.ViaCLI)
		if err != nil {
			return err
		}
		if err := owners.Replace(held[name][hooks.EventOnResume.String()], registration, live.Created); err != nil {
			return err
		}
		return registerHook(store, name, hooks.EventOnResume, registration, hooks.ViaCLI)
	})
}

// panicAsError, deferred, has a panic be err instead: a program may take its
// hook's exit code for a refusal.
func panicAsError(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("panicked: %v", r)
	}
}

// handedOver is command filled in from what comes on input within
// handoverWait. A read still waiting then is left to the process's end.
func handedOver(command string, input io.Reader) (string, error) {
	type filled struct {
		command string
		err     error
	}
	read := make(chan filled, 1)
	go func() {
		var f filled
		defer func() { read <- f }()
		defer panicAsError(&f.err)
		f.command, f.err = hookinput.Fill(command, input)
	}()
	select {
	case f := <-read:
		return f.command, f.err
	case <-time.After(handoverWait):
		return "", errNothingHanded
	}
}

// liveSessionAskedTwice is liveSession, asking again for a session that didn't
// answer: a loaded machine can keep one past a probe's ceiling, and the program
// won't hand its command over again until it next starts or clears.
func liveSessionAskedTwice(ctx context.Context, b backend.Backend, name string) (claimed, error) {
	s, err := b.Session(ctx, name)
	if errors.Is(err, backend.ErrTimeout) {
		_ = backend.Pause(ctx, backend.RecheckAfter)
		s, err = b.Session(ctx, name)
	}
	return claimable(tui.Session{Name: name}, s, err, noHookSet)
}
