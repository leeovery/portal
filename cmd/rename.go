package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

var renameCmd = &cobra.Command{
	Use:   "rename [text...]",
	Short: "Set the current session's label; no text resets it to the session's name",
	Example: `  portal rename api work
  portal rename -- -wip    a label starting with - goes after --`,
	RunE: func(cmd *cobra.Command, args []string) error {
		b, err := sessionBackend()
		if err != nil {
			return err
		}
		name, err := currentSessionIn(b)
		if err != nil {
			return err
		}
		return setSessionLabel(cmd.Context(), b, name, strings.Join(args, " "), "cli")
	},
}

// setSessionLabel labels the live session name; empty text, or the name
// itself, resets the label to the name. via is the surface asking, as
// the index write records it.
func setSessionLabel(ctx context.Context, b backend.Backend, name, label, via string) error {
	s, err := b.Session(ctx, name)
	live, err := claimable(recordedSession(name), s, err, "its label is unchanged")
	if err != nil {
		return err
	}
	// The claim ties the label to this creation of the session, so a later
	// session under the same name starts without it. It records no dir: a
	// recorded dir is only ever where Portal minted the session, and the live
	// cwd frozen in its place would regroup the session by an exact key it
	// does not match.
	return claimSession(via, b.ValidateName, live, func(idx *sessionindex.Index) error {
		return idx.SetLabel(name, label)
	}, nil)
}

// liveSession reads the session a claim is for, wording one that fails as kill
// does, unchanged saying what the refusal leaves. One that does not answer, or
// answers with no creation, is refused: what a claim ties to a creation it
// can't read would pass to whatever session next takes the name.
func liveSession(ctx context.Context, b backend.Backend, name, unchanged string) (claimed, error) {
	s, err := b.Session(ctx, name)
	return claimable(tui.Session{Name: name}, s, err, unchanged)
}

// claimable is what a claim is for of s, the session of as it was read, or the
// wording of err, why it wasn't, which calls it by the text of's row shows.
func claimable(of tui.Session, s backend.Session, err error, unchanged string) (claimed, error) {
	if fault, ok := sessionFault(of.DisplayName(), err, unchanged); ok {
		return claimed{}, fault
	}
	if err != nil {
		return claimed{}, err
	}
	if s.Created.IsZero() {
		return claimed{}, fmt.Errorf("session %s did not report when it was created; %s", of.DisplayName(), unchanged)
	}
	return claimed{Name: of.Name, Created: s.Created, PID: s.PID}, nil
}

// labelAsleep labels the asleep session name, whose entry is all there is of
// it. An empty text, or the name itself, resets the label to the name.
func labelAsleep(name, label, via string) error {
	called := recordedSession(name).DisplayName()
	dir, err := state.Dir()
	if err != nil {
		return err
	}
	return updateSessionIndexLanding(dir, via, func(idx *sessionindex.Index) error {
		if _, ok := idx.Lookup(name); !ok {
			gone, _ := sessionGoneError(called, backend.ErrNoSuchSession)
			return gone
		}
		return idx.SetLabel(name, label)
	}, nil)
}

// pickerLabeller labels from the picker as portal rename does, and an asleep
// session too.
type pickerLabeller struct {
	ctx context.Context
	b   backend.Backend
}

func (l pickerLabeller) SetLabel(name, label string) error {
	if exists, err := l.b.Exists(l.ctx, name); err == nil && !exists {
		if asleep, err := (keptSessions{ctx: l.ctx}).IsKept(name); err == nil && asleep {
			return labelAsleep(name, label, "tui")
		}
	}
	return setSessionLabel(l.ctx, l.b, name, label, "tui")
}

func init() {
	rootCmd.AddCommand(renameCmd)
}
