package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

// resumingFlag pins a target to the session whose resume command has its word.
// The log withholds its value (log.Args), since such a command may hold a secret.
const resumingFlag = "resuming"

// WordError is a failure whose words give a word --resuming was given, for the
// user alone: LoggedFailure is what the log gets.
type WordError struct{ Err error }

func (e WordError) Error() string { return e.Err.Error() }

func (e WordError) Unwrap() error { return e.Err }

var errWordWithheld = fmt.Errorf("nothing found for a word given to --%s", resumingFlag)

// LoggedFailure is err as the log may hold it.
func LoggedFailure(err error) error {
	if _, ok := errors.AsType[WordError](err); ok {
		return errWordWithheld
	}
	return err
}

// withholdingWords is err, which quotes the values of targets, kept from the log
// where one of them was given to --resuming.
func withholdingWords(err error, targets []Target) error {
	if slices.ContainsFunc(targets, func(t Target) bool { return t.Domain == resolver.DomainResuming }) {
		return WordError{err}
	}
	return err
}

// validateResumingWord refuses an empty word, which a script's unset variable
// leaves, each time the flag is given.
func validateResumingWord(cmd *cobra.Command) error {
	word, _ := cmd.Flags().GetString(resumingFlag)
	last := cmd.Flags().Changed(resumingFlag) && word == ""
	if last || slices.Contains(orderedOpenTargets(openOwnArgs()), Target{Domain: resolver.DomainResuming}) {
		return NewUsageError(fmt.Sprintf("--%s value must not be empty", resumingFlag))
	}
	return nil
}

// resolveResumingPin is the resolver's pin, a miss worded for the user.
func resolveResumingPin(qr *resolver.QueryResolver, word string) (resolver.QueryResult, error) {
	result, err := qr.ResolveResumingPin(word)
	if errors.Is(err, resolver.ErrNoneResuming) {
		return nil, WordError{fmt.Errorf("No session found whose resume command has the word %s", word)} //nolint:staticcheck // user-facing message
	}
	return result, err
}

// resumingSessions reads the sessions list gives that have a resume command, in
// the order --resuming takes them.
type resumingSessions struct {
	ctx  context.Context
	list func() (shownIndex, []tui.Session, error)
}

// listForResuming lists the sessions afresh. An index that can't be read fails
// it, since nothing else tells what is asleep.
func listForResuming(ctx context.Context) func() (shownIndex, []tui.Session, error) {
	return func() (shownIndex, []tui.Session, error) {
		b, err := sessionBackend()
		if err != nil {
			return shownIndex{}, nil, err
		}
		live, err := userSessions(ctx, b)
		if err != nil {
			return shownIndex{}, nil, err
		}
		shown, err := readShownIndex()
		if err != nil {
			return shownIndex{}, nil, err
		}
		return shown, shown.runningAndAsleep(ctx, b, live), nil
	}
}

// Resumable puts the sessions that run before those asleep, each by the picker's
// most recent order.
func (r resumingSessions) Resumable() ([]resolver.Resumable, error) {
	store, err := loadHookStore()
	if err != nil {
		return nil, err
	}
	held, err := store.LoadStrict(hooks.ViaCLI)
	if err != nil {
		return nil, fmt.Errorf("read the resume commands: %w", err)
	}
	shown, sessions, err := r.list()
	if err != nil {
		return nil, err
	}
	sessions = slices.DeleteFunc(slices.Clone(sessions), func(s tui.Session) bool {
		return held[s.Name][hooks.EventOnResume.String()].Command == ""
	})
	slices.SortFunc(shown.doing(readAgents(), sessions), func(a, b tui.Session) int {
		return cmp.Or(asleepLast(a, b), tui.CompareRecent(a, b))
	})
	found := make([]resolver.Resumable, 0, len(sessions))
	for _, s := range sessions {
		found = append(found, resolver.Resumable{
			Name: s.Name, Asleep: s.Asleep, Command: held[s.Name][hooks.EventOnResume.String()].Command,
		})
	}
	return found, nil
}

func asleepLast(a, b tui.Session) int {
	switch {
	case a.Asleep == b.Asleep:
		return 0
	case a.Asleep:
		return 1
	}
	return -1
}

func (r resumingSessions) Ended(name string) bool {
	b, err := sessionBackend()
	if err != nil {
		return false
	}
	store, err := loadHookStore()
	if err != nil {
		return false
	}
	ended, err := commandOwner().EndedIn(b, store)(r.ctx, name)
	return err == nil && ended
}
