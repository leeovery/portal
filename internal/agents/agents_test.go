package agents_test

import (
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/programstatus"
)

func TestMarkOf(t *testing.T) {
	const idle, working, done, blocked, failed = programstatus.Idle, programstatus.Working, programstatus.Done, programstatus.Blocked, programstatus.Error
	for _, tt := range []struct {
		name string
		// reported is each record's state, by its id.
		reported map[string]programstatus.State
		want     agents.Mark
	}{
		{"no report is a shell", nil, agents.Shell},
		{"idle", map[string]programstatus.State{"": idle}, agents.Idle},
		{"working", map[string]programstatus.State{"": working}, agents.Working},
		{"done", map[string]programstatus.State{"": done}, agents.Finished},
		{"blocked", map[string]programstatus.State{"": blocked}, agents.Asking},
		{"an error asks", map[string]programstatus.State{"": failed}, agents.Asking},
		{"a record blocked anywhere asks, whatever its root says", map[string]programstatus.State{"": working, "a/b": blocked, "c": done}, agents.Asking},
		{"the root speaks for what is beneath it", map[string]programstatus.State{"": idle, "a": working, "b": done}, agents.Idle},
		{"a root at work speaks for a failure beneath it", map[string]programstatus.State{"": working, "a": failed}, agents.Working},
		{"with no root, a failure presses most", map[string]programstatus.State{"a": done, "b": failed, "c": working}, agents.Asking},
		{"then one done", map[string]programstatus.State{"a": working, "b": done, "c": idle}, agents.Finished},
		{"then one at work", map[string]programstatus.State{"a": working, "b": idle}, agents.Working},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var r programstatus.Records
			for id, state := range tt.reported {
				r.Apply(programstatus.Report{State: state, ID: id}, time.Now())
			}
			if got := agents.MarkOf(&r); got != tt.want {
				t.Errorf("MarkOf(%v) = %s, want %s", tt.reported, got, tt.want)
			}
		})
	}
}
