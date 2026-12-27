package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// searchFormPositionals returns, in argv order, the positionals carrying the
// search form. The scan stops at a `--` separator: the words after it are the
// trailing command's own, so a `/word` among them is that command's argument
// rather than a search over sessions.
func searchFormPositionals(cmd *cobra.Command, args []string) []string {
	var forms []string
	for _, arg := range preDashPositionals(cmd, args) {
		if resolver.IsSearchSigil(arg) {
			forms = append(forms, arg)
		}
	}
	return forms
}

// preDashPositionals returns the positionals a `--` separator, when present,
// leaves ahead of the trailing command's own words.
func preDashPositionals(cmd *cobra.Command, args []string) []string {
	if dash := cmd.ArgsLenAtDash(); dash >= 0 {
		return args[:dash]
	}
	return args
}

// completingPreDashPositional reports whether the word being completed is one
// the `--` separator leaves ahead of the trailing command's own — the bound
// preDashPositionals applies, so the completer offers a search form only where
// the parser would read one. The word being completed is the next positional,
// at index len(args).
//
// The `<=` is load-bearing and must not be tightened to `<`: cobra probe-parses
// the line with an appended `--` before it calls a completer, and pflag never
// resets its dash index between parses, so a line carrying no separator reports
// a dash index of len(args) rather than -1.
func completingPreDashPositional(cmd *cobra.Command, args []string) bool {
	dash := cmd.ArgsLenAtDash()
	return dash < 0 || len(args) <= dash
}

// pickerLanding is how the picker was reached: the filter text it opens with,
// or the search form that opened it. A search form declares the session domain,
// so the picker lands differently for it than for -f's text; a nil search is a
// picker no search form reached.
type pickerLanding struct {
	filter string
	search *tui.SearchForm
	// failed is why the attach that asked for it failed to do what was asked, for
	// the picker to tell.
	failed error
	// left is the session an attach that asked for the picker was of: the picker
	// opens with the highlight on it.
	left string
	// kill is the session the kill key asked to kill from inside it: the
	// picker opens on its kill prompt, whose Esc attaches it again.
	kill string
	// snooze is what a snooze key asked for from inside a session: the picker
	// opens and does it.
	snooze tui.SnoozeAsk
	// signpost is the session that left this terminal: the picker opens on the
	// screen saying where it is, whose Enter opens it here.
	signpost tui.Signpost
}

// validateOpenArgs refuses a search form beside anything else, a command scoped
// both ways or scoped emptily, and a filter beside a target or with no text. It
// runs as open's Args validator because each of those refusals is decided from
// the arguments alone, and cobra validates args before PersistentPreRunE — so a
// refused line bootstraps nothing, restores nothing and paints no frame.
//
// The refusals are tested in a fixed order, so a line colliding several ways
// always names the same one.
func validateOpenArgs(cmd *cobra.Command, args []string) error {
	if err := validateSearchFormCollisions(cmd, args); err != nil {
		return err
	}
	return validateCommandScopeAndFilter(cmd, args)
}

// validateSearchFormCollisions refuses a line carrying a search form beside
// anything else. A line carrying no search form collides with nothing here.
func validateSearchFormCollisions(cmd *cobra.Command, args []string) error {
	forms := searchFormPositionals(cmd, args)
	if len(forms) == 0 {
		return nil
	}

	switch {
	case len(forms) > 1:
		return NewUsageError("cannot use a /term search with another /term search")
	case len(preDashPositionals(cmd, args)) > 1:
		return NewUsageError("cannot use a /term search with another target")
	case cmd.ArgsLenAtDash() >= 0 || cmd.Flags().Changed("exec"):
		return NewUsageError("cannot use a /term search with a command (-e/--)")
	case cmd.Flags().Changed("filter"):
		return NewUsageError("cannot use a /term search with -f/--filter")
	case anyOpenDomainPin(cmd):
		return NewUsageError("cannot use a /term search with a domain pin (-s/-p/-z/-a)")
	case cmd.Flags().Changed("ack"):
		return NewUsageError("cannot use a /term search with --ack")
	}

	// The named arms above cover open's registered flags by hand, so each refusal
	// names what collided in its own words. This arm reads the rest of the rule
	// from the registration: reaching it means every named flag is unset, so any
	// flag the line still set is one no arm covers — a flag registered on open
	// after these arms were written is refused the day it is registered.
	if name := firstSetLocalFlag(cmd); name != "" {
		return NewUsageError(fmt.Sprintf("cannot use a /term search with --%s", name))
	}
	return nil
}

// firstSetLocalFlag returns the name of the first flag the line set among the
// command's own, and the empty string when it set none. Inherited persistent
// flags are outside the set: the rule exempts them. So is --cwd-file, which
// the x function puts on every line and which opens nothing.
//
// The walk is VisitAll filtered on Changed rather than Visit: pflag records what
// a line set on the flag set the value was parsed through, which is the command's
// own Flags() — LocalFlags() is a second set holding the same *pflag.Flag values,
// so Visit over it reports nothing while the shared Changed field is accurate.
// pflag visits lexically with no early exit, so the first name visited is kept.
func firstSetLocalFlag(cmd *cobra.Command) string {
	var first string
	cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
		if first == "" && f.Changed && f.Name != cwdFileFlag {
			first = f.Name
		}
	})
	return first
}

// validateCommandScopeAndFilter refuses the non-search collisions, through the
// same parse RunE takes the command and destination from, so the rules have one
// home.
func validateCommandScopeAndFilter(cmd *cobra.Command, args []string) error {
	_, destination, err := parseCommandArgs(cmd, args)
	if err != nil {
		return err
	}
	return validateFilterFlag(cmd, destination)
}

// searchCandidates returns the sessions a term is counted over: the user's
// sessions less the one the caller is in, which the picker omits too, as the
// picker shows them. unread is that what is recorded of them couldn't be.
func searchCandidates(ctx context.Context, b backend.Backend) (sessions []tui.Session, unread bool, err error) {
	live, err := userSessions(ctx, b)
	if err != nil {
		return nil, false, err
	}
	shown, indexErr := readShownIndex()
	return tui.PickerSessions(shown.runningAndAsleep(ctx, b, live), b.Current()), indexErr != nil, nil
}

// searchPlacesWait bounds how long a search asks the disk where the sessions
// live, which a dead mount would hold for good.
const searchPlacesWait = 2 * time.Second

// searchFinder finds sessions as the picker does. Projects that can't be read
// place none, as in the picker, which leaves what it finds in doubt.
var searchFinder = func(ctx context.Context) tui.Finder {
	finder := tui.Finder{Home: resolver.ProcessHome(), DirRunner: resolver.NewGitRunner(ctx), Within: searchPlacesWait}
	store, err := loadProjectStore()
	if err == nil {
		finder.Catalog, err = store.Load()
	}
	finder.Unread = err != nil
	return finder
}

// searchDecision classifies term against the session list: a single match is
// the session to attach; any other count, or one that what is still to be told of
// the sessions may change, is the zero Session and leaves the picker to it; and a failed
// enumeration is returned unchanged. It is a closure because the moment it runs
// differs by route — here, or from inside the picker, each of which brings back
// a match that is asleep and says in its own place why one can't be.
func searchDecision(ctx context.Context, b backend.Backend, term string) func() (tui.Session, error) {
	return func() (tui.Session, error) {
		sessions, unread, err := searchCandidates(ctx, b)
		if err != nil {
			return tui.Session{}, err
		}
		finder := searchFinder(ctx)
		finder.Unread = finder.Unread || unread
		if matches, settled := finder.Find(ctx, term, sessions); settled && len(matches) == 1 {
			return matches[0], nil
		}
		return tui.Session{}, nil
	}
}

// runSearchForm dispatches a search form by the number of sessions its term
// matches: exactly one attaches directly, any other count opens the picker
// pre-filtered by the term. A term-less form has nothing to count, so it opens
// the picker on the whole list without reading the session set at all.
//
// An invocation whose bootstrap runs in a goroutine behind the picker's loading
// page has no settled session list to count against yet — restore has not run — so
// it hands the count to the picker, which takes it once that bootstrap completes.
func runSearchForm(cmd *cobra.Command, term string) error {
	if term == "" {
		return openTUIFunc(cmd, pickerLanding{search: &tui.SearchForm{}}, nil)
	}

	b, err := attachingBackend()
	if err != nil {
		return err
	}
	landing := pickerLanding{search: &tui.SearchForm{Term: term}}

	if deferredBootstrapFromContext(cmd) != nil {
		landing.search.Decide = searchDecision(cmd.Context(), b, term)
		return openTUIFunc(cmd, landing, nil)
	}

	ctx := noticingWaits(cmd)
	match, err := searchDecision(ctx, b, term)()
	if err != nil {
		return err
	}
	if match.Name == "" {
		return openTUIFunc(cmd, landing, nil)
	}
	if match.Asleep {
		if err := bringBackShown(ctx, match); err != nil {
			return err
		}
	}
	return openSessionFunc(cmd, match.Name)
}
