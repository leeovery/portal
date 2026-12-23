//go:build integration

// The measurement behind selfSupervisionHysteresisTicks: against real zmx and
// a daemon in _portal-saver, it reads the session far more often than a tick,
// turns the longest loss it sees into the ticks running a healthy daemon's
// self-check could have read as lost, and holds N at no less than twice that,
// within [3, 9]. The probe is written here rather than borrowed from the
// daemon, so it measures the condition apart from the code it validates.

package cmd

import (
	"context"
	"fmt"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/portalbintest"
	"github.com/leeovery/portal/internal/portaltest"
	"github.com/leeovery/portal/internal/saver"
)

const (
	// hysteresisWindow is how long each scenario is read for.
	hysteresisWindow = 3 * time.Second
	// hysteresisEvery is how far apart the reads are: a loss far shorter than
	// a tick is seen.
	hysteresisEvery = 20 * time.Millisecond
	// hysteresisPause spaces out a disturbance's steps.
	hysteresisPause = 50 * time.Millisecond
)

func TestDaemonSelfSupervisionHysteresisAgainstZmx(t *testing.T) {
	binary := portalbintest.Build(t)
	scenarios := []struct {
		name    string
		disturb func(ctx context.Context, t *testing.T, d *portaltest.SaverDaemon)
	}{
		{"steady state", nil},
		{"clients attaching to the saver and detaching", attachToTheSaver},
		{"sessions made and killed beside it", churnSessions},
	}

	longest := 0
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			d := portaltest.StartSaverDaemon(t, binary)
			lost := mostLostTicks(t, d, sc.disturb)
			t.Logf("the saver session read as lost for at most %d ticks running", lost)
			longest = max(longest, lost)
			if err := d.Signal(0); err != nil {
				t.Errorf("the daemon %d ended under the disturbance: %v\n--- portal.log ---\n%s",
					d.PID, err, portaltest.ReadPortalLogSafe(d.StateDir))
			}
		})
	}

	t.Logf("longest lost run %d ticks, N %d", longest, selfSupervisionHysteresisTicks)
	if selfSupervisionHysteresisTicks < 2*longest {
		t.Errorf("selfSupervisionHysteresisTicks = %d, want at least twice the longest lost run, %d",
			selfSupervisionHysteresisTicks, longest)
	}
	if selfSupervisionHysteresisTicks < 3 || selfSupervisionHysteresisTicks > 9 {
		t.Errorf("selfSupervisionHysteresisTicks = %d, want 3 <= N <= 9", selfSupervisionHysteresisTicks)
	}
}

// mostLostTicks reads the saver session every hysteresisEvery for
// hysteresisWindow, while disturb runs, and returns the most of the daemon's
// ticks running that its longest loss could have taken in. A read that fails
// for any reason counts as lost, more strictly than the daemon counts one.
func mostLostTicks(t *testing.T, d *portaltest.SaverDaemon, disturb func(context.Context, *testing.T, *portaltest.SaverDaemon)) int {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
	}()
	if disturb != nil {
		wg.Go(func() { disturb(ctx, t, d) })
	}

	ticker := time.NewTicker(hysteresisEvery)
	defer ticker.Stop()
	most := 0
	var lostSince time.Time
	for start := time.Now(); time.Since(start) < hysteresisWindow; <-ticker.C {
		asked := time.Now()
		if s, err := d.Backend.Session(ctx, saver.SessionName); err == nil && s.PID == d.PID {
			lostSince = time.Time{}
			continue
		}
		if lostSince.IsZero() {
			lostSince = asked
		}
		most = max(most, ticksWithin(asked.Sub(lostSince)))
	}
	return most
}

// ticksWithin is the most ticks of the daemon's a loss could take in, given
// how far apart its first and last lost reads were asked: one lost read may
// have been a tick's, and each whole daemonTick after it takes in another.
func ticksWithin(loss time.Duration) int {
	return int(loss/daemonTick) + 1
}

// attachToTheSaver attaches a client to the saver session and detaches it,
// over and over: a client with no input detaches at once.
func attachToTheSaver(ctx context.Context, t *testing.T, d *portaltest.SaverDaemon) {
	attach, err := d.Backend.AttachCommand(ctx, saver.SessionName)
	if err != nil {
		t.Errorf("attach command for %s: %v", saver.SessionName, err)
		return
	}
	for pause(ctx) {
		client := exec.Command(attach.Argv[0], attach.Argv[1:]...)
		client.Env = attach.Env
		if out, err := client.CombinedOutput(); err != nil {
			t.Logf("attach to %s: %v\n%s", saver.SessionName, err, out)
		}
	}
}

// churnSessions makes a session beside the saver and kills it, over and over,
// each kill completing however the window ends.
func churnSessions(ctx context.Context, t *testing.T, d *portaltest.SaverDaemon) {
	dir := t.TempDir()
	for i := 0; pause(ctx); i++ {
		name := fmt.Sprintf("churn-%d", i)
		if _, err := d.Backend.Create(ctx, name, dir, []string{"/bin/sh", "-c", "exec sleep 600"}); err != nil {
			if ctx.Err() == nil {
				t.Logf("create %s: %v", name, err)
			}
			continue
		}
		if err := d.Backend.Kill(context.WithoutCancel(ctx), name); err != nil {
			t.Logf("kill %s: %v", name, err)
		}
	}
}

// pause waits hysteresisPause, reporting whether ctx is still running.
func pause(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(hysteresisPause):
		return true
	}
}
