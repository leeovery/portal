package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"time"

	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/vtcapture"
	"github.com/spf13/cobra"
)

// The reset sequences make the cursor visible, leave the alternate screen and
// reset SGR; the postamble adds CRLF so the shell prompt lands at column 0.
//
// The reset saves the cursor before it leaves. zmx's terminal, told to leave
// an alternate screen it is not on, restores the main screen's saved cursor,
// home when none was saved, and the prompt would land among the rows above.
// Each screen keeps a saved cursor of its own, so a reset written on the
// alternate screen still leaves it for the place it entered it from.
const (
	hydrateResetPreamble  = "\x1b[?25h\x1b7\x1b[?1049l\x1b[0m"
	hydrateResetPostamble = hydrateResetPreamble + "\r\n"
	hydrateSettleSleep    = 100 * time.Millisecond
	// hydrateStateWindow is how much of a transcript's end the replay holds
	// back to find the screen state zmx closed its capture with: many times
	// what that state takes.
	hydrateStateWindow = 16 << 10
	// hydrateSessionBound bounds the read of the session's creation for its
	// claim, so the hand-off waits on the backend no longer.
	hydrateSessionBound = 2 * time.Second
)

// The helper's flags: the session it restores, its saved transcript, that it
// waits for the terminal about to attach, and that nobody is opening the
// session.
const (
	hydrateFlagSession       = "session"
	hydrateFlagFile          = "file"
	hydrateFlagAwaitTerminal = "await-terminal"
	hydrateFlagUnopened      = "unopened"
)

type hydrateConfig struct {
	// Session is the zmx session restore created, as it baked it into the
	// helper's argv: the key of the session's resume hook, its flags and its
	// index entry.
	Session string
	// Current is the session the helper runs in, as zmx names it in the
	// environment: Session itself, or the helper acts for no session.
	Current string
	// File is the session's saved transcript, empty when it saved none.
	// OpenTranscript opens it; unset, it is os.Open.
	File           string
	OpenTranscript func(path string) (io.ReadCloser, error)
	// AwaitTerminal has the session's command wait, up to TerminalWait, until
	// Held finds a terminal holding it, HoldInput keeping what is typed
	// meanwhile for the command to read.
	AwaitTerminal bool
	TerminalWait  time.Duration
	Held          func(ctx context.Context, session string) (bool, error)
	HoldInput     func() (release func() error, err error)
	// Unset names the variables the session's login shell starts without. Its
	// resume command has them all the same.
	Unset []string

	Stdout    io.Writer
	Logger    *slog.Logger
	HookStore *hooks.Store
	ExecShell func(prog string, args []string)

	// ClearHydrating lowers a session's hydrating flag; unset, it is
	// state.Hydrating's Clear.
	ClearHydrating func(dir, name string) (bool, error)

	// Settle lets the session's terminal take in the replay before anything
	// after it runs; unset, it sleeps hydrateSettleSleep. SessionBound bounds
	// the read of the session's creation; zero is hydrateSessionBound.
	Settle       func()
	SessionBound time.Duration
}

func hydrateLoggerOrDefault(logger *slog.Logger) *slog.Logger {
	if logger == nil {
		return hydrateLogger
	}
	return logger
}

// runHydrate restores one session's screen and hands the session on. Its
// steps keep this order, which the session's saved transcript depends on: the
// saver captures a session only once its hydrating flag is down, so that flag
// stays raised until the replay has settled and the session's creation is
// recorded, its restore finished, while the claim rule still reads the session
// as restoring. Only then does a session being opened wait for its terminal,
// restored whatever becomes of the wait, and the resume command is read last,
// so the one that runs is the one stored as it starts.
//
// A transcript it couldn't replay leaves the restore unfinished, so the saved
// one is kept: the session says so and where it is, and its hydrating flag
// stays raised, so the saver never captures it over that transcript, and its
// entry owed, so the saver never drops the session if it ends, and the next
// restore replays it.
//
// ExecShell replaces the process image, so in production it never returns.
func runHydrate(ctx context.Context, cfg hydrateConfig) {
	cfg.Logger = hydrateLoggerOrDefault(cfg.Logger)
	if err := sessionNameRefusal(cfg.Session, cfg.Current); err != nil {
		cfg.Logger.Warn("not run in the session it restores, so no hook", "session", cfg.Session, "error", err)
		handOffToHookOrShell(cfg.Logger, cfg.ExecShell, "", cfg.Unset)
		return
	}
	release := func() {}
	if cfg.AwaitTerminal {
		release = holdTerminal(cfg)
	}
	replayed := replayTranscript(cfg) == nil
	if !replayed {
		keepTranscript(cfg)
	}
	recordCreation(ctx, cfg, replayed)
	if replayed {
		lowerHydrating(cfg)
	}
	if cfg.AwaitTerminal {
		awaitTerminal(ctx, cfg)
	}
	command := resumeCommand(cfg)
	release()
	handOffToHookOrShell(cfg.Logger, cfg.ExecShell, command, cfg.Unset)
}

// replayFailedNotice is the line a session whose saved scrollback couldn't be
// replayed shows above its prompt, naming the file kept.
const replayFailedNotice = "Portal couldn't replay this session's saved scrollback; it's kept at %s"

// keepTranscript tells the session its saved transcript couldn't be replayed
// and is kept, and where.
func keepTranscript(cfg hydrateConfig) {
	_, _ = fmt.Fprintf(cfg.Stdout, replayFailedNotice+"\r\n", cfg.File)
	cfg.Logger.Info("scrollback kept for the next restore", "session", cfg.Session, "path", cfg.File)
}

// sessionNameRefusal says why the helper must act for no session: zmx names
// none in the environment, or names another. The session's flags, hook, index
// entry and log records are all keyed by its exact name, so a name zmx doesn't
// confirm reaches none of them.
func sessionNameRefusal(session, current string) error {
	switch {
	case current == "":
		return errors.New("ZMX_SESSION is unset")
	case current != session:
		return fmt.Errorf("ZMX_SESSION is %q", current)
	}
	return nil
}

// replayTranscript writes the session's saved transcript to its terminal
// between the reset sequences, then lets the terminal take it in. Only its
// rows are replayed, without the modes its capture opened with and the screen
// state it closed with: the program that set those modes is gone, so the
// shell must not inherit them, and the cursor ends where the last row does,
// so the prompt lands below it whatever the terminal's height. Only a
// transcript with something in it is replayed: one that saved none, an empty
// one and one that can't be read write nothing at all. One failing part way is
// cut and closed as a whole one is, so the shell inherits nothing its bytes
// set; its cause is recorded. A capture zmx opened with modes but closed in a
// form this build doesn't read is replayed whole, its cursor placement with
// it, so that is recorded too: zmx changing its closing state would otherwise
// bring the prompt back over the rows unseen.
//
// It returns why a transcript it could not replay whole wasn't: nil for one
// replayed whole, for no transcript, and for one gone, which leaves nothing
// to keep.
func replayTranscript(cfg hydrateConfig) error {
	if cfg.File == "" {
		return nil
	}
	open := cfg.OpenTranscript
	if open == nil {
		open = func(path string) (io.ReadCloser, error) { return os.Open(path) }
	}
	file, err := open(cfg.File)
	if err != nil {
		logTranscriptUnreadable(cfg, err)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	defer func() { _ = file.Close() }()
	start := time.Now()
	out := &replayWriter{w: cfg.Stdout}
	closeUnread, err := copyTranscriptContent(out, file)
	took := time.Since(start)
	if closeUnread {
		cfg.Logger.Warn("scrollback closing state not recognised, so replayed whole", "session", cfg.Session, "path", cfg.File)
	}
	if out.started {
		_, _ = io.WriteString(cfg.Stdout, hydrateResetPostamble)
		settleReplay(cfg)
	}
	switch {
	case err == nil:
		cfg.Logger.Info("scrollback replayed", "bytes", out.n, "took", took)
	case out.started:
		cfg.Logger.Warn("scrollback replay cut short", "session", cfg.Session, "path", cfg.File, "bytes", out.n, "error", err)
	default:
		logTranscriptUnreadable(cfg, err)
	}
	return err
}

func settleReplay(cfg hydrateConfig) {
	if cfg.Settle != nil {
		cfg.Settle()
		return
	}
	time.Sleep(hydrateSettleSleep)
}

// copyTranscriptContent copies the transcript's rows to w: it reads the head
// first and cuts the modes its capture opened with from it, then holds back
// the end the closing state sits in until the read is done, and cuts that
// state from it. The end of a read failing part way is cut too: no row places
// the cursor, so the cut takes a closing state the read reached and nothing
// else. closeUnread reports a whole capture led by modes, so one zmx took,
// whose end holds no closing state the cut recognises.
func copyTranscriptContent(w io.Writer, r io.Reader) (closeUnread bool, err error) {
	head, err := readTranscriptHead(r)
	modes, rows := vtcapture.Modes(head)
	held := &heldEnd{w: w, end: rows}
	if err == nil {
		_, err = io.Copy(held, r)
	}
	end := vtcapture.TrimClose(held.end)
	closeUnread = err == nil && len(modes) > 0 && len(end) == len(held.end)
	if _, writeErr := w.Write(end); err == nil {
		err = writeErr
	}
	return closeUnread, err
}

// readTranscriptHead reads the first hydrateStateWindow bytes of r, which
// hold the modes its capture opened with, or the whole of a shorter one.
func readTranscriptHead(r io.Reader) ([]byte, error) {
	head := make([]byte, hydrateStateWindow)
	n, err := io.ReadFull(r, head)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		err = nil
	}
	return head[:n], err
}

// heldEnd passes what is written to it on to w, but for the last
// hydrateStateWindow bytes, which it holds.
type heldEnd struct {
	w   io.Writer
	end []byte
}

func (h *heldEnd) Write(p []byte) (int, error) {
	h.end = append(h.end, p...)
	if over := len(h.end) - hydrateStateWindow; over > 0 {
		if _, err := h.w.Write(h.end[:over]); err != nil {
			return 0, err
		}
		h.end = h.end[over:]
	}
	return len(p), nil
}

// replayWriter writes the reset preamble ahead of a transcript's first byte,
// so a transcript with nothing to replay writes nothing, and counts the bytes
// replayed.
type replayWriter struct {
	w       io.Writer
	n       int64
	started bool
}

func (r *replayWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if !r.started {
		r.started = true
		_, _ = io.WriteString(r.w, hydrateResetPreamble)
	}
	n, err := r.w.Write(p)
	r.n += int64(n)
	return n, err
}

// logTranscriptUnreadable records why no transcript was replayed: the file
// was gone, refused, or failed before a byte of it was read.
func logTranscriptUnreadable(cfg hydrateConfig, cause error) {
	switch {
	case errors.Is(cause, fs.ErrNotExist):
		cfg.Logger.Warn("scrollback file not found", "session", cfg.Session, "path", cfg.File)
	case errors.Is(cause, fs.ErrPermission):
		cfg.Logger.Warn("scrollback file unreadable (permission denied)", "session", cfg.Session, "path", cfg.File)
	default:
		cfg.Logger.Warn("scrollback file I/O error", "session", cfg.Session, "path", cfg.File, "error", cause)
	}
	cfg.Logger.Info("scrollback missing", "path", cfg.File)
}

// recordCreation records the creation the session's backend reports as its
// index entry's, through the claim every claimer makes, and, the replay
// having finished, finishes the session's restore: its entry is owed none any
// more. It runs while the session is still flagged hydrating. The rule adopts
// whatever entry restore saved and never replaces it, since every entry
// restore makes is owed or from before the boot: a restore that died between
// creating the session and recording it leaves the entry its saved creation,
// which any claim adopts, whatever the flag. An entry already recording this
// creation and owed nothing is left as it is. A failure is the helper's to
// record, never to wait on: the session is handed on regardless, its restore
// unfinished until a claim finds it live once the flag is down.
//
// A session whose flag is proved down, as when the helper is run by hand,
// claims nothing: the rule would judge its entry as any claim's, and could
// replace it.
func recordCreation(ctx context.Context, cfg hydrateConfig, replayed bool) {
	if !stillHydrating(cfg.Session) {
		cfg.Logger.Debug("session creation not claimed: its hydrating flag is down", "session", cfg.Session)
		return
	}
	if err := claimCreation(ctx, cfg, replayed); err != nil {
		cfg.Logger.Warn("record session creation failed", "session", cfg.Session, "error", err)
	}
}

// stillHydrating reports whether the session's hydrating flag is raised, a
// flag that can't be looked for counting as raised, as the claim rule counts
// it.
func stillHydrating(session string) bool {
	dir, err := state.Dir()
	return err != nil || state.Hydrating.Raised(dir, session)
}

// claimCreation claims the session's entry for the creation its backend
// reports, finishing its restore in the same write when it replayed.
func claimCreation(ctx context.Context, cfg hydrateConfig, replayed bool) error {
	b, err := sessionBackend()
	if err != nil {
		return err
	}
	bound := cfg.SessionBound
	if bound == 0 {
		bound = hydrateSessionBound
	}
	readCtx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	live, err := liveSession(readCtx, b, cfg.Session, "its creation is not recorded")
	if err != nil {
		return err
	}
	var finish func(*sessionindex.Index) error
	if replayed {
		finish = func(idx *sessionindex.Index) error {
			idx.Hydrated(live.Name, live.Created, live.PID)
			return nil
		}
	}
	return claimSession("internal", b.ValidateName, live, finish, nil)
}

// lowerHydrating ends the session's restore: from here the saver captures it,
// and a claim judges it, as any other session. A flag left raised keeps the
// saver from capturing the session at all, so its failure is recorded.
func lowerHydrating(cfg hydrateConfig) {
	lower := cfg.ClearHydrating
	if lower == nil {
		lower = state.Hydrating.Clear
	}
	dir, err := state.Dir()
	if err == nil {
		_, err = lower(dir, cfg.Session)
	}
	if err != nil {
		cfg.Logger.Warn("clear hydrating flag failed", "session", cfg.Session, "error", err)
	}
}

var hydrateRunFunc = runHydrate

// stateHydrateCmd is what restore creates each session running: it replays
// the session's saved transcript, then hands the session to its resume command
// or its shell.
var stateHydrateCmd = &cobra.Command{
	Use:    "hydrate",
	Short:  "Replay a restored session's saved scrollback, then hand it on (internal)",
	Args:   cobra.NoArgs,
	Hidden: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		session, _ := cmd.Flags().GetString(hydrateFlagSession)
		file, _ := cmd.Flags().GetString(hydrateFlagFile)
		await, _ := cmd.Flags().GetBool(hydrateFlagAwaitTerminal)
		var unset []string
		if unopened, _ := cmd.Flags().GetBool(hydrateFlagUnopened); unopened {
			unset = callersVariables(os.Environ())
		}

		// A nil store degrades the hook lookup to a bare shell, which beats
		// failing the per-session helper closed.
		store, _ := loadHookStore()

		hydrateRunFunc(cmd.Context(), hydrateConfig{
			Session:       session,
			Current:       currentName(),
			File:          file,
			AwaitTerminal: await,
			TerminalWait:  terminalWait,
			Held:          sessionHeld,
			HoldInput:     holdStdinInput,
			Unset:         unset,
			Stdout:        cmd.OutOrStdout(),
			Logger:        hydrateLogger,
			HookStore:     store,
			ExecShell:     defaultExecShell,
		})
		return nil
	},
}

func init() {
	stateHydrateCmd.Flags().String(hydrateFlagSession, "", "The restored zmx session's name, which keys its hook, its flags and its index entry")
	// Optional: a session that saved no transcript is restored with none.
	stateHydrateCmd.Flags().String(hydrateFlagFile, "", "Absolute path to the session's saved scrollback")
	stateHydrateCmd.Flags().Bool(hydrateFlagAwaitTerminal, false, "Wait for a terminal to hold the session before starting its command")
	stateHydrateCmd.Flags().Bool(hydrateFlagUnopened, false, "Nobody is opening the session, so its login shell takes nothing of its caller's environment")
	_ = stateHydrateCmd.MarkFlagRequired(hydrateFlagSession)

	stateCmd.AddCommand(stateHydrateCmd)
}
