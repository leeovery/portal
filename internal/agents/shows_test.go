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
	// argv is each process's, one with none failing its read.
	argv map[int][]string
	// input is why a process reads no terminal, nil for none said.
	input map[int]error
	reads map[int]int
	lists int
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

func (procs *processes) readArgs(pid int) (proctable.Args, error) {
	argv, ok := procs.argv[pid]
	if !ok {
		return proctable.Args{}, errors.New("sysctl refused")
	}
	return proctable.Args{Argv: argv}, nil
}

func (procs *processes) readsTerminal(pid int) (bool, error) {
	err, elsewhere := procs.input[pid]
	return !elsewhere, err
}

// reading has program read something other than the terminal, or fail with err as that
// is asked.
func (procs *processes) reading(program backend.Process, err error) *processes {
	procs.input = map[int]error{program.PID: err}
	return procs
}

// under is procs with the session's own process, a shell exec'd with argv, which
// front has the terminal of where it is at its prompt.
func (procs *processes) under(group int, argv ...string) *processes {
	own := backend.Process{PID: sessionPID, Started: created}
	if procs.table == nil {
		procs.table = table{}
	}
	procs.running(group, own).as("zsh", own)
	return procs.exec(own, argv...)
}

// exec has program exec'd with argv.
func (procs *processes) exec(program backend.Process, argv ...string) *processes {
	if procs.argv == nil {
		procs.argv = map[int][]string{}
	}
	procs.argv[program.PID] = argv
	return procs
}

// sessions is one reading of records by procs.
func (procs *processes) sessions(t *testing.T, records agents.Records) agents.Sessions {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, records)
	judge := agents.In(dir)
	judge.Processes = agents.Processes{Read: procs.read, ReadArgs: procs.readArgs, ReadsTerminal: procs.readsTerminal, List: func() ([]proctable.Process, error) {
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
	running, shell := agents.Doing{Mark: agents.Unheard, Program: "npm"}, agents.Doing{}
	reused := backend.Process{PID: program.PID, Started: program.Started.Add(time.Second)}
	own := foreground.State{Program: "npm", PID: sessionPID, Started: created}
	piped := table{}.running(front, program).as("bash", program)
	inPipe := piped[program.PID]
	inPipe.Group, inPipe.ForegroundGroup = front, front
	piped[program.PID] = inPipe
	unreadProgram := (&processes{unread: map[int]bool{program.PID: true}}).under(front, "-zsh")
	unread := (&processes{}).under(front, "-zsh")
	unread.unread = map[int]bool{sessionPID: true}
	for _, tt := range []struct {
		name  string
		procs *processes
		has   foreground.State
		want  agents.Doing
	}{
		{"names the program found there", &processes{table: table{}.running(front, program)}, npm, running},
		{"one that can't be read too", &processes{unread: map[int]bool{program.PID: true}}, npm, running},
		{"one that runs without its terminal, its session's own process gone", &processes{table: table{}.running(background, program)}, npm, running},
		{"one whose own job has the terminal too", (&processes{table: table{}.running(background, program)}).under(background, "-zsh"), npm, running},
		{"a script", (&processes{table: table{}.running(front, program).as("bash", program)}).exec(program, "bash", "./npm"), npm, running},
		{"a shell given a command", (&processes{}).under(front, "sh", "-c", "read answer"), own, running},

		{"a shell fed its commands", (&processes{table: table{}.running(front, program).as("bash", program)}).exec(program, "bash").reading(program, nil), npm, running},
		{"one fed them by a pipe, at a line that reads the terminal", (&processes{table: piped}).exec(program, "bash"), npm, running},
		{"one whose input can't be read", (&processes{table: table{}.running(front, program).as("bash", program)}).exec(program, "bash").reading(program, errors.New("EPERM")), npm, running},
		{"a shell whose arguments can't be read", &processes{table: table{}.running(front, program).as("bash", program)}, npm, running},
		{"a program whose arguments read as a shell's at its prompt", (&processes{table: table{}.running(front, program)}).exec(program, "npm"), npm, running},

		{"the program, where whether it runs can't be read, whatever has its terminal", unreadProgram, npm, running},

		{"a shell once that has gone", (&processes{}).under(front, "-zsh"), npm, shell},
		{"a shell once its pid is another's", (&processes{table: table{}.running(front, reused)}).under(front, "-zsh"), npm, shell},
		{"a shell once it has become one", (&processes{table: table{}.running(front, program).as("zsh", program)}).exec(program, "zsh"), npm, shell},
		{"a shell once the one given a command has gone on to its prompt", (&processes{}).under(front, "-zsh"), own, shell},
		{"a shell while it is suspended", (&processes{table: table{}.running(background, program).stopped(program)}).under(front, "-zsh"), npm, shell},
		{"a shell once its session has gone too", &processes{}, npm, shell},

		{"the program gone, while another has its terminal", (&processes{}).under(background, "-zsh"), npm, running},
		{"the program gone, while its session's own shell runs a command", (&processes{}).under(front, "sh", "-c", "npm; vim"), npm, running},
		{"the program gone, while its session's own process can't be read", unread, npm, running},

		{"a shell at its prompt", &processes{}, foreground.AtPrompt(), shell},
		{"a shell, though nothing says so, with nothing known", &processes{}, foreground.State{}, agents.Doing{Untold: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sessions := tt.procs.sessions(t, nil)
			if got := sessions.Shows(session, created, sessionPID, tt.has); got != tt.want {
				t.Errorf("Shows(%+v) = %+v, want %+v", tt.has, got, tt.want)
			}
			if got, want := sessions.Still(sessionPID, tt.has).Program, tt.want.Program; got != want {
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
}

// What an agent said last loses to what was found there since, but for how its
// work ended.
func TestShowed_AnAgentHeard(t *testing.T) {
	since := func(name string, started time.Time) foreground.State {
		return foreground.State{Program: name, PID: 5150, Started: started}
	}
	script, vim := since("work.sh", minute(-1)), since("vim", minute(0).Add(time.Second))
	inParts := record(at(working, ""))
	inParts.Said.Apply(at(working, "part"), minute(1))
	behind := record(at(cleared, ""))
	behind.Program = helper
	behind.Behind = []agents.Record{record(at(working, ""))}
	endedBehind := behind
	endedBehind.Behind = []agents.Record{record(at(done, ""))}
	word := func(mark agents.Mark) agents.Doing { return agents.Doing{Mark: mark, Since: minute(0)} }
	for _, tt := range []struct {
		name  string
		heard agents.Record
		has   foreground.State
		want  agents.Doing
	}{
		{"its word, with the program that reported there", record(at(idle, "")), npm, word(agents.Idle)},
		{"its word, with the script that ran it there", record(at(working, "")), script, word(agents.Working)},
		{"its word, with a program that started before a part of it spoke", inParts, vim, word(agents.Working)},
		{"its word, with nothing known", record(at(working, "")), foreground.State{}, word(agents.Working)},
		{"its word, with one behind another there", behind, npm, word(agents.Working)},
		{"a prompt", record(at(idle, "")), foreground.AtPrompt(), agents.Doing{}},
		{"a program that started since", record(at(working, "")), vim, agents.Doing{Mark: agents.Unheard, Program: "vim"}},
		{"its finish, whatever is there", record(at(done, "")), foreground.AtPrompt(), word(agents.Finished)},
		{"its error, whatever is there", record(at(failed, "")), vim, word(agents.Asking)},
		{"no finish of one behind another", endedBehind, foreground.AtPrompt(), agents.Doing{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := (&processes{}).sessions(t, agents.Records{session: tt.heard}).Showed(session, created, sessionPID, tt.has)
			if !got.Since.Equal(tt.want.Since) {
				t.Errorf("Showed(%+v) = %+v, want %+v", tt.has, got, tt.want)
			}
			if got.Since = tt.want.Since; got != tt.want {
				t.Errorf("Showed(%+v) = %+v, want %+v", tt.has, got, tt.want)
			}
		})
	}
}

// An open list reads each second, so forty sessions cost forty reads, shared with
// what judging their agents asks, with one more for each program that has gone,
// and no listing.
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
			heard.Program, heard.PID = p, p.PID+1000
			records[name] = heard
		}
	}
	sessions := procs.sessions(t, records)

	for name, has := range has {
		own := has.PID + 1000
		sessions.Shows(name, created, own, has)
		sessions.Still(own, has)
	}

	if len(procs.reads) != 50 || procs.lists != 0 {
		t.Errorf("%d processes read and %d listings, want 50 and none", len(procs.reads), procs.lists)
	}
	for pid, n := range procs.reads {
		if n != 1 {
			t.Errorf("process %d read %d times, want once", pid, n)
		}
	}
}
