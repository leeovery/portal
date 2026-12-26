package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/state"
)

// FlagSweepCore lowers the session flags in a state directory that nothing
// else would ever lower: a session's hydrating flag once it isn't live, whose
// helper went with it, and one on a live session that isn't running restore's
// helper, as a bootstrap that died before its Create leaves for whoever makes
// the session next. Left up, either keeps the saver off that session for good.
// It also clears away what an older build's resume panel left: its
// resume-pending flags, and the sessions still waiting on it, and the snoozing
// flags of snoozes cut short, which have lapsed already. It leaves the hydrating
// flag of a session left asleep that still keeps another build's saver off its
// entry. Every field must be supplied; a sweep missing one lowers nothing.
type FlagSweepCore struct {
	Dir string
	// List lists the live sessions, answering or not.
	List func(ctx context.Context) ([]backend.Session, error)
	// RunsHelper reports whether a live session runs restore's hydrate helper
	// for its own name, which lowers its hydrating flag itself.
	RunsHelper func(backend.Session) bool
	// KeepsSaverOff reports whether the named session's hydrating flag was
	// raised as the session was left asleep, with the saver it was raised
	// against still in charge: lowered sooner, one of that saver's polls under
	// way could repay the entry, and a later one drop it.
	KeepsSaverOff func(name string) bool
	// OnPanel reports whether a live session that answers still waits on an
	// older build's resume panel, and Stop ends one, leaving it asleep as the
	// restart that stopped its work did.
	OnPanel func(backend.Session) (bool, error)
	Stop    func(ctx context.Context, name string) error
	Logger  *slog.Logger
	// live are the sessions the sweep listed, less those it ended; nil until one
	// has.
	live map[string]backend.Session
}

var _ FlagSweeper = (*FlagSweepCore)(nil)

// SweepStaleFlags lowers the stale flags. A listing that fails lowers nothing,
// as nothing can be told live; a session that didn't answer keeps its flags,
// as its command can't be read. It fails only when it can't tell what to
// lower, and counts each flag it couldn't, with a WARN.
func (c *FlagSweepCore) SweepStaleFlags(ctx context.Context) error {
	logger := log.OrDiscard(c.Logger)
	if c.Dir == "" || c.List == nil || c.RunsHelper == nil || c.KeepsSaverOff == nil || c.OnPanel == nil || c.Stop == nil {
		return errors.New("flag sweep: not wired, nothing lowered")
	}
	start := time.Now()
	sessions, err := c.List(ctx)
	if err != nil {
		return fmt.Errorf("flag sweep: list the sessions, nothing lowered: %w", err)
	}
	c.live = make(map[string]backend.Session, len(sessions))
	for _, s := range sessions {
		c.live[s.Name] = s
	}
	lowered := c.sweepHydrating(logger) + c.sweepPanels(ctx, logger) + c.sweepSnoozing(logger)
	cleanLogger.Info("stale-flag sweep complete", "unset", lowered, log.Took(start))
	return nil
}

// LowerShields lowers the hydrating flags the sweep left up, or raised in ending
// a session, to keep another build's saver off an entry, once no such saver is in
// charge. It judges by the sweep's own listing, which holds while the caller has
// bootstrap.lock: no session is brought back meanwhile, so no helper has begun.
func (c *FlagSweepCore) LowerShields() {
	if c.live != nil {
		c.sweepHydrating(log.OrDiscard(c.Logger))
	}
}

// sweepHydrating lowers every stale hydrating flag, and returns how many.
func (c *FlagSweepCore) sweepHydrating(logger *slog.Logger) int {
	names, err := state.Hydrating.List(c.Dir)
	if err != nil {
		logger.Warn("flag sweep: flags unreadable, skipping", "error", err)
		return 0
	}
	lowered := 0
	for _, name := range names {
		if why := c.stale(name); why != "" && c.lower(logger, state.Hydrating, name, why) {
			lowered++
		}
	}
	return lowered
}

// sweepSnoozing removes every snoozing flag that has lapsed, and returns how
// many. One that hasn't is a snooze under way.
func (c *FlagSweepCore) sweepSnoozing(logger *slog.Logger) int {
	names, err := state.Snoozing.Lapsed(c.Dir)
	if err != nil {
		logger.Warn("flag sweep: flags unreadable, skipping", "error", err)
		return 0
	}
	lowered := 0
	for _, name := range names {
		if c.lower(logger, state.Snoozing, name, "it has lapsed") {
			lowered++
		}
	}
	return lowered
}

// stale says why the named session's hydrating flag is stale, and is empty
// when it isn't.
func (c *FlagSweepCore) stale(name string) string {
	s, ok := c.live[name]
	switch {
	case c.KeepsSaverOff(name):
		return ""
	case !ok:
		return "its session isn't live"
	case s.Answered && !c.RunsHelper(s):
		return "its session isn't running restore's helper"
	}
	return ""
}

// sessionFlag is one of the state directory's flags a session has of its own.
type sessionFlag interface {
	fmt.Stringer
	Clear(dir, name string) (bool, error)
}

// lower lowers the named session's flag, and reports whether it did.
func (c *FlagSweepCore) lower(logger *slog.Logger, flag sessionFlag, name, why string) bool {
	if _, err := flag.Clear(c.Dir, name); err != nil {
		logger.Warn("flag sweep: lower failed", "session", name, "detail", flag.String(), "error", err)
		return false
	}
	cleanLogger.Debug("stale flag lowered", "session", name, "detail", flag.String()+": "+why)
	return true
}
