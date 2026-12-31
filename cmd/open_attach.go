package cmd

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/runnertoken"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

var attachLogger = log.For("attach")

// attachConnector attaches the terminal to a session through the attach
// runner, listed in the runner registry while it is attached, taking the
// session from every other terminal first. Each time the attach ends asking
// for the picker, it opens the plain picker with the highlight on the session, killing it
// when a kill key asked, snoozing it when a snooze key did, or on the
// signpost saying where it went, and attaches its pick; each time
// a switch ends it, it attaches the session switched to; until the picker is
// quit or an attach ends any other way. Inside a session it switches instead:
// through the registry when a runner's terminal leads the session.
type attachConnector struct {
	cmd     *cobra.Command
	backend backend.Backend
	execer  execer
	run     func(context.Context, runner.Config) (runner.Outcome, error)
	runners runnerRegistry
	// acked writes the receipt --ack asks for, once: as the first attach
	// begins, or just before an exec takes the attach's place.
	acked func()
	// takeWait bounds each take's wait for the session to have no other
	// client.
	takeWait time.Duration
	// left is the run's record of the directory of the last session left,
	// which every connector the run makes shares.
	left *leftDir
}

func newSessionConnector(cmd *cobra.Command, b backend.Backend) attachConnector {
	c := attachConnector{cmd: cmd, backend: b, execer: realExecer{}, run: runner.Run, runners: openRunners(), acked: ackOnce(cmd), takeWait: takeWait, left: leftDirOf(cmd)}
	if openDeps != nil && openDeps.Execer != nil {
		c.execer = openDeps.Execer
	}
	if openDeps != nil && openDeps.Runner != nil {
		c.run = openDeps.Runner
	}
	return c
}

// Connect attaches name, a session the command line named: one that can't be
// attached ends Portal with why, one that has ended worded as kill words it.
func (c attachConnector) Connect(name string) error {
	return c.connect(name, func(name string, listing runnerListing) (attachEnd, error) {
		out, err := c.attach(name, listing)
		if isStillAsleep(err) {
			return out, err
		}
		if gone, ok := sessionGoneError(name, err); ok {
			err = gone
		}
		return out, err
	})
}

// ConnectPick attaches name, a session picked in the picker, as every later
// session of the loop is attached (see attachOrPicker).
func (c attachConnector) ConnectPick(name string) error {
	return c.connect(name, c.attachOrPicker)
}

// connect attaches name through first, then loops while the picker or a
// switch follows each attach.
func (c attachConnector) connect(name string, first func(string, runnerListing) (attachEnd, error)) error {
	listing := c.runners.Listing(c.backend)
	defer listing.Close()
	out, err := first(name, listing)
	for err == nil {
		if out.Switch != "" {
			name = out.Switch
		} else if name, err = c.next(name, out, listing); err != nil || name == "" {
			return err
		}
		out, err = c.attachOrPicker(name, listing)
	}
	return err
}

// attachOrPicker attaches a session chosen from inside Portal: a pick, or the
// session a switch named. One that can't be attached for a fault of its own,
// as kill words them but by the text its row shows, or brought back, ends as a
// detach does, the picker following to show why. Any other failure is returned,
// as a first attach's is.
func (c attachConnector) attachOrPicker(name string, listing runnerListing) (attachEnd, error) {
	called := recordedSession(name).DisplayName() // What ends the session may take its entry.
	out, err := c.attach(name, listing)
	fault, ok := sessionFault(called, err, "nothing was opened")
	if isStillAsleep(err) {
		fault, ok = err, true
	}
	if ok {
		return attachEnd{Outcome: runner.Outcome{Action: attachkeys.Detach, Err: tui.FailureOf(name, fault)}}, nil
	}
	return out, err
}

// next is the session to attach after the attach of name ended with out
// other than by a switch: the picker's pick, the picker opening with the
// highlight on name, killing or snoozing it when a key asked to, and on name's
// signpost when it left this terminal. It is empty when Portal exits instead, with
// the error to exit with: as after the keys that end a session and go to the shell,
// unless the picker has to ask first. The runner is unlisted meanwhile.
func (c attachConnector) next(name string, out attachEnd, listing runnerListing) (string, error) {
	listing.Close()
	if !out.Picker() {
		return "", exitStatus(out.ExitCode)
	}
	ask := sessionAsk(name, out.Outcome)
	if ask.ToShell && c.endsUnasked(ask) {
		return "", nil
	}
	return reopenPickerFunc(c.cmd, c.backend, pickerLanding{left: name, failed: out.Err, ask: ask, signpost: out.lost})
}

// sessionAsk is what a key that ended the attach of name with out asks of it, nothing
// where none did, or the runner refused it.
func sessionAsk(name string, out runner.Outcome) tui.SessionAsk {
	if !out.AsksKill() && !out.AsksSnooze() {
		return tui.SessionAsk{}
	}
	toShell := out.Action == attachkeys.SnoozeToShell || out.Action == attachkeys.KillToShell
	return tui.SessionAsk{Session: name, Kill: out.AsksKill(), ToShell: toShell}
}

// endsUnasked snoozes or kills the session ask names with no picker up, for Portal to
// see through as it goes, and reports whether that left the picker nothing to ask: one
// gone already needs neither, and one that isn't answering is asked about.
func (c attachConnector) endsUnasked(ask tui.SessionAsk) bool {
	ctx := c.cmd.Context()
	s, live, err := pickerLister{ctx: ctx, b: c.backend}.ReadSession(ask.Session)
	if err != nil || !live {
		return err == nil
	}
	untold := untoldFailuresOf(c.cmd)
	untold.listen() // Its window closing would end that halfway.
	var begun bool
	untold.rest, begun = untold.rest.End(ask, s, pickerSnoozer{ctx: ctx, b: c.backend}, pickerKiller{ctx: ctx, b: c.backend})
	return begun
}

// attach attaches the session named name, brought back first when it has gone
// to sleep since it was found running: an attach that waits out a snooze of the
// session finds it ended, and kept. It is left asleep once the run's window has
// closed.
func (c attachConnector) attach(name string, listing runnerListing) (attachEnd, error) {
	out, err := c.attachRunning(name, listing)
	if !errors.Is(err, backend.ErrNoSuchSession) {
		return out, err
	}
	if kept, keptErr := resolverKept(c.cmd).IsKept(name); keptErr != nil || !kept {
		return out, err
	}
	if c.windowClosed() {
		return attachEnd{}, nil
	}
	there, broughtErr := bringBackNamed(c.cmd, name)
	switch {
	case broughtErr != nil:
		return attachEnd{}, broughtErr
	case !there:
		return out, err
	}
	return c.attachRunning(name, listing)
}

// attachRunning runs one attach, once the session has been told the directory
// its work runs in and the take has left no other terminal on it, holding the
// session's take lock until the attach leads it, and records the session left
// once an attach that began ends. Opening it and leaving it are each a look at
// it, but for a leaving when zmx may have moved the terminal on before. A
// session the take finds gone is not attached, nor is any once the run's
// window has closed. An exec returns only if it fails, so beside its error the
// outcome is the zero one.
func (c attachConnector) attachRunning(name string, listing runnerListing) (attachEnd, error) {
	ctx := c.cmd.Context()
	command, err := c.backend.AttachCommand(ctx, name)
	if err != nil {
		return attachEnd{}, err
	}
	if len(command.Argv) == 0 {
		return attachEnd{}, fmt.Errorf("attach session %q: the backend gave no command to run", name)
	}
	// Inside a session the command switches that session's clients and exits
	// at once, which the runner refuses: the terminal moves through switchTo.
	if command.Switches {
		return attachEnd{}, c.switchTo(name, command)
	}
	found := reportWorkDir(ctx, c.backend, name)
	cfg := runner.Config{
		Session: name,
		Command: command,
		In:      os.Stdin,
		Out:     os.Stdout,
		Scanner: attachkeys.NewMatcher(attachBindings(name)),
	}
	listing.Attach(&cfg)
	release, err := c.take(ctx, name)
	if err != nil {
		return attachEnd{}, err
	}
	defer release()
	if c.windowClosed() {
		return attachEnd{}, nil
	}
	attached, ended := context.WithCancel(ctx)
	defer ended()
	listed, begun := cfg.Began, false
	// The creation attached, but for its name read beside the attach.
	var read atomic.Pointer[backend.Session]
	recorded := func() {}
	defer func() { recorded() }()
	var beside sync.WaitGroup
	defer beside.Wait()
	cfg.Began = func() {
		begun = true
		recorded = recordOpenedProject(attached, name)
		if listed != nil {
			listed()
		}
		c.acked()
		look(name)
		beside.Go(func() { openedSince(name) })
		beside.Go(func() {
			if live, err := c.backend.Session(attached, name); err == nil {
				read.Store(&live)
			}
		})
		go c.awaitLead(attached, name, cfg.Confirm, release)
	}
	began := time.Now()
	out, err := c.run(ctx, cfg)
	if errors.Is(err, runner.ErrNoTerminal) {
		release()
		return attachEnd{}, c.exec(name, command)
	}
	if begun {
		c.left.leave(c.backend, name, found)
		if !out.Unsure {
			look(name)
		}
	}
	if err != nil {
		return attachEnd{Outcome: out}, err
	}
	// What ended the attach may hold the session's take lock, which its judgement
	// waits for.
	release()
	return c.judged(*cmp.Or(read.Load(), &backend.Session{Name: name}), out, began), nil
}

// switchTo moves the terminal this command was typed in to name, from inside
// a session: through the runner whose terminal leads the session, else by the
// command, which zmx routes to the leader. The session it was typed in needs
// no move, and gets none: a switch would detach and attach it again.
func (c attachConnector) switchTo(name string, command backend.Command) error {
	ctx, current := c.cmd.Context(), c.backend.Current()
	if name == current {
		return nil
	}
	if err := c.runners.Switch(ctx, c.leader(ctx, current), current, name); err == nil {
		return nil
	}
	look(current)
	return c.exec(name, command)
}

// leader is the registry token the client leading session carries: empty for
// a raw client, no client leading, or a leader the backend can't tell.
func (c attachConnector) leader(ctx context.Context, session string) string {
	leader, err := runnertoken.ReadLeader(ctx, c.backend, session)
	if err != nil {
		attachLogger.Warn("leader unknown", "session", session, "error", err)
	}
	return leader.Token
}

// exec hands the terminal to command, replacing this process, which so runs no
// deferred write of the cwd file, nor of what the picker left untold: both are
// written first. Within one run an attach's terminal and whether it switches
// don't change, so a session left before an exec is rare; the cwd file's write
// is a cheap guard for it. The command opens name, which nothing says the end
// of. In a window that closed as Portal waited nothing is run, nor told of as
// opened.
func (c attachConnector) exec(name string, command backend.Command) error {
	c.left.write(c.cmd.Context())
	untoldFailuresOf(c.cmd).writeFor(name, c.cmd.ErrOrStderr())
	if c.windowClosed() {
		return nil
	}
	c.acked()
	look(name)
	openedSince(name)
	logExecHandoff(command.Argv)
	return c.execer.Exec(command.Argv[0], command.Argv, command.Env)
}

// windowClosed reports whether the window the run's pickers have been up in has
// closed, so that nothing is to be opened in it.
func (c attachConnector) windowClosed() bool { return untoldFailuresOf(c.cmd).window.hasClosed() }

// exitStatus ends Portal with code, silently; zero ends it with no error.
func exitStatus(code int) error {
	if code == 0 {
		return nil
	}
	return &ExitCodeError{Code: code}
}

var reopenPickerFunc = reopenPicker

// reopenPicker opens the plain picker an attach's end asked for, landing as
// landing says, and returns its pick: empty when the picker was quit. It runs
// no bootstrap, which the first picker or command already ran.
func reopenPicker(cmd *cobra.Command, b backend.Backend, landing pickerLanding) (string, error) {
	var picked string
	pick := connectorFunc(func(name string) error {
		picked = name
		return nil
	})
	err := runPicker(cmd, b, pickerLaunch{landing: landing}, pick)
	return picked, err
}

// attachBindings reads the attach keys from config.json at each attach, so an
// edit applies from the next one. Whatever can't be used keeps its default,
// with a WARN.
func attachBindings(session string) attachkeys.Bindings {
	raw, err := loadAttachKeys()
	if err != nil {
		attachLogger.Warn("key config", "session", session, "error", err)
		return attachkeys.Defaults()
	}
	bindings, warnings := attachkeys.Parse(raw)
	for _, w := range warnings {
		attachLogger.Warn("key config", "session", session, "detail", w.String())
	}
	return bindings
}

func loadAttachKeys() (json.RawMessage, error) {
	store, err := loadConfigStore()
	if err != nil {
		return nil, err
	}
	return store.LoadKeys()
}

// spawnAck is the batch and token of the receipt the line's --ack names, and
// whether they are ones a burst could have minted.
func spawnAck(cmd *cobra.Command) (batch, token string, ok bool) {
	value, _ := cmd.Flags().GetString("ack")
	return spawn.ParseSpawnAckFlag(value)
}

// ackOnce writes the line's --ack receipt the first time it is called, and
// does nothing for a line with none. A failed write still attaches, which the
// burst counts as a window that failed rather than one left unaccounted for.
func ackOnce(cmd *cobra.Command) func() {
	batch, token, ok := spawnAck(cmd)
	if !ok {
		return func() {}
	}
	writer := buildAckWriter()
	return sync.OnceFunc(func() {
		if err := writer.Write(batch, token); err != nil {
			spawnLogger.Warn("spawn ack write failed", "batch", batch, "error", err)
		}
	})
}

func buildAckWriter() spawn.AckWriter {
	if openDeps != nil && openDeps.AckWriter != nil {
		return openDeps.AckWriter
	}
	return stateAcks{}
}
