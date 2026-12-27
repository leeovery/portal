//go:build integration

package cmd_test

import (
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

const everythingAsleep = ". Everything is asleep until you open it."

// lastStop is the sessions' last stop, as the index records it.
func (w *bootWorld) lastStop(t *testing.T) sessionindex.Stop {
	t.Helper()
	idx, err := sessionindex.Read(w.dir.StateDir)
	if err != nil {
		t.Fatalf("read the index: %v", err)
	}
	return idx.Stop()
}

func (w *bootWorld) awaitTold(t *testing.T) {
	t.Helper()
	if !harnesstest.PollUntil(t, bootSettle, 20*time.Millisecond, func() bool { return w.lastStop(t).Told }) {
		t.Fatalf("the last stop is %+v, want the user told of it", w.lastStop(t))
	}
}

// A restart is told of, at the time the machine started, until a session is
// opened: the picker the same terminal comes back to tells of it no more, and
// says still which sessions ran until then.
func TestThePickerTellsOfARestartUntilASessionIsOpenedAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.listBy(t, prefs.ModeByState)
	w.save(t, "api-saved")
	w.save(t, "web-saved")
	booted := time.Now().Add(-12 * time.Second)
	w.env = append(w.env, state.BootTimeEnv+"="+booted.Format(time.RFC3339Nano))
	if err := state.SaverSaw(w.dir.StateDir, state.Sighting{At: booted.Add(-time.Minute), Boot: "the boot before"}); err != nil {
		t.Fatal(err)
	}

	p := w.terminal(t, "open")
	p.awaitAfter(t, 0, " at "+booted.Format("15:04")+everythingAsleep)
	p.awaitAfter(t, 0, "This Mac restarted")
	p.awaitAfter(t, 0, "RUNNING BEFORE THE RESTART  2")

	p.find(t, "api-saved")
	p.typeIn(t, "\r")
	w.awaitTold(t)

	mark := p.mark()
	p.typeIn(t, altD)
	p.awaitAfter(t, mark, "RUNNING BEFORE THE RESTART  1")
	if shown := p.shownSince(mark); strings.Contains(shown, "This Mac restarted") {
		t.Errorf("the picker tells of the restart again, a session opened since:\n%s", shown)
	}
}

// Sessions ended with their saver, the machine still up, stopped when that
// saver last saw them. Esc answers it here and for every picker after.
func TestThePickerTellsOfALogoutUntilEscAgainstZmx(t *testing.T) {
	w, name, _ := asleepWorld(t)
	w.listBy(t, prefs.ModeByState)
	stop := w.lastStop(t)
	if stop.Restarted || stop.At.IsZero() || time.Since(stop.At) > bootSettle {
		t.Fatalf("the last stop is %+v, want it when the saver ended, and no restart", stop)
	}

	p := w.terminal(t, "open")
	p.awaitAfter(t, 0, " at "+stop.At.Local().Format("15:04")+everythingAsleep)
	p.awaitAfter(t, 0, "Your sessions stopped")
	p.awaitAfter(t, 0, "RUNNING BEFORE THEY STOPPED  1")

	p.typeIn(t, "\x1b")
	w.awaitTold(t)

	again := w.terminal(t, "open")
	again.awaitAfter(t, 0, name)
	if shown := again.shownSince(0); strings.Contains(shown, "Your sessions stopped") {
		t.Errorf("another picker tells of it again:\n%s", shown)
	}
}
