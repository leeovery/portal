package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/log"
)

const (
	// terminalWait is how long a session being opened waits for a terminal
	// before it starts its command without one.
	terminalWait = 10 * time.Second
	// terminalAskEvery spaces the asks of whether one has come: far below
	// what a person notices, and each a few reads of the session's own daemon.
	terminalAskEvery = 50 * time.Millisecond
)

// awaitTerminal waits for a terminal to hold the session, as backend.Held
// judges it, for at most cfg.TerminalWait. An agent asks once, as it starts,
// whether its terminal reads its state, and with none attached zmx answers in
// its place, so the agent never reports. A session that can't be judged is
// asked again, and one no terminal reaches starts all the same.
func awaitTerminal(ctx context.Context, cfg hydrateConfig) {
	start := time.Now()
	ctx, cancel := context.WithTimeoutCause(ctx, cfg.TerminalWait, fmt.Errorf("no terminal in %s", cfg.TerminalWait))
	defer cancel()
	for {
		held, err := cfg.Held(ctx, cfg.Session)
		if held {
			cfg.Logger.Info("terminal attached", "session", cfg.Session, log.Took(start))
			return
		}
		if ended := backend.Pause(ctx, terminalAskEvery); ended != nil {
			if err == nil {
				err = ended
			}
			cfg.Logger.Warn("started with no terminal", "session", cfg.Session, "error", err, log.Took(start))
			return
		}
	}
}

// sessionHeld reports whether a terminal holds the session, asked afresh.
func sessionHeld(ctx context.Context, session string) (bool, error) {
	b, err := sessionBackend()
	if err != nil {
		return false, err
	}
	return backend.Held(ctx, b, session)
}

// holdTerminal keeps the session's terminal for the command about to start,
// and returns its release, for just before the hand-off: what is typed
// meanwhile stays queued for the command to read, unechoed, since whatever
// reads it echoes it, and raises no signal, which would end the helper. A
// SIGTERM is caught, as the shell the session is handed to catches it. It must
// stay a catch: an ignored signal stays ignored across exec.
func holdTerminal(cfg hydrateConfig) (release func()) {
	signal.Notify(make(chan os.Signal, 1), syscall.SIGTERM)
	giveBack, err := cfg.HoldInput()
	if err != nil {
		cfg.Logger.Warn("hold terminal input failed", "session", cfg.Session, "error", err)
		return func() {}
	}
	return func() {
		if err := giveBack(); err != nil {
			cfg.Logger.Warn("release terminal input failed", "session", cfg.Session, "error", err)
		}
	}
}
