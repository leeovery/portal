//go:build integration

// The measurement behind selfSupervisionHysteresisTicks: against real zmx and
// a daemon in _portal-saver, it reads the session far more often than a tick,
// works out the most ticks running a healthy daemon's self-check could have
// read as lost, wherever its ticks fell, and holds N at no less than twice that,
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
	// hysteresisWindow is how long each scenario is read for: ticks enough for
	// a daemon misreading its own session to eject itself well within it.
	hysteresisWindow = 8 * time.Second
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
			lost := mostLostTicks(readSaver(t, d, sc.disturb))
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

// saverRead is one read of the saver session: when it was asked, and whether
// it found the session lost.
type saverRead struct {
	asked time.Time
	lost  bool
}

// readSaver reads the saver session every hysteresisEvery for
// hysteresisWindow, while disturb runs. A read that fails for any reason
// counts as lost, more strictly than the daemon counts one.
func readSaver(t *testing.T, d *portaltest.SaverDaemon, disturb func(context.Context, *testing.T, *portaltest.SaverDaemon)) []saverRead {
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
	var reads []saverRead
	for start := time.Now(); time.Since(start) < hysteresisWindow; <-ticker.C {
		asked := time.Now()
		s, err := d.Backend.Session(ctx, saver.SessionName)
		reads = append(reads, saverRead{asked: asked, lost: err != nil || s.PID != d.PID})
	}
	return reads
}

// mostLostTicks is the most ticks running a daemon could have read the saver
// as lost, whenever its ticks fell: across losses, each tick in one of its
// own, or within the longest unbroken one.
func mostLostTicks(reads []saverRead) int {
	return max(lostAtTickSpacing(reads), lostUnbroken(reads))
}

// lostAtTickSpacing is the longest run of lost reads a daemonTick apart, from
// whichever read the run starts at.
func lostAtTickSpacing(reads []saverRead) int {
	longest := 0
	for first := range reads {
		run := 0
		var due time.Duration
		for _, r := range reads[first:] {
			since := r.asked.Sub(reads[first].asked)
			if since < due {
				continue
			}
			if !r.lost {
				break
			}
			run++
			// The daemon's ticker drops the ticks a slow read holds up.
			due = since.Truncate(daemonTick) + daemonTick
		}
		longest = max(longest, run)
	}
	return longest
}

// lostUnbroken is the ticks the longest loss no good read interrupts could
// take in: one lost read may have been a tick's, and each whole daemonTick
// after it takes in another.
func lostUnbroken(reads []saverRead) int {
	longest := 0
	var since time.Time
	for _, r := range reads {
		switch {
		case !r.lost:
			since = time.Time{}
			continue
		case since.IsZero():
			since = r.asked
		}
		longest = max(longest, int(r.asked.Sub(since)/daemonTick)+1)
	}
	return longest
}

func TestMostLostTicks(t *testing.T) {
	const window = 8 * time.Second
	for name, tc := range map[string]struct {
		lost func(at time.Duration) bool
		want int
	}{
		"never lost":        {func(time.Duration) bool { return false }, 0},
		"one short loss":    {func(at time.Duration) bool { return at >= 3*time.Second && at < 3*time.Second+100*time.Millisecond }, 1},
		"one loss of 2.1 s": {func(at time.Duration) bool { return at >= time.Second && at < 3100*time.Millisecond }, 3},
		"two short losses no ticks apart": {func(at time.Duration) bool {
			return at < 100*time.Millisecond || at >= 1500*time.Millisecond && at < 1600*time.Millisecond
		}, 1},
		"two short losses a tick apart": {func(at time.Duration) bool {
			return at < 100*time.Millisecond || at >= time.Second && at < 1100*time.Millisecond
		}, 2},
		"lost and back every 100 ms, always": {func(at time.Duration) bool { return at/(100*time.Millisecond)%2 == 1 }, 8},
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			var reads []saverRead
			for at := time.Duration(0); at < window; at += hysteresisEvery {
				reads = append(reads, saverRead{asked: start.Add(at), lost: tc.lost(at)})
			}

			if got := mostLostTicks(reads); got != tc.want {
				t.Errorf("mostLostTicks = %d, want %d", got, tc.want)
			}
		})
	}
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
