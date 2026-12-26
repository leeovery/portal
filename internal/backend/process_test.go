package backend_test

import (
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
)

func TestProcessTellsOneFromAnother(t *testing.T) {
	started := time.Date(2026, 12, 26, 9, 0, 0, 1000, time.UTC)
	p := backend.Process{PID: 4242, Started: started}

	if !p.Same(backend.Process{PID: 4242, Started: started.Local()}) {
		t.Errorf("%+v isn't itself, its start in another zone", p)
	}
	for name, other := range map[string]backend.Process{
		"a later process given its pid":     {PID: 4242, Started: started.Add(time.Microsecond)},
		"another process started as it was": {PID: 4243, Started: started},
		"no process at all":                 {},
	} {
		if p.Same(other) {
			t.Errorf("%+v is taken for %s, %+v", p, name, other)
		}
	}
}
