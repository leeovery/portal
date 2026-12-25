package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/state"
)

// panelSteps are the commands an older build's resume panel was drawn and
// answered by, each exec'ing the other.
var panelSteps = []string{"resume-draw", "resume-wait"}

// sweepPanels ends each live session still waiting on an older build's resume
// panel, leaving it asleep, and lowers every resume-pending flag but that of a
// session it couldn't judge or end, for the next bootstrap to try again. It
// returns how many flags it lowered.
func (c *FlagSweepCore) sweepPanels(ctx context.Context, logger *slog.Logger, live map[string]backend.Session) int {
	names, err := state.ResumePending.List(c.Dir)
	if err != nil {
		logger.Warn("flag sweep: flags unreadable, skipping", "error", err)
		return 0
	}
	lowered := 0
	for _, name := range names {
		why, err := c.leavePanel(ctx, live, name)
		if err != nil {
			logger.Warn("flag sweep: session left on its resume panel", "session", name, "error", err)
			continue
		}
		if c.lower(logger, state.ResumePending, name, why) {
			lowered++
		}
	}
	return lowered
}

// errSilent is a flagged session that didn't answer the listing, whose
// processes can't be told.
var errSilent = errors.New("it isn't answering")

// leavePanel says why the named session waits on no panel any more, once it
// has ended one that did, or fails to tell or to end it.
func (c *FlagSweepCore) leavePanel(ctx context.Context, live map[string]backend.Session, name string) (string, error) {
	s, ok := live[name]
	switch {
	case !ok:
		return "its session isn't live", nil
	case !s.Answered:
		return "", errSilent
	}
	waiting, err := c.OnPanel(s)
	switch {
	case err != nil:
		return "", fmt.Errorf("tell whether it still waits: %w", err)
	case !waiting:
		return "its session has left the panel", nil
	}
	if err := c.Snooze(ctx, name); err != nil {
		return "", err
	}
	cleanLogger.Info("session put to sleep", "session", name, "detail", "it waited on an older version's resume panel")
	return "its session is asleep", nil
}

// OnPanel reports whether the session s still waits on an older build's
// resume panel, as the process table shows it: the shell zmx runs for it has a
// child whose argv is one of the panel's steps, for s's own name. An answered
// session's shell keeps the argv it was parked with, so only the child tells
// them apart.
func OnPanel(s backend.Session) (bool, error) {
	return onPanel(s, proctable.List, proctable.ReadArgs)
}

func onPanel(s backend.Session, list func() ([]proctable.Process, error), args func(pid int) (proctable.Args, error)) (bool, error) {
	procs, err := list()
	if err != nil {
		return false, err
	}
	for _, p := range procs {
		if p.PPID != s.PID || p.Gone {
			continue
		}
		read, err := args(p.PID)
		if errors.Is(err, proctable.ErrGone) {
			continue
		}
		if err != nil {
			return false, err
		}
		if isPanelStep(read.Argv, s.Name) {
			return true, nil
		}
	}
	return false, nil
}

// isPanelStep reports whether argv is a panel step's for the named session.
// Every flag ahead of --session takes a value, which is skipped, so a resume
// command that reads as a flag is never taken for one.
func isPanelStep(argv []string, session string) bool {
	if len(argv) < 3 || filepath.Base(argv[0]) != "portal" || argv[1] != "state" || !slices.Contains(panelSteps, argv[2]) {
		return false
	}
	for i := 3; i+1 < len(argv); i += 2 {
		if argv[i] == "--session" {
			return argv[i+1] == session
		}
	}
	return false
}
