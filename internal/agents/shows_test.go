package agents_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/proctable"
)

// processes answers reads of one process alone, and counts them by pid.
type processes struct {
	table
	unread map[int]bool
	reads  map[int]int
	lists  int
}

func (procs *processes) read(pid int) (proctable.Process, error) {
	if procs.reads == nil {
		procs.reads = map[int]int{}
	}
	procs.reads[pid]++
	p, ok := procs.table[pid]
	switch {
	case procs.unread[pid]:
		return p, errors.New("sysctl refused")
	case !ok:
		return p, proctable.ErrGone
	}
	return p, nil
}

// sessions is one reading of records by procs.
func (procs *processes) sessions(t *testing.T, records agents.Records) agents.Sessions {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, records)
	judge := agents.In(dir)
	judge.Processes = agents.Processes{Read: procs.read, List: func() ([]proctable.Process, error) {
		procs.lists++
		return nil, errors.New("listed")
	}}
	sessions, err := judge.Read()
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	return sessions
}

// npm is what was found with the terminal of a session running program as npm.
var npm = foreground.State{Program: "npm", PID: program.PID, Started: program.Started}

func TestShows_ASessionWithNoAgentHeard(t *testing.T) {
	running := agents.Doing{Mark: agents.Unheard, Program: "npm"}
	reused := backend.Process{PID: program.PID, Started: program.Started.Add(time.Second)}
	for _, tt := range []struct {
		name  string
		procs *processes
		has   foreground.State
		want  agents.Doing
	}{
		{"names the program found there", &processes{table: table{}.running(front, program)}, npm, running},
		{"one suspended since too, until the next look", &processes{table: table{}.running(background, program).stopped(program)}, npm, running},
		{"one that can't be read too", &processes{unread: map[int]bool{program.PID: true}}, npm, running},
		{"a shell once that has gone", &processes{}, npm, agents.Doing{}},
		{"a shell once its pid is another's", &processes{table: table{}.running(front, reused)}, npm, agents.Doing{}},
		{"a shell once it has become one", &processes{table: table{}.running(front, program).as("zsh", program)}, npm, agents.Doing{}},
		{"a shell at its prompt", &processes{}, foreground.AtPrompt(), agents.Doing{}},
		{"a shell, though nothing says so, with nothing known", &processes{}, foreground.State{}, agents.Doing{Untold: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sessions := tt.procs.sessions(t, nil)
			if got := sessions.Shows(session, created, sessionPID, tt.has); got != tt.want {
				t.Errorf("Shows(%+v) = %+v, want %+v", tt.has, got, tt.want)
			}
			if got, want := sessions.Still(tt.has).Program, tt.want.Program; got != want {
				t.Errorf("Still(%+v) names %q, want %q", tt.has, got, want)
			}
			if tt.procs.lists != 0 {
				t.Error("the processes were listed, want one read alone")
			}
		})
	}
}

func TestShows_AnAgentHeard(t *testing.T) {
	t.Run("its word wins", func(t *testing.T) {
		procs := &processes{table: table{}.running(front, program)}
		got := procs.sessions(t, agents.Records{session: record(at(working, ""))}).Shows(session, created, sessionPID, npm)
		assertDoing(t, got, agents.Working, minute(0))
		if got.Program != "" {
			t.Errorf("it shows as %+v, want its word alone", got)
		}
	})
	t.Run("gone, its session is a shell at once, whatever the last look found", func(t *testing.T) {
		got := (&processes{}).sessions(t, agents.Records{session: record(at(working, ""))}).Shows(session, created, sessionPID, npm)
		assertDoing(t, got, agents.Shell, time.Time{})
	})
	t.Run("gone, with another program there since", func(t *testing.T) {
		after := backend.Process{PID: 5150, Started: created.Add(time.Minute)}
		vim := foreground.State{Program: "vim", PID: after.PID, Started: after.Started}
		procs := &processes{table: table{}.running(front, after)}
		got := procs.sessions(t, agents.Records{session: record(at(working, ""))}).Shows(session, created, sessionPID, vim)
		if got.Mark != agents.Unheard || got.Program != "vim" {
			t.Errorf("it shows as %+v, want vim running", got)
		}
	})
}

// The session has ended, and its program with it, so nothing is asked.
func TestShowed_IsWhatWasLastFound(t *testing.T) {
	procs := &processes{}
	sessions := procs.sessions(t, nil)
	for has, want := range map[foreground.State]agents.Doing{
		npm:                   {Mark: agents.Unheard, Program: "npm"},
		foreground.AtPrompt(): {},
		{}:                    {Untold: true},
	} {
		if got := sessions.Showed(session, created, sessionPID, has); got != want {
			t.Errorf("Showed(%+v) = %+v, want %+v", has, got, want)
		}
	}
	if len(procs.reads) != 0 {
		t.Errorf("read %v, want no process", procs.reads)
	}
	heard := procs.sessions(t, agents.Records{session: record(at(idle, ""))})
	assertDoing(t, heard.Showed(session, created, sessionPID, npm), agents.Idle, minute(0))
}

// An open list reads each second, so forty sessions cost forty reads at most,
// shared with what judging their agents asks, and no listing.
func TestAReadingAsksForEachProcessOnce(t *testing.T) {
	procs := &processes{table: table{}}
	records := agents.Records{}
	has := map[string]foreground.State{}
	for i := range 40 {
		name, p := fmt.Sprintf("s%02d", i), backend.Process{PID: 6000 + i, Started: created}
		has[name] = foreground.State{Program: "npm", PID: p.PID, Started: p.Started}
		if i%4 != 0 {
			procs.running(front, p)
		}
		if i%2 == 0 {
			heard := record(at(working, ""))
			heard.Program = p
			records[name] = heard
		}
	}
	sessions := procs.sessions(t, records)

	for name, has := range has {
		sessions.Shows(name, created, sessionPID, has)
		sessions.Still(has)
	}

	if len(procs.reads) != 40 || procs.lists != 0 {
		t.Errorf("%d processes read and %d listings, want 40 and none", len(procs.reads), procs.lists)
	}
	for pid, n := range procs.reads {
		if n != 1 {
			t.Errorf("process %d read %d times, want once", pid, n)
		}
	}
}
