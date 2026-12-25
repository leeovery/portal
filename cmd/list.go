package cmd

import (
	"cmp"
	"fmt"
	"os"
	"strings"

	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

var listDeps *ListDeps

type ListDeps struct {
	IsTTY func() bool
}

func isTTY() bool {
	stat, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (stat.Mode() & os.ModeCharDevice) != 0
}

const listColumnGap = "    "

const (
	listNotAnswering = "not answering"
	listAsleep       = "asleep"
)

// formatSessionLong is name, label, attached state and dir: the recorded one,
// as search and grouping read it, else the session's cwd. One asleep says so
// last. A session that did not answer is known only by its name, so it says so
// rather than leave its other fields to read as missing.
func formatSessionLong(s tui.Session) string {
	if s.NotAnswering {
		return s.Name + listColumnGap + listNotAnswering
	}
	status := "detached"
	if s.Attached {
		status = "attached"
	}
	fields := []string{s.Name, s.DisplayName(), status}
	if dir := cmp.Or(s.Dir, s.Cwd); dir != "" {
		fields = append(fields, dir)
	}
	if s.Asleep {
		fields = append(fields, listAsleep)
	}
	return strings.Join(fields, listColumnGap)
}

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List sessions, running ones first, then those asleep",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		shortFlag, _ := cmd.Flags().GetBool("short")
		longFlag, _ := cmd.Flags().GetBool("long")

		if shortFlag && longFlag {
			return NewUsageError("--short and --long are mutually exclusive")
		}

		b, err := sessionBackend()
		if err != nil {
			return err
		}
		live, err := userSessions(cmd.Context(), b)
		if err != nil {
			return err
		}
		shown, err := listIndex(longFlag)
		if err != nil {
			return err
		}

		format := func(s tui.Session) string { return s.Name }
		if (listToTTY() || longFlag) && !shortFlag {
			format = formatSessionLong
		}

		w := cmd.OutOrStdout()
		for _, s := range shown.all(cmd.Context(), b, live) {
			if _, err := fmt.Fprintln(w, format(s)); err != nil {
				return err
			}
		}
		return nil
	},
}

// listIndex is the index the listing takes its labels and asleep sessions
// from. With long, which asks for what it records, one that cannot be read
// fails the listing. Any other form reads such an index as empty, and lists
// what runs.
func listIndex(long bool) (shownIndex, error) {
	shown, err := readShownIndex()
	if err != nil && !long {
		return shownIndex{}, nil
	}
	return shown, err
}

func listToTTY() bool {
	if listDeps != nil {
		return listDeps.IsTTY()
	}
	return isTTY()
}

func init() {
	listCmd.Flags().Bool("short", false, "Output session names only")
	listCmd.Flags().Bool("long", false, "Output label, attached state and directory too")
	rootCmd.AddCommand(listCmd)
}
