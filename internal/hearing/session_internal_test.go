package hearing

import (
	"testing"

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

	if held := k.sessions["work"]; held.pid != 2 || held.records.Holds(programstatus.Working) || !held.untraced.IsZero() {
		t.Errorf("the session is %+v, want nothing of the connection before its own", held)
	}
}
