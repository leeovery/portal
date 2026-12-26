package cmd

import (
	"context"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/hearing"
	"github.com/leeovery/portal/internal/sessionindex"
)

// lastHearing is how long, its flush done, a daemon ending waits for what the
// agents were last doing to be written, within the shutdown's own bound.
const lastHearing = time.Second

// hearSessions hears what the agent in each of b's sessions is doing, for the
// readers of the state directory dir, until its context ends.
func hearSessions(dir string, b backend.Backend) func(context.Context) {
	return func(ctx context.Context) {
		hearing.Run(ctx, hearing.Config{
			Backend: b, StateDir: dir, Processes: agents.Running(), Logger: daemonLogger,
			Entries: func() ([]string, error) { return savedNames(dir) },
		})
	}
}

// savedNames is the name of each session saved in the state directory dir.
func savedNames(dir string) ([]string, error) {
	idx, err := sessionindex.Read(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, idx.Len())
	for _, e := range idx.Entries() {
		names = append(names, e.Name)
	}
	return names, nil
}

// startHearing begins the daemon's hearing beside its loop, which shares nothing
// with it, and returns what closes once it has ended.
func (d *daemonDeps) startHearing(ctx context.Context) (ended <-chan struct{}) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		if d.Hear != nil {
			d.Hear(ctx)
		}
	}()
	return done
}

// awaitHearing waits for a hearing whose context has ended, no longer than
// lastHearing, nor past bound.
func awaitHearing(ended <-chan struct{}, bound <-chan time.Time) {
	wait := time.NewTimer(lastHearing)
	defer wait.Stop()
	select {
	case <-ended:
	case <-wait.C:
	case <-bound:
	}
}
