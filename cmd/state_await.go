package cmd

import (
	"cmp"
	"context"
	"os/exec"

	"github.com/leeovery/portal/internal/log"
	"github.com/spf13/cobra"
)

const awaitTerminalName = "await-terminal"

// awaitTerminalHelper is the argv a new session runs its command under, exe
// being Portal's own binary. The command must not start before a terminal has
// come: a program asks once, as it starts, whether its reports are read, and
// with none attached the backend answers that they aren't.
func awaitTerminalHelper(exe string) []string {
	return []string{exe, stateCmd.Name(), awaitTerminalName, "--"}
}

var stateAwaitTerminalCmd = &cobra.Command{
	Use:    awaitTerminalName + " -- <command>…",
	Short:  "Wait for a terminal to hold this session, then run a command (internal)",
	Args:   cobra.MinimumNArgs(1),
	Hidden: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		awaitThenExec(cmd.Context(), hydrateConfig{
			Session:      currentName(),
			TerminalWait: terminalWait,
			Held:         sessionHeld,
			HoldInput:    holdStdinInput,
			Logger:       hydrateLogger,
			ExecShell:    func(prog string, args []string) { execShown(prog, args, countedOnly(args)) },
		}, args)
		return nil
	},
}

// awaitThenExec waits, as the hydrate helper of a session being opened does, for
// a terminal to hold cfg.Session, then becomes argv, whatever became of the
// wait. Outside a session, where no terminal can come, it waits for none.
func awaitThenExec(ctx context.Context, cfg hydrateConfig, argv []string) {
	if cfg.Session != "" {
		release := holdTerminal(cfg)
		awaitTerminal(ctx, cfg)
		release()
	}
	// An exec searches no PATH. One that finds nothing ends the session, as the
	// backend's own exec of argv would have.
	prog, _ := exec.LookPath(argv[0])
	execHandOff(cfg.Logger, cfg.ExecShell, cmp.Or(prog, argv[0]), argv, countedOnly(argv), false)
}

// countedOnly shows the user's own command in the log by how many arguments it
// has, as the line that ran this helper with it is shown.
func countedOnly(argv []string) string { return log.Args(append([]string{"--"}, argv...)) }

func init() { stateCmd.AddCommand(stateAwaitTerminalCmd) }
