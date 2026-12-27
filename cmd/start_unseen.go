package cmd

import (
	"context"
	"errors"
	"sync"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/runnertoken"
)

var attachUnseenFunc = runner.AttachUnseen

// unseenTerminals stand in for a user's terminal, one in each session started
// with a command to run, so its program is told as it starts that its reports
// are read. Each leaves by itself; wait waits for them all.
type unseenTerminals struct {
	attacher attachConnector
	attached sync.WaitGroup
}

func newUnseenTerminals(b backend.Backend) *unseenTerminals {
	c := attachConnector{backend: b, runners: stateRunners{}, takeWait: takeWait}
	if openDeps != nil && openDeps.Runners != nil {
		c.runners = openDeps.Runners
	}
	return &unseenTerminals{attacher: c}
}

// attach begins to attach an unseen terminal to the session name, just made and
// waiting for one before it starts its command.
func (u *unseenTerminals) attach(ctx context.Context, name string) {
	u.attached.Go(func() { u.standIn(ctx, name) })
}

func (u *unseenTerminals) wait() { u.attached.Wait() }

// standIn attaches the unseen terminal, unless a user's has the session by now,
// whose own answers serve. It holds the session's take lock only until it is
// attached, as an open does until it leads: an open meanwhile takes the session
// from it at once, and nothing else makes one of its name. A session it can't
// lock is being opened or snoozed, so it is left alone. Whatever fails is
// logged: the session runs all the same, its program unheard.
func (u *unseenTerminals) standIn(ctx context.Context, name string) {
	b := u.attacher.backend
	release, err := u.attacher.runners.LockTake(ctx, name, takeLockWait())
	if err != nil {
		attachLogger.Warn("unseen attach skipped", "session", name, "detail", "lock", "error", err)
		return
	}
	release = sync.OnceFunc(release)
	defer release()
	if held, _ := backend.Held(ctx, b, name); held {
		attachLogger.Info("unseen attach skipped", "session", name, "detail", "a terminal has it already")
		return
	}
	command, err := b.UnseenAttach(ctx, name)
	if err != nil {
		attachLogger.Warn("unseen attach skipped", "session", name, "error", err)
		return
	}
	attached, ended := context.WithCancel(ctx)
	defer ended()
	holds := func(ctx context.Context) error {
		if held, err := backend.Held(ctx, b, name); !held {
			return errors.Join(errNotLeading, err)
		}
		return nil
	}
	asked, err := attachUnseenFunc(ctx, runner.Unseen{
		Session: name, Command: b.Track(command, runnertoken.Var, runnertoken.Unseen), Within: terminalWait,
		Began: func() { go u.attacher.awaitLead(attached, name, holds, release) },
	})
	if err != nil {
		attachLogger.Warn("unseen attach failed", "session", name, "error", err)
		return
	}
	result := "asked"
	if !asked {
		result = "not asked"
	}
	attachLogger.Info("unseen attach ended", "session", name, "result", result)
}
