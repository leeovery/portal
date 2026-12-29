package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/leeovery/portal/cmd/bootstrap"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/session"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/shellquote"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var startCmd = &cobra.Command{
	Use:   "start [target…] [-- command…]",
	Short: "Get a session running in the background, leaving your terminal where it is",
	Long: `Get a session running in the background, leaving your terminal where it is.

A target is what portal open takes, found by the same rules: a session's name, or
a pattern in quotes, a path, an alias, or a zoxide query. A sleeping session is
brought back, a folder gets a new session, and a session already running is left
as it is. A new session starts at the root of its folder's git repository, or in
the folder itself outside one. With no target it makes one for this folder.

These say which kind of target it is, and try no other:
  -s, --session   a session, by its exact name or a pattern; never makes one
  -p, --path      a folder that exists; always makes a new session
  -a, --alias     an alias, or a pattern of them; always makes a new session
  -z, --zoxide    zoxide's best match; always makes a new session
      --resuming  the session whose resume command has this word in it; never
                  makes one
Each can be given again. Targets with no flag are started first, in turn, then
those of -s, of -p, of -a, of -z and of --resuming.

What follows -- is the command a new session runs, its arguments passed on as
they are. One argument alone is run as a line of shell. Your own shell reads it, or
/bin/sh where Portal can't quote for yours, as for nu. A variable for the command
goes in the command, as in -- env NAME=value program: don't count on the session
having yours. Never put a secret there, since other programs can read a command's
line: your profile sets it, or a file the program reads. When the command ends, its
session goes on in your shell.

It prints a line for each session, tab-separated: its name, its folder, and new,
brought back or already running. Each line is there once its session runs, so
what a target finds is printed even if another fails. A target that finds nothing
starts none of them. It exits 0 only if every session asked for is running.

A session starting a command is watched by a terminal of Portal's own that nobody
sees, so that a program such as a coding agent can say what it's doing with nobody
there. That takes until the program asks, at most 10 seconds.`,
	Example: `  portal start -s api-Rf4TmZ
  portal start -p ~/Code/api --label "api tests" -- npm test
  portal start 'api-*'`,
	Args: validateStartArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		cmd.SetContext(ctx)
		return runStart(cmd, startLineOf(cmd, args))
	},
}

// startPins are the flags that pin a target of start's to one domain, in the
// order their targets are started.
var startPins = []struct {
	flag, short string
	domain      resolver.Domain
	usage       string
}{
	{"session", "s", resolver.DomainSession, "the session of this exact `name`, or each a pattern matches; never makes one"},
	{"path", "p", resolver.DomainPath, "a new session for this `folder`, which must exist"},
	{"alias", "a", resolver.DomainAlias, "a new session where this `alias` points, or where each a pattern matches does"},
	{"zoxide", "z", resolver.DomainZoxide, "a new session for zoxide's best match for this `query`"},
	{resumingFlag, "", resolver.DomainResuming, "the session whose resume command has this `word`, whole; never makes one"},
}

const startLabelFlag = "label"

// startLine is a line of start as it was typed.
type startLine struct {
	targets []Target
	command []string
	label   string
}

// startLineOf reads a line validateStartArgs accepted. With no target it is a
// new session in the folder it is run in.
func startLineOf(cmd *cobra.Command, args []string) startLine {
	line := startLine{targets: startTargets(cmd, args)}
	if len(line.targets) == 0 {
		line.targets = []Target{{Value: ".", Domain: resolver.DomainPath}}
	}
	if dash := cmd.ArgsLenAtDash(); dash >= 0 {
		line.command = shellWords(args[dash:])
	}
	line.label, _ = cmd.Flags().GetString(startLabelFlag)
	return line
}

func startTargets(cmd *cobra.Command, args []string) []Target {
	var targets []Target
	for _, arg := range preDashPositionals(cmd, args) {
		targets = append(targets, Target{Value: arg, Domain: resolver.DomainBare})
	}
	for _, pin := range startPins {
		// GetStringArray would read one empty value as none given.
		values := cmd.Flags().Lookup(pin.flag).Value.(pflag.SliceValue)
		for _, value := range values.GetSlice() {
			targets = append(targets, Target{Value: value, Domain: pin.domain})
		}
	}
	return targets
}

// shellWords has the shell that runs a session's command read argv back as the
// arguments it is. A command that is one argument alone is a line of shell, as
// it is to open.
func shellWords(argv []string) []string {
	if len(argv) == 1 {
		return argv
	}
	return []string{shellquote.Line(session.LineShell(session.ShellFromEnv()), argv)}
}

// validateStartArgs refuses, before anything is bootstrapped, a line that names
// nothing it could start: a search, which only ever opens the picker, and an
// empty target, which a script's unset variable leaves and which must not start
// a session wherever the script happens to run.
func validateStartArgs(cmd *cobra.Command, args []string) error {
	for _, target := range startTargets(cmd, args) {
		switch {
		case strings.TrimSpace(target.Value) == "":
			return NewUsageError("a target is empty; with no target at all, portal start makes a session for this folder")
		case target.Domain == resolver.DomainBare && resolver.IsSearchSigil(target.Value):
			return NewUsageError(fmt.Sprintf("%s is a search, which only portal open does: start a session by name with -s, or a folder with -p %s", target.Value, shellquote.Readable([]string{target.Value})))
		}
	}
	if dash := cmd.ArgsLenAtDash(); dash >= 0 && strings.TrimSpace(strings.Join(args[dash:], "")) == "" {
		return NewUsageError("no command after --")
	}
	if !cmd.Flags().Changed(startLabelFlag) {
		return nil
	}
	label, _ := cmd.Flags().GetString(startLabelFlag)
	if strings.TrimSpace(label) == "" {
		return NewUsageError("--label is empty")
	}
	if err := sessionindex.CheckLabel(label); err != nil {
		return NewUsageError(err.Error())
	}
	return nil
}

// runStart resolves every target before it starts any, so a line with a mistake
// in it starts nothing, then starts each in turn. One that fails stops none
// after it, but for a zmx Portal can't use, which would fail them all, and is
// told after whatever failed before it.
func runStart(cmd *cobra.Command, line startLine) error {
	b, err := attachingBackend()
	if err != nil {
		return err
	}
	names, err := listNames(cmd.Context(), b)
	if err != nil {
		return err
	}
	qr, err := queryResolverOver(cmd.Context(), names, names)
	if err != nil {
		return err
	}
	found, err := resolveStart(qr.WithResuming(resumingSessions{ctx: cmd.Context(), list: names.listed}), line.targets)
	if err != nil {
		return fmt.Errorf("%w\nNothing was started. portal list --long shows every session by its exact name, for -s, and -p takes a folder.", err) //nolint:staticcheck // user-facing message
	}
	if err := refuseForNewAlone(found, line); err != nil {
		return err
	}

	s := &starter{cmd: cmd, backend: b, line: line, unseen: newUnseenTerminals(b)}
	// Last of all, so every session found is started before any is waited for.
	defer s.unseen.wait()
	var failed []error
	for _, result := range found {
		if ctx := cmd.Context(); ctx.Err() != nil {
			return errors.Join(append(failed, fmt.Errorf("stopped before every session was started: %w", context.Cause(ctx)))...)
		}
		err := s.start(result)
		if fatal := createFatal(err); fatal != nil {
			return bootstrap.NewFatal(errors.Join(append(failed, fatal)...).Error(), err)
		}
		if err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// listedNames is the user's sessions by name, as one listing had them, for every
// target of a line to resolve against. The resolver takes sessions it can't read
// for none, and would go on to make a new session from one's name.
type listedNames struct {
	running, asleep []string
	sessions        []tui.Session
	shown           shownIndex
}

func listNames(ctx context.Context, b backend.Backend) (listedNames, error) {
	live, err := userSessions(ctx, b)
	if err != nil {
		return listedNames{}, err
	}
	shown, err := readShownIndex()
	if err != nil {
		return listedNames{}, err
	}
	names := listedNames{sessions: shown.all(ctx, b, live), shown: shown}
	for _, s := range names.sessions {
		if s.Asleep {
			names.asleep = append(names.asleep, s.Name)
		} else {
			names.running = append(names.running, s.Name)
		}
	}
	return names, nil
}

func (l listedNames) ListSessionNames() ([]string, error) { return l.running, nil }
func (l listedNames) IsKept(name string) (bool, error)    { return slices.Contains(l.asleep, name), nil }
func (l listedNames) KeptNames() ([]string, error)        { return l.asleep, nil }

func (l listedNames) listed() (shownIndex, []tui.Session, error) { return l.shown, l.sessions, nil }

// resolveStart is what targets resolve to, by the resolver open takes them
// through, each session once. Any that finds nothing fails them all, each saying
// what it found nothing for.
func resolveStart(qr *resolver.QueryResolver, targets []Target) ([]resolver.QueryResult, error) {
	var found []resolver.QueryResult
	var missed []error
	named := map[string]bool{}
	for _, target := range targets {
		results, err := resolveStartTarget(qr, target)
		if err != nil {
			missed = append(missed, err)
		}
		for _, result := range results {
			if name := sessionFound(result); name == "" || !named[name] {
				named[name] = true
				found = append(found, result)
			}
		}
	}
	return found, errors.Join(missed...)
}

func resolveStartTarget(qr *resolver.QueryResolver, target Target) ([]resolver.QueryResult, error) {
	if isMultiTarget([]Target{target}) {
		_, results, misses, err := resolveOpenSurfaces(qr, []Target{target})
		if len(misses) > 0 {
			err = fmt.Errorf("nothing matches %s", strings.Join(misses, ", "))
		}
		return results, err
	}
	resolve := (*resolver.QueryResolver).Resolve
	if target.Domain != resolver.DomainBare {
		resolve = pinResolvers[target.Domain.String()]
	}
	result, err := resolve(qr, target.Value)
	if err != nil {
		return nil, err
	}
	if target.Domain == resolver.DomainBare {
		emitResolveDecision(target.Value, result)
	}
	if _, miss := result.(*resolver.MissResult); miss {
		return nil, fmt.Errorf("nothing found for %s", target.Value)
	}
	return []resolver.QueryResult{result}, nil
}

// sessionFound is the session result is, running or asleep, empty for a folder.
func sessionFound(result resolver.QueryResult) string {
	switch r := result.(type) {
	case *resolver.SessionResult:
		return r.Name
	case *resolver.KeptResult:
		return r.Name
	}
	return ""
}

// refuseForNewAlone refuses what is for a new session alone, a command or a
// label, on a line that finds a session there already, and one label for several.
func refuseForNewAlone(found []resolver.QueryResult, line startLine) error {
	var given string
	switch {
	case line.label != "":
		given = "--label"
	case len(line.command) > 0:
		given = "a command after --"
	default:
		return nil
	}
	for _, result := range found {
		if name := sessionFound(result); name != "" {
			return NewUsageError(fmt.Sprintf("%s is for a new session, and %s is there already. Nothing was started: start it without, or give a folder with -p", given, name))
		}
	}
	if line.label != "" && len(found) > 1 {
		return NewUsageError(fmt.Sprintf("--label is for one new session, and this would make %d. Nothing was started: give each a line of its own", len(found)))
	}
	return nil
}

// What start says it did with a session: its last column.
const (
	startedNew     = "new"
	startedAgain   = "brought back"
	startedAlready = "already running"
)

// starter starts what one line of start asked for.
type starter struct {
	cmd     *cobra.Command
	backend backend.Backend
	line    startLine
	// unseen stands in for a user's terminal in each session that starts a
	// command.
	unseen *unseenTerminals
}

func (s *starter) start(result resolver.QueryResult) error {
	switch r := result.(type) {
	case *resolver.SessionResult:
		return s.already(r.Name)
	case *resolver.KeptResult:
		return s.bringBack(r.Name)
	case *resolver.PathResult:
		return s.make(r.Path)
	}
	return fmt.Errorf("unexpected resolution result: %T", result)
}

func (s *starter) say(name, folder, did string) error {
	_, err := fmt.Fprint(s.cmd.OutOrStdout(), tabbed(name, folder, did))
	return err
}

// already says that the session name runs, asking it only to read its folder.
// One that has gone to sleep since it was found is brought back.
func (s *starter) already(name string) error {
	live, err := s.backend.Session(s.cmd.Context(), name)
	if errors.Is(err, backend.ErrNoSuchSession) {
		if asleep, _ := resolverKept(s.cmd).IsKept(name); asleep {
			return s.bringBack(name)
		}
	}
	if err != nil {
		if fault, ok := sessionFault(name, err, "it was left as it is"); ok {
			return fault
		}
		return err
	}
	shown, _ := readShownIndex()
	return s.say(name, shownFolder(shown.show(live)), startedAlready)
}

// bringBack brings the asleep session name back. One that another command
// brought back first is running already, and one gone since it was found is no
// session found: a name that was a session's is never taken for a folder's.
func (s *starter) bringBack(name string) error {
	brought, err := broughtBack(noticingWaits(s.cmd), name, bringBackUnopened)
	switch {
	case err != nil:
		return err
	case brought == restore.NoLongerKept:
		gone, _ := sessionGoneError(name, backend.ErrNoSuchSession)
		return gone
	case brought == restore.AlreadyLive:
		return s.already(name)
	}
	if hasResumeCommand(name) {
		s.unseen.attach(s.cmd.Context(), name)
	}
	shown, _ := readShownIndex()
	entry, _ := shown.idx.Lookup(name)
	return s.say(name, shownFolder(asleepSession(entry)), startedAgain)
}

// bringBackUnopened is bringBack for a session nobody is opening.
var bringBackUnopened = func(ctx context.Context, name string) (restore.Brought, error) {
	return bringBackFor(ctx, name, true)
}

// hasResumeCommand reports whether the session name has a command to start as it
// is brought back. A store that can't be read may hold one.
func hasResumeCommand(name string) bool {
	store, err := loadHookStore()
	if err != nil {
		return true
	}
	onResume, err := store.LookupOnResume(name, hooks.ViaCLI)
	return err != nil || onResume.Found
}

// make makes a new session in the folder dir. A signal leaves it to finish: one
// cut short may have been made with nobody told its name.
func (s *starter) make(dir string) error {
	ctx := context.WithoutCancel(s.cmd.Context())
	store, err := loadFollowedProjects(ctx)
	if err != nil {
		return err
	}
	creator := newIndexingCreator(ctx, store, unopened(s.backend), "cli")
	creator.minter = creator.minter.InLoginShell()
	creator.label = s.line.label
	created, unrecorded, err := creator.create(dir, s.line.command)
	if err != nil {
		return fmt.Errorf("start a session in %s: %w", dir, err)
	}
	if len(s.line.command) > 0 {
		s.unseen.attach(s.cmd.Context(), created.Name)
	}
	err = s.say(created.Name, created.Dir, startedNew)
	if unrecorded != nil && s.line.label != "" {
		err = errors.Join(err, fmt.Errorf("%s is running, but without its label %q, which couldn't be saved: %w", created.Name, s.line.label, unrecorded))
	}
	return err
}

// shownFolder is the folder a session is listed with: the one Portal made it in,
// or else where its work was last seen.
func shownFolder(s tui.Session) string { return cmp.Or(s.Dir, s.Cwd) }

func init() {
	for _, pin := range startPins {
		startCmd.Flags().StringArrayP(pin.flag, pin.short, nil, pin.usage)
	}
	startCmd.Flags().String(startLabelFlag, "", "label the new session with this `text`")
	startCmd.ValidArgsFunction = func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if !completingPreDashPositional(cmd, args) {
			return nil, cobra.ShellCompDirectiveDefault
		}
		return completeSessionNames(toComplete)
	}
	_ = startCmd.RegisterFlagCompletionFunc("session", func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completeSessionNames(toComplete)
	})
	_ = startCmd.RegisterFlagCompletionFunc("alias", func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completeAliasKeys(toComplete)
	})
	_ = startCmd.RegisterFlagCompletionFunc(resumingFlag, cobra.NoFileCompletions)
	_ = startCmd.RegisterFlagCompletionFunc(startLabelFlag, cobra.NoFileCompletions)
	rootCmd.AddCommand(startCmd)
}
