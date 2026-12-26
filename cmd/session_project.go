package cmd

import (
	"context"
	"time"

	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/session"
	"github.com/leeovery/portal/internal/state"
)

// projectRecorder records the projects of the sessions saved in the state
// directory dir, its git ended with ctx.
func projectRecorder(ctx context.Context, dir string) session.ProjectRecorder {
	git := resolver.NewGitRunner(ctx)
	return session.ProjectRecorder{StateDir: dir, Project: func(dir string) (string, error) {
		return resolver.ResolveProject(dir, git)
	}}
}

// recordEndWait is how long the end of an attach waits for the record beside it
// to end, which one looking for a folder on a disk that has gone away may not.
const recordEndWait = time.Second

// recordOpenedProject records the project of the session named name, should it
// have none, beside the attach that opened it, which it never delays. The
// returned func ends it, waiting for it up to recordEndWait.
func recordOpenedProject(ctx context.Context, name string) (end func()) {
	dir, err := state.Dir()
	if err != nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		projectRecorder(ctx, dir).Record(ctx, name)
	}()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(recordEndWait):
		}
	}
}
