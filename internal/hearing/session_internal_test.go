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
	before, now := connect(t, k), connect(t, k)
	k.identified(now, backend.Session{Name: "work", PID: 2, Created: now.opened})

	k.reported(before, programstatus.Report{State: programstatus.Working})
	k.identified(before, backend.Session{Name: "work", PID: 1, Created: before.opened})

	if held := k.sessions["work"]; held.PID != 2 || len(held.Said) != 0 || !held.last.IsZero() {
		t.Errorf("the session is %+v, want nothing of the connection before its own", held)
	}
}

func connect(t *testing.T, k *keeper) *connection {
	t.Helper()
	c, err := k.connected(t.Context(), "work")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The records are written while the session goes on being heard.
func TestRecordsStandAsMoreIsHeard(t *testing.T) {
	k := &keeper{heard: make(chan struct{}, 1), sessions: map[string]*session{}}
	c := connect(t, k)
	k.reported(c, programstatus.Report{State: programstatus.Working})
	records := k.records()
	k.reported(c, programstatus.Report{State: programstatus.Blocked})

	if said := records["work"].Said; said[0].State != programstatus.Working {
		t.Errorf("the records given before a report say %v of it, want working", said[0].State)
	}
}

// The loop asks for a write at every look, so finding that nothing has changed
// must cost nothing.
func TestAWriteWithNothingNewReadsNoSession(t *testing.T) {
	k := &keeper{cfg: Config{StateDir: t.TempDir()}, heard: make(chan struct{}, 1), sessions: map[string]*session{}}
	c := connect(t, k)
	k.identified(c, backend.Session{Name: "work", PID: 1, Created: c.opened})
	k.reported(c, programstatus.Report{State: programstatus.Working})
	k.write(time.Now())
	path := agents.Path(k.cfg.StateDir)
	if err := os.Remove(path); err != nil {
		t.Fatalf("nothing was written of a report: %v", err)
	}

	k.reported(c, programstatus.Report{State: programstatus.Working})
	k.write(time.Now())
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Stat = %v, want no write with nothing new reported since", err)
	}
	k.reported(c, programstatus.Report{State: programstatus.Idle})
	k.write(time.Now())
	if _, err := os.Stat(path); err != nil {
		t.Errorf("Stat = %v, want a write once something is", err)
	}
}
