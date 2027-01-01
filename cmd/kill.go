package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/snooze"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

var killCmd = &cobra.Command{
	Use:   "kill <session>",
	Short: "Kill a session, keeping it for 30 days in case it's wanted again",
	Long: `Kill a session, keeping it for 30 days in case it's wanted again.

It takes the session's exact name, running or asleep. What Portal saved of it, its
label, scrollback, folder and resume command, is kept for 30 days under Killed in
the picker, where its user can open it again. A window where Portal was attached to
it offers it back too. Nothing else brings it back: to every other command it is no
session.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		b, err := sessionBackend()
		if err != nil {
			return err
		}
		name := args[0]
		if name == b.Current() {
			defer catchHangUp()()
		}
		if err := killSession(noticingWaits(cmd), b, tui.Session{Name: name}, "cli", nil); err != nil {
			return err
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "Killed %s. It's under Killed in the picker for 30 days.\n", killedCalled(name))
		return err
	},
}

// killedCalled is the killed session name, called by the text its row shows.
func killedCalled(name string) string {
	shown, _ := readShownIndex()
	k, _ := shown.idx.LookupKilled(name)
	return cmp.Or(k.Entry.ShownLabel(), name)
}

// killSession kills the session s of b, for the surface via, and has it kept
// with the killed, unless refuse, when given, says why one that runs is to be
// left running. s asleep is one its user saw asleep: running since, it is left
// so. Told by its name alone, a session is whichever it is. One not running is
// judged again under bootstrap.lock, held until it is kept, so nothing brings it
// back meanwhile; ctx's progress emitter hears of a long wait for that. An error
// is worded for the user. Portal's own sessions are no session found, as every
// listing hides them: killing the saver would mark every saved session not
// running owed a restore.
func killSession(ctx context.Context, b backend.Backend, s tui.Session, via string, refuse func(live backend.Session) error) error {
	if backend.IsPortalOwned(s.Name) {
		return notKilled(s, backend.ErrNoSuchSession)
	}
	dir, err := state.EnsureDir()
	if err != nil {
		return leftAsItIs(s, err)
	}
	cfg, err := snoozeConfig(b, dir, via)
	if err != nil {
		return leftAsItIs(s, err)
	}
	cfg.Refuse = refuse
	k := &killing{b: b, dir: dir, s: s, by: snooze.New(cfg)}
	err = k.run(ctx)
	if err == nil {
		return nil
	}
	if left, ok := errors.AsType[leftRunningError](err); ok {
		return left
	}
	if !errors.Is(err, backend.ErrNoSuchSession) && !errors.Is(err, snooze.ErrKilled) {
		indexLogger.Warn("kill failed", "op", "kill", "session", s.Name, "error", err, "via", via)
	}
	return notKilled(k.s, err)
}

// killing is one kill of a session of b.
type killing struct {
	b   backend.Backend
	dir string
	// s is the session as its user saw it, and asleep once it is found not to run.
	s  tui.Session
	by snooze.Snoozer
}

// errWoken is a session taken for asleep that runs.
var errWoken = errors.New("it has woken up")

// run is the kill. Of its errors ErrNoSuchSession, but for a name held under another
// spelling, is that no session of the name runs and nothing is saved of one.
func (k *killing) run(ctx context.Context) error {
	if k.s.Asleep {
		return k.asleep(ctx)
	}
	// One brought back as bootstrap.lock was waited for is killed as any running one
	// is.
	for range 2 {
		err := k.by.Kill(ctx, k.s.Name)
		if namesNone(err) {
			return backend.ErrNoSuchSession
		}
		if !notRunning(err) {
			return err
		}
		k.s.Asleep = true
		if err = k.asleep(ctx); !errors.Is(err, errWoken) {
			return err
		}
		k.s.Asleep = false
	}
	return errWoken
}

// namesNone reports whether err refused a name as one no session can have. One
// refused as a name no restore could make is a session's that runs.
func namesNone(err error) bool {
	return errors.Is(err, state.ErrUnsafeName) || errors.Is(err, backend.ErrInvalidName) && !errors.Is(err, sessionindex.ErrNameRefused)
}

// asleep has the session kept with the killed, unless it runs.
func (k *killing) asleep(ctx context.Context) error {
	release, err := holdBootstrapLock(ctx, k.dir)
	if err != nil {
		return err
	}
	defer release()
	switch _, err := k.b.Session(ctx, k.s.Name); {
	case err == nil:
		return errWoken
	case !notRunning(err):
		return err
	}
	return k.by.KillAsleep(ctx, k.s.Name)
}

// goneAlreadyError is a session with nothing left of it to kill, no session found to
// all but whoever sees it there still.
type goneAlreadyError struct {
	error
	// killed is that it is with the killed, where nothing is saved of any other.
	killed bool
}

// notKilled words err, which kept the session s from being kept with the killed,
// for the user: whether it may yet end, has ended with nothing kept, sleeps or
// runs still.
func notKilled(s tui.Session, err error) error {
	called := s.DisplayName()
	switch {
	// Asked before anything of why, which it wraps: the kill has been sent.
	case errors.Is(err, snooze.ErrUnconfirmed):
		return notEndedYet(called, err)
	case errors.Is(err, snooze.ErrKilled), errors.Is(err, backend.ErrNoSuchSession) && !heldUnderAnotherSpelling(err):
		gone, _ := sessionGoneError(called, backend.ErrNoSuchSession)
		return goneAlreadyError{error: gone, killed: errors.Is(err, snooze.ErrKilled)}
	case errors.Is(err, snooze.ErrReopened):
		return fmt.Errorf("%s was opened again as it was killed, and is running.", called) //nolint:staticcheck // user-facing message
	case errors.Is(err, snooze.ErrNothingSaved):
		return fmt.Errorf("Killed %s, but %w, so it can't be opened again.", called, snooze.ErrNothingSaved) //nolint:staticcheck // user-facing message
	case errors.Is(err, snooze.ErrUnkept):
		return fmt.Errorf("%s isn't running, but %w. It's asleep.", called, err) //nolint:staticcheck // user-facing message
	case errors.Is(err, errBeingEnded):
		return fmt.Errorf("%s is being snoozed or killed already.", called) //nolint:staticcheck // user-facing message
	case errors.Is(err, errWoken):
		return fmt.Errorf("didn't kill %s: %w", called, errWoken)
	case s.Asleep:
		if fault, ok := sessionFault(called, err, "it was left as it is"); ok {
			return fault
		}
		return leftAsItIs(s, err)
	}
	return leftRunning(called, err)
}

// notEndedYet words err, of a session told to end that was still there after, and
// may end yet.
func notEndedYet(called string, err error) error {
	why, then := "", "It'll be asleep if it does."
	if errors.Is(err, backend.ErrTimeout) {
		why = "isn't answering, so it "
	}
	if errors.Is(err, snooze.ErrNothingSaved) {
		then = "Nothing was saved of it, so it can't be opened again if it does."
	}
	return fmt.Errorf("%s %shasn't ended yet, and may still. %s", called, why, then) //nolint:staticcheck // user-facing message
}

// leftRunning words err, which left a session running, for all that can be told.
// One Portal could never make again, and so never kills, is the user's to end.
func leftRunning(called string, err error) error {
	switch {
	case heldUnderAnotherSpelling(err), errors.Is(err, zmx.ErrRefusing):
		fault, _ := sessionFault(called, err, "")
		return fault
	case errors.Is(err, sessionindex.ErrNoCreation):
		return fmt.Errorf("Couldn't kill %s: it doesn't say when it was made, so Portal could never restore it. %s", called, exitEndsIt) //nolint:staticcheck // user-facing message
	case errors.Is(err, sessionindex.ErrNameRefused):
		return fmt.Errorf("Couldn't kill %s: %w. %s", called, err, exitEndsIt) //nolint:staticcheck // user-facing message
	case errors.Is(err, snooze.ErrUntold):
		return fmt.Errorf("Couldn't kill %s: %w. Portal couldn't tell whether it's still running.", called, whyNotEnded(err)) //nolint:staticcheck // user-facing message
	}
	return fmt.Errorf("Couldn't kill %s: %w. It's still running.", called, whyNotEnded(err)) //nolint:staticcheck // user-facing message
}

const exitEndsIt = "It's still running. Type exit in it to end it."

// leftAsItIs words err, which kept s from being killed before anything was done
// to it, running or not.
func leftAsItIs(s tui.Session, err error) error {
	return fmt.Errorf("Couldn't kill %s: %w. It was left as it is.", s.DisplayName(), err) //nolint:staticcheck // user-facing message
}

// notRunning reports whether err is the backend's refusal of a name no session
// holds, under it or another spelling.
func notRunning(err error) bool {
	return errors.Is(err, backend.ErrNoSuchSession) && !heldUnderAnotherSpelling(err)
}

// heldUnderAnotherSpelling reports whether err is the backend's refusal of a
// name it holds only under another spelling: that session lives.
func heldUnderAnotherSpelling(err error) bool {
	_, held := errors.AsType[*backend.HeldAsError](err)
	return held
}

// sessionFault words err as a failure of the session itself, called as the user
// knows it: gone, held under another spelling, refusing connections, or not
// answering, where unanswered says what that leaves. It reports whether err
// was one; any other failure is not the session's.
func sessionFault(called string, err error, unanswered string) (error, bool) {
	if gone, ok := sessionGoneError(called, err); ok {
		return gone, true
	}
	switch {
	// ErrRefusing wraps ErrTimeout, so it is asked first.
	case errors.Is(err, zmx.ErrRefusing):
		return fmt.Errorf("session %s refuses connections: %s", called, stillHeld), true
	case errors.Is(err, backend.ErrTimeout):
		return fmt.Errorf("session %s is not answering; %s", called, unanswered), true
	}
	return nil, false
}

// stillHeld words a session whose socket refuses connections while a zmx
// process may still hold it, for kill and doctor alike: a daemon with its
// listen backlog full refuses for a moment.
const stillHeld = "a zmx process may still hold it; try again in a moment"

// sessionGoneError words a refusal of the session called called as one the
// backend does not hold, naming the spelling it does hold where there is one,
// and reports whether err was such a refusal.
func sessionGoneError(called string, err error) (error, bool) {
	if held, ok := errors.AsType[*backend.HeldAsError](err); ok {
		return fmt.Errorf("No session found: %s; did you mean %s?", called, held.Held), true //nolint:staticcheck // user-facing message per spec
	}
	if errors.Is(err, backend.ErrNoSuchSession) {
		return fmt.Errorf("No session found: %s", called), true //nolint:staticcheck // user-facing message per spec
	}
	return nil, false
}

// pickerKiller kills from the picker as portal kill does, and deletes what it
// killed.
type pickerKiller struct {
	ctx context.Context
	b   backend.Backend
}

func (k pickerKiller) KillSession(s tui.Session, asked bool) error {
	refuse := func(live backend.Session) error {
		say := func(why, _ string) error {
			return fmt.Errorf("%s was left running: %s.", s.DisplayName(), why) //nolint:staticcheck // user-facing message
		}
		if live.Created.IsZero() {
			return leftRunningError{say(errNotAnswering.Error(), "")}
		}
		return leftAtWork(k.ctx, k.b, live, say)
	}
	if asked {
		refuse = nil
	}
	err := killSession(k.ctx, k.b, s, "tui", refuse)
	gone, ok := errors.AsType[goneAlreadyError](err)
	switch {
	case !ok:
		return err
	case gone.killed:
		return nil
	}
	return fmt.Errorf("%s had already ended, and %w.", s.DisplayName(), snooze.ErrNothingSaved) //nolint:staticcheck // user-facing message
}

// DeleteKilled forgets the killed session s, as it was killed then: one of its
// name killed since is another.
func (k pickerKiller) DeleteKilled(s tui.Session) error {
	dir, err := state.EnsureDir()
	if err == nil {
		err = updateSessionIndexLanding(dir, "tui", func(idx *sessionindex.Index) error {
			idx.DeleteKilled(s.Name, s.Killed)
			return nil
		}, func(outcome sessionindex.Outcome) error {
			forgetEntries(dir, outcome.Removed, "tui")
			return nil
		})
	}
	if err != nil {
		return fmt.Errorf("Couldn't delete %s: %w. It's still under Killed.", s.DisplayName(), err) //nolint:staticcheck // user-facing message
	}
	return nil
}

func init() {
	// kill takes exactly one positional, so there is nothing left to complete
	// once it is present.
	killCmd.ValidArgsFunction = func(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return completeSessionNames(toComplete)
	}

	rootCmd.AddCommand(killCmd)
}
