package cmd

import (
	"cmp"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/printable"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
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

// listNone stands in a column of the long form for what isn't known, so every
// column keeps its place.
const listNone = "-"

// longLister is what the long form says of each session beside what every
// surface shows. Agents and scripts read it, so a column keeps its place for
// good, and a new one goes last.
type longLister struct {
	stateDir string
	idx      sessionindex.Index
	// doing is what each session's program last said it was doing, and
	// doingUnread that it couldn't be read.
	doing       agents.Sessions
	doingUnread bool
	now         time.Time
}

var listNow = time.Now

func newLongLister(shown shownIndex) longLister {
	l := longLister{idx: shown.idx, now: listNow()}
	dir, err := state.Dir()
	if err == nil {
		l.stateDir = dir
		l.doing, err = agents.In(dir).Read()
	}
	l.doingUnread = err != nil
	return l
}

// format is name, label, attached state, folder, what the session is doing, and
// when it was started and last used. A session that did not answer is known only
// by its name, so it says so rather than leave its other columns to read as
// missing.
func (l longLister) format(s tui.Session) string {
	if s.NotAnswering {
		return s.Name + listColumnGap + listNotAnswering
	}
	status := "detached"
	if s.Attached {
		status = "attached"
	}
	return strings.Join([]string{
		s.Name, listColumn(s.DisplayName()), status, cmp.Or(listColumn(shownFolder(s)), listNone),
		l.state(s), listTime(l.started(s)), listTime(l.lastUsed(s)),
	}, listColumnGap)
}

// listColumn is text as one column: on one line, with no gap within it to read
// as the next column's, and nothing in it that would act on a terminal.
func listColumn(text string) string {
	text = printable.Blanked(text)
	for strings.Contains(text, listColumnGap) {
		text = strings.ReplaceAll(text, listColumnGap, " ")
	}
	return text
}

// state is the session's state in a word: asleep, or what its program says it is
// doing, shell for one that has said nothing.
func (l longLister) state(s tui.Session) string {
	switch {
	case s.Asleep:
		return listAsleep
	case l.doingUnread:
		return listNone
	}
	return l.doing.Doing(s.Name, s.Created, s.PID).Mark.String()
}

// started is when the session was last started, new or brought back.
func (l longLister) started(s tui.Session) time.Time {
	if s.Asleep {
		entry, _ := l.idx.Lookup(s.Name)
		return entry.CreatedAt
	}
	return s.Created
}

// lastUsed is when a terminal last opened the session or left it: now, while one
// has it, and zero when none has.
func (l longLister) lastUsed(s tui.Session) time.Time {
	if s.Attached {
		return l.now
	}
	if l.stateDir == "" {
		return time.Time{}
	}
	at, _ := state.LookedAt(l.stateDir, s.Name)
	return at
}

// listTime is a time for a program to read, to the second.
func listTime(at time.Time) string {
	if at.IsZero() {
		return listNone
	}
	return at.UTC().Format(time.RFC3339)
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
			format = newLongLister(shown).format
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
	listCmd.Flags().Bool("long", false, "Output each session's label, attached state, folder, state, and when it was started and last used")
	rootCmd.AddCommand(listCmd)
}
