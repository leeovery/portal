package hearing

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/programstatus"
)

// An ear ended as its session went may hand on a last report once the next
// session of the name has an ear of its own.
func TestAConnectionThatWasReplacedIsHeardNoMore(t *testing.T) {
	k := &keeper{heard: make(chan struct{}, 1), sessions: map[string]*session{}}
	before := k.connected("work")
	now := k.connected("work")
	k.identified(now, backend.Session{Name: "work", PID: 2, Created: now.opened})

	k.reported(before, programstatus.Report{State: programstatus.Working})
	k.identified(before, backend.Session{Name: "work", PID: 1, Created: before.opened})

	held := k.sessions["work"]
	if r, ok := held.record(); held.pid != 2 || ok || !held.last.IsZero() {
		t.Errorf("the session is %+v, written as %+v, want nothing of the connection before its own", held, r)
	}
}

// The loop asks for a write at every look, so finding that nothing has changed
// must cost nothing.
func TestAWriteWithNothingNewReadsNoSession(t *testing.T) {
	k := &keeper{cfg: Config{StateDir: t.TempDir()}, heard: make(chan struct{}, 1), sessions: map[string]*session{}}
	c := k.connected("work")
	k.identified(c, backend.Session{Name: "work", PID: 1, Created: c.opened})
	k.reported(c, programstatus.Report{State: programstatus.Working})
	k.write(time.Now())
	path := agents.Path(k.cfg.StateDir)
	if err := os.Remove(path); err != nil {
		t.Fatalf("nothing was written of a report: %v", err)
	}

	k.written = nil // As it would write what it holds again, were it to look.
	k.write(time.Now())
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Stat = %v, want no write with nothing reported since", err)
	}
	k.reported(c, programstatus.Report{State: programstatus.Working})
	k.write(time.Now())
	if _, err := os.Stat(path); err != nil {
		t.Errorf("Stat = %v, want a write once something is", err)
	}
}
