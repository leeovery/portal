package cmd

import (
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/state"
	"github.com/spf13/cobra"
)

// stateResumeRecoverCmd is the last step of an older build's resume panel,
// kept for a session that waits on one across the upgrade: its shell runs
// whatever Portal is installed as the panel is redrawn, which this one can't
// do, then this step, then ends. So a session still waiting is left asleep, as
// the bootstrap's sweep would leave it. One answered before the upgrade runs
// this too, as its own shell ends: its flag is down, and nothing is owed.
var stateResumeRecoverCmd = &cobra.Command{
	Use:                "resume-recover",
	Short:              "Leave a session asleep that waited on an older version's resume panel (internal)",
	Hidden:             true,
	Args:               cobra.ArbitraryArgs,
	FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
	RunE: func(cmd *cobra.Command, args []string) error {
		session, _ := cmd.Flags().GetString(hydrateFlagSession)
		dir, err := state.Dir()
		if err != nil {
			return err
		}
		waiting, err := state.ResumePending.Exists(dir, session)
		if err != nil || !waiting {
			return err
		}
		if err := restore.MarkAsleep(dir, session); err != nil {
			return err
		}
		hydrateLogger.Info("session put to sleep", "session", session, "detail", "it waited on an older version's resume panel")
		return nil
	},
}

func init() {
	stateResumeRecoverCmd.Flags().String(hydrateFlagSession, "", "The waiting zmx session's name")
	stateCmd.AddCommand(stateResumeRecoverCmd)
}
