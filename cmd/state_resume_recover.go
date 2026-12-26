package cmd

import (
	"context"
	"io"
	"log/slog"

	"github.com/leeovery/portal/internal/state"
	"github.com/spf13/cobra"
)

type resumeRecoverConfig struct {
	Context context.Context
	Session string
	Stdout  io.Writer
	Logger  *slog.Logger
	// CookInput gives the session's terminal back the modes a shell needs,
	// which the panel took from it.
	CookInput func() error
	ExecShell func(prog string, args []string)
}

// runResumeRecover leaves the session asleep that waits on an older build's
// resume panel. The shell that ran the panel runs this step last and then
// ends, and the session with it, so a session that can't be marked first is
// handed its login shell instead: ended unmarked, it would read as one the
// user closed, and the saver would drop it, its transcript and its resume
// command. The stop ends this process with the session, once its entry is
// marked. Only a flag proved lowered says it was answered, its own shell now
// ending, and leaves nothing to do.
func runResumeRecover(cfg resumeRecoverConfig) {
	waiting, err := stopWaiting(cfg.Context, cfg.Session)
	switch {
	case err != nil:
		cfg.Logger.Warn("session not put to sleep, so it has its shell", "session", cfg.Session, "error", err)
		leavePanel(cfg)
		handOffToHookOrShell(cfg.Logger, cfg.ExecShell, "", nil)
	case waiting:
		cfg.Logger.Info("session put to sleep", "session", cfg.Session, "detail", "it waited on an older version's resume panel")
	}
}

// stopWaiting puts the session to sleep when it still waits, and reports
// whether it did. An error is a session that may be waiting and runs on.
func stopWaiting(ctx context.Context, session string) (waiting bool, err error) {
	dir, err := state.Dir()
	if err != nil {
		return false, err
	}
	if waiting, err = state.ResumePending.Exists(dir, session); err != nil || !waiting {
		return false, err
	}
	b, err := sessionBackend()
	if err != nil {
		return true, err
	}
	return true, stopPanel(ctx, b, dir, session)
}

// leavePanel gives the session back the screen and the terminal modes the
// panel took, and lowers its flag, for the shell it is about to be handed.
// Whatever fails, the shell is the session's.
func leavePanel(cfg resumeRecoverConfig) {
	_, _ = io.WriteString(cfg.Stdout, hydrateResetPreamble)
	if err := cfg.CookInput(); err != nil {
		cfg.Logger.Warn("release terminal input failed", "session", cfg.Session, "error", err)
	}
	dir, err := state.Dir()
	if err == nil {
		_, err = state.ResumePending.Clear(dir, cfg.Session)
	}
	if err != nil {
		cfg.Logger.Warn("clear resume pending flag failed", "session", cfg.Session, "error", err)
	}
}

var resumeRecoverRunFunc = runResumeRecover

// stateResumeRecoverCmd is the last step of an older build's resume panel,
// kept for a session that waits on one across the upgrade: its shell runs
// whatever Portal is installed as the panel is redrawn, which this one can't
// do, and then this step.
var stateResumeRecoverCmd = &cobra.Command{
	Use:                "resume-recover",
	Short:              "Leave a session asleep that waited on an older version's resume panel (internal)",
	Hidden:             true,
	Args:               cobra.ArbitraryArgs,
	FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
	RunE: func(cmd *cobra.Command, args []string) error {
		session, _ := cmd.Flags().GetString(hydrateFlagSession)
		resumeRecoverRunFunc(resumeRecoverConfig{
			Context:   cmd.Context(),
			Session:   session,
			Stdout:    cmd.OutOrStdout(),
			Logger:    hydrateLogger,
			CookInput: cookStdinInput,
			ExecShell: defaultExecShell,
		})
		return nil
	},
}

func init() {
	stateResumeRecoverCmd.Flags().String(hydrateFlagSession, "", "The waiting zmx session's name")
	stateCmd.AddCommand(stateResumeRecoverCmd)
}
