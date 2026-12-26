package cmd

import (
	_ "embed"
	"fmt"

	"github.com/spf13/cobra"
)

// The guides print what an agent follows as it stands, so a line in one is
// tested, by the program it's for as much as by Portal's own tests, before it
// goes in.
var (
	//go:embed guides/setup.txt
	setupGuide string
	//go:embed guides/agent.txt
	agentGuide string
)

var setupCmd = guideCommand("setup", "Print how to set Portal up, for a coding agent to follow", &setupGuide)

var agentCmd = guideCommand("agent", "Print how to use Portal, for a coding agent to follow", &agentGuide)

// guideCommand prints guide and does nothing else: it reads nothing of the
// user's, and starts nothing, so it works before Portal is set up.
func guideCommand(name, short string, guide *string) *cobra.Command {
	return &cobra.Command{
		Use:   name,
		Short: short,
		Long:  short + ".\nIt starts nothing, changes nothing and reads nothing of yours.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprint(cmd.OutOrStdout(), *guide)
			return err
		},
	}
}

func init() { rootCmd.AddCommand(setupCmd, agentCmd) }
