package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

const snoozeForceFlag = "force"

var snoozeCmd = &cobra.Command{
	Use:   "snooze <session>…",
	Short: "Put sessions to sleep, to come back when they're opened or started",
	Long: `Put sessions to sleep, to come back when they're opened or started.

A session goes by its exact name or its exact label, never by part of one or by a
pattern. A label that several sessions share snoozes none of them. The session
this is run in sleeps only if you name it, and goes last.

A sleeping session keeps its name, label, scrollback, folder and resume command,
and nothing of it runs. One that is running a program is left running unless --force
is given, one suspended at its prompt included, and so is one Portal can't tell of:
the command can't ask first, as the picker does. A shell at its prompt is snoozed,
and so is an agent that is idle, waiting or asking, or was stopped by an error,
where nothing else runs beside it. A job left running in the background isn't
looked for.

It prints a line for each session, tab-separated: its name, and snoozed or
already asleep. Why one wasn't snoozed goes to standard error, and doesn't stop
the rest. It exits 0 only if every session named is asleep.`,
	Example: `  portal snooze api-Rf4TmZ web-x2Lq9b
  portal snooze "api tests" --force`,
	Args: func(_ *cobra.Command, args []string) error {
		if len(args) == 0 {
			return NewUsageError("name the sessions to snooze: portal list --long shows them")
		}
		if slices.ContainsFunc(args, func(arg string) bool { return strings.TrimSpace(arg) == "" }) {
			return NewUsageError("a session's name is empty")
		}
		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		force, _ := cmd.Flags().GetBool(snoozeForceFlag)
		return runSnooze(cmd, args, force)
	},
}

func runSnooze(cmd *cobra.Command, named []string, force bool) error {
	b, err := sessionBackend()
	if err != nil {
		return err
	}
	live, err := userSessions(cmd.Context(), b)
	if err != nil {
		return err
	}
	// Labels are the index's alone, so one that can't be read could take a label
	// two sessions share for one's.
	shown, err := readShownIndex()
	if err != nil {
		return err
	}
	sessions := shown.all(cmd.Context(), b, live)
	found, failed := sessionsNamed(sessions, named)
	// Its end hangs this up, so it goes last.
	if i := slices.IndexFunc(found, func(s tui.Session) bool { return s.Name == b.Current() }); i >= 0 {
		own := found[i]
		found = append(slices.Delete(found, i, i+1), own)
		defer catchHangUp()()
	}
	for _, s := range found {
		did, err := snoozeNamed(cmd.Context(), b, s, force)
		if err != nil {
			failed = append(failed, err)
			continue
		}
		if _, err := fmt.Fprint(cmd.OutOrStdout(), tabbed(s.Name, did)); err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// catchHangUp catches SIGHUP until release is called, for a command that ends the
// session it runs in: that end hangs the command up, with the snooze or the kill
// yet to settle.
func catchHangUp() (release func()) {
	hangUp := make(chan os.Signal, 1)
	signal.Notify(hangUp, syscall.SIGHUP)
	return func() { signal.Stop(hangUp) }
}

// sessionsNamed is the session of each of named, once each, in turn, and why for
// each that names none, or can't be told from another.
func sessionsNamed(sessions []tui.Session, named []string) (found []tui.Session, failed []error) {
	for _, name := range named {
		s, err := sessionNamed(sessions, name)
		if err != nil {
			failed = append(failed, err)
			continue
		}
		if !slices.ContainsFunc(found, func(f tui.Session) bool { return f.Name == s.Name }) {
			found = append(found, s)
		}
	}
	return found, failed
}

// sessionNamed is the one session of this exact name, or else of this exact
// label. A name comes first, whatever is labelled the same, since it is the one
// way to tell any two sessions apart.
func sessionNamed(sessions []tui.Session, name string) (tui.Session, error) {
	var labelled []tui.Session
	for _, s := range sessions {
		if s.Name == name {
			return s, nil
		}
		if s.Label != "" && s.Label == name {
			labelled = append(labelled, s)
		}
	}
	switch {
	case len(labelled) == 1:
		return labelled[0], nil
	case len(labelled) > 1:
		var names []string
		for _, s := range labelled {
			names = append(names, s.Name)
		}
		return tui.Session{}, fmt.Errorf("%d sessions are labelled %s, so none was snoozed: name one, %s", len(labelled), name, strings.Join(names, " or "))
	case resolver.HasGlobMeta(name):
		return tui.Session{}, fmt.Errorf("No session found: %s. A pattern isn't taken: name each session, as portal list --long shows them", name) //nolint:staticcheck // user-facing message
	}
	return tui.Session{}, fmt.Errorf("No session found: %s. It takes a session's exact name or label, as portal list --long shows them", name) //nolint:staticcheck // user-facing message
}

// snoozeNamed snoozes s and says what it did, unless that would cut anything short,
// or nothing can tell whether it would, and force isn't given.
func snoozeNamed(ctx context.Context, b backend.Backend, s tui.Session, force bool) (did string, err error) {
	if s.Asleep {
		return "already asleep", nil
	}
	refuse := func(live backend.Session) error {
		return leftAtWork(ctx, b, live, func(why, cost string) error {
			return fmt.Errorf("%s was left running: %s. --force snoozes it all the same%s", s.Name, why, cost)
		})
	}
	if force {
		refuse = nil
	}
	return "snoozed", snoozeShown(ctx, b, s, "cli", refuse)
}

// leftAtWork is why live, a session of b, is to be left running, in say's words of why
// and of what a snooze costs it, nil when it isn't. It is judged under the session's take lock, which a snooze may wait for
// while its program is given work, and by the session as read then: one the listing
// couldn't read in time shows no creation, so nothing its program says could be told
// for its own. One that can't be read whole can't be snoozed either, so --force isn't
// offered for it.
func leftAtWork(ctx context.Context, b backend.Backend, live backend.Session, say func(why, cost string) error) error {
	if live.Created.IsZero() || live.PID <= 0 {
		return errors.New("it doesn't say when it was made")
	}
	work, err := workIn(ctx, b, live)
	if work[0] == agents.NotAtWork {
		return nil
	}
	why, cost := whyLeftRunning(work[0])
	if err != nil {
		why = fmt.Sprintf("%s (%v)", why, err)
	}
	return leftRunningError{say(why, cost)}
}

// whyLeftRunning is what of work leaves a session running, and what a snooze costs
// it, where that isn't said already.
func whyLeftRunning(work agents.Work) (why, cost string) {
	switch {
	case work == agents.AtWork:
		return "its program is working", ", cutting that short"
	case work == agents.WorkUntold:
		return "nothing says whether its program is working", ""
	case work.Program == "":
		return "Portal can't tell what's running in it", ", ending that"
	case work.Suspended:
		return work.Program + " is suspended in it", ", ending that"
	}
	return work.Program + " is running in it", ", ending that"
}

func init() {
	snoozeCmd.Flags().Bool(snoozeForceFlag, false, "snooze a session whatever it is running")
	snoozeCmd.ValidArgsFunction = func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completeSessionNames(toComplete)
	}
	rootCmd.AddCommand(snoozeCmd)
}
