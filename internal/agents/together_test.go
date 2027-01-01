package agents_test

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/programstatus"
)

// helper has the terminal together with program, and suspended is another agent
// of the session's.
var (
	helper    = backend.Process{PID: 4243, Started: created}
	suspended = backend.Process{PID: 4141, Started: created}
)

// table is the processes running, by pid.
type table map[int]proctable.Process

const (
	front      = 1
	background = 2
)

// running is each of programs in the process group group, of the session's
// terminal, which front has.
func (procs table) running(group int, programs ...backend.Process) table {
	for _, p := range programs {
		procs[p.PID] = proctable.Process{PID: p.PID, Started: p.Started, Command: "agent", Group: group, Terminal: true, ForegroundGroup: front}
	}
	return procs
}

// stopped suspends each of programs.
func (procs table) stopped(programs ...backend.Process) table {
	for _, program := range programs {
		p := procs[program.PID]
		p.Stopped = true
		procs[program.PID] = p
	}
	return procs
}

// as has program run command, leading a group of its own, as a shell typed at does.
func (procs table) as(command string, program backend.Process) table {
	p := procs[program.PID]
	if p.Command = command; p.Group == p.ForegroundGroup {
		p.ForegroundGroup = p.PID
	}
	p.Group = p.PID
	procs[program.PID] = p
	return procs
}

// waitedOn has program wait on a shell of its own, whose job has the terminal.
func (procs table) waitedOn(program backend.Process) table {
	const shell, job = 7001, 7002
	procs[shell] = proctable.Process{PID: shell, PPID: program.PID, Command: "zsh", Group: shell, Terminal: true, ForegroundGroup: front}
	procs[job] = proctable.Process{PID: job, PPID: shell, Command: "vim", Group: front, Terminal: true, ForegroundGroup: front}
	return procs
}

// processes reads procs, a pid in unread failing its read, and any listing.
func (procs table) processes(unread ...int) agents.Processes {
	return agents.Processes{
		Read: func(pid int) (proctable.Process, error) {
			if slices.Contains(unread, pid) {
				return proctable.Process{}, errors.New("operation not permitted")
			}
			if p, ok := procs[pid]; ok {
				return p, nil
			}
			return proctable.Process{}, proctable.ErrGone
		},
		List: func() ([]proctable.Process, error) {
			if len(unread) > 0 {
				return nil, errors.New("sysctl failed")
			}
			return slices.Collect(maps.Values(procs)), nil
		},
	}
}

// judged reads held back from its file over procs, a pid in unread failing its
// read.
func judged(t *testing.T, held agents.Record, lookedAt time.Time, procs table, unread ...int) agents.Sessions {
	t.Helper()
	dir := t.TempDir()
	if !lookedAt.IsZero() {
		lookAt(t, dir, lookedAt)
	}
	write(t, dir, agents.Records{session: held})
	judge := agents.In(dir)
	judge.Processes = procs.processes(unread...)
	sessions, err := judge.Read()
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	return sessions
}

// Any of several programs that had the terminal together may be the one that
// reported, so what was said stands while one of them runs with it, or is stopped
// till it has it again.
func TestOneOfSeveralProgramsReports(t *testing.T) {
	together := func(reports ...programstatus.Report) agents.Record {
		held := record(reports...)
		held.Others = []backend.Process{helper}
		return held
	}
	again := helper
	again.Started = created.Add(time.Second)
	for _, tt := range []struct {
		name   string
		procs  table
		unread []int
		stands agents.Mark
		work   agents.Work
	}{
		{"all there", table{}.running(front, program, helper), nil, agents.Working, agents.AtWork},
		{"the first there alone", table{}.running(front, program), nil, agents.Working, agents.AtWork},
		{"another there alone", table{}.running(front, helper), nil, agents.Working, agents.AtWork},
		{"one there, one unread", table{}.running(front, program), []int{helper.PID}, agents.Working, agents.AtWork},
		{"suspended together", table{}.running(background, program, helper).stopped(program, helper), nil, agents.Working, agents.AtWork},
		{"suspended, though one runs on", table{}.running(background, program, helper).stopped(helper), nil, agents.Working, agents.AtWork},
		{"running on together without the terminal, as a job in the background", table{}.running(background, program, helper), nil, agents.Shell, agents.NotAtWork},
		{"running on so, as far as can be told", table{}.running(background, program, helper), []int{suspended.PID}, agents.Shell, agents.WorkUntold},
		{"one left running without the terminal", table{}.running(background, helper), nil, agents.Shell, agents.NotAtWork},
		{"one that waits on a shell with the terminal, whose own group hasn't it", table{}.running(background, helper).waitedOn(helper), nil, agents.Working, agents.AtWork},
		{"one gone, one unread", table{}, []int{helper.PID}, agents.Shell, agents.WorkUntold},
		{"all gone", table{}, nil, agents.Shell, agents.NotAtWork},
		{"one's pid another's since", table{}.running(front, again), nil, agents.Shell, agents.NotAtWork},
		{"one become a shell, the rest gone", table{}.running(front, helper).as("zsh", helper), nil, agents.Shell, agents.NotAtWork},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sessions := judged(t, together(at(working, "")), time.Time{}, tt.procs, tt.unread...)
			if got := sessions.Doing(session, created, sessionPID).Mark; got != tt.stands {
				t.Errorf("at work it is %s, want %s", got, tt.stands)
			}
			if got := sessions.Work(session, created, sessionPID, foreground.Jobs{}); got != tt.work {
				t.Errorf("Work = %+v, want %+v", got, tt.work)
			}
			wantAsk := agents.Shell
			if tt.stands != agents.Shell {
				wantAsk = agents.Asking
			}
			if got := judged(t, together(at(blocked, "")), time.Time{}, tt.procs, tt.unread...).Doing(session, created, sessionPID).Mark; got != wantAsk {
				t.Errorf("blocked it is %s, want %s", got, wantAsk)
			}
			for state, mark := range map[programstatus.State]agents.Mark{done: agents.Waiting, failed: agents.Asking} {
				if got := judged(t, together(at(state, "")), time.Time{}, tt.procs, tt.unread...).Doing(session, created, sessionPID).Mark; got != mark {
					t.Errorf("%s and not looked at it is %s, want %s", state, got, mark)
				}
			}
			looked, since := agents.Shell, time.Time{}
			if tt.stands != agents.Shell {
				looked, since = agents.Waiting, minute(0)
			}
			assertDoing(t, judged(t, together(at(done, "")), minute(1), tt.procs, tt.unread...).Doing(session, created, sessionPID), looked, since)
		})
	}
}

// One program alone that runs on in the background may be at work whatever it
// said last, since a report it makes there may be
// nobody's.
func TestOneAloneInTheBackgroundMayBeAtWork(t *testing.T) {
	for state, mark := range map[programstatus.State]agents.Mark{idle: agents.Waiting, working: agents.Working, blocked: agents.Asking, done: agents.Waiting, failed: agents.Asking} {
		inBackground := agents.WorkUntold
		if state == working {
			inBackground = agents.AtWork
		}
		for _, tt := range []struct {
			name   string
			procs  table
			unread []int
			work   agents.Work
		}{
			{"in the background", table{}.running(background, program), nil, inBackground},
			{"in the background, the rest unread", table{}.running(background, program), []int{helper.PID}, inBackground},
			{"suspended", table{}.running(background, program).stopped(program), nil, atWork(state)},
			{"with the terminal", table{}.running(front, program), nil, atWork(state)},
			{"waiting on a shell with the terminal", table{}.running(background, program).waitedOn(program), nil, atWork(state)},
		} {
			t.Run(state.String()+" "+tt.name, func(t *testing.T) {
				sessions := judged(t, record(at(state, "")), time.Time{}, tt.procs, tt.unread...)
				if got := sessions.Work(session, created, sessionPID, foreground.Jobs{}); got != tt.work {
					t.Errorf("Work = %+v, want %+v", got, tt.work)
				}
				assertDoing(t, sessions.Doing(session, created, sessionPID), mark, minute(0))
			})
		}
	}
}

func atWork(state programstatus.State) agents.Work {
	if state == working {
		return agents.AtWork
	}
	return agents.NotAtWork
}

// The processes are listed only where one read alone can't say, and then once
// for every session judged by the one reading.
func TestJudgingListsTheProcessesOnceAtMost(t *testing.T) {
	for _, tt := range []struct {
		name     string
		place    func(table, backend.Process)
		listings int
	}{
		{"never for those suspended", func(procs table, p backend.Process) { procs.running(background, p).stopped(p) }, 0},
		{"once for those in the background", func(procs table, p backend.Process) { procs.running(background, p) }, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, names, procs, records := t.TempDir(), []string{"api-x7Kd9a", "docs-Rf4TmZ"}, table{}.running(front, program), agents.Records{}
			held := record(at(idle, ""))
			for i := range 8 {
				p := backend.Process{PID: 5000 + i, Started: created}
				tt.place(procs, p)
				held.Behind = append(held.Behind, agents.Record{Created: created, PID: sessionPID, Program: p, Said: said(at(idle, ""))})
			}
			for _, name := range names {
				records[name] = held
			}
			write(t, dir, records)
			judge, listings := agents.In(dir), 0
			judge.Processes.Read = func(pid int) (proctable.Process, error) { return procs[pid], nil }
			judge.Processes.List = func() ([]proctable.Process, error) {
				listings++
				return slices.Collect(maps.Values(procs)), nil
			}
			for reading := 1; reading <= 2; reading++ {
				sessions, err := judge.Read()
				if err != nil {
					t.Fatal(err)
				}
				for _, name := range names {
					sessions.Doing(name, created, sessionPID)
					sessions.Work(name, created, sessionPID, foreground.Jobs{})
				}
				if want := reading * tt.listings; listings != want {
					t.Errorf("after reading %d the processes were listed %d times, want %d", reading, listings, want)
				}
			}
		})
	}
}

// A program read just before it gives its shell's job the terminal is judged as
// the listing has it.
func TestTheListingSaysWhereATerminalIs(t *testing.T) {
	procs := table{}.running(background, suspended).waitedOn(suspended)
	held := record(at(idle, ""))
	held.Behind = []agents.Record{{Created: created, PID: sessionPID, Program: suspended, Said: said(at(blocked, ""))}}
	dir := t.TempDir()
	write(t, dir, agents.Records{session: held})
	judge := agents.In(dir)
	judge.Processes.Read = func(pid int) (proctable.Process, error) {
		p, ok := procs[pid]
		if !ok {
			return p, proctable.ErrGone
		}
		p.ForegroundGroup = sessionPID
		return p, nil
	}
	judge.Processes.List = func() ([]proctable.Process, error) { return slices.Collect(maps.Values(procs)), nil }
	sessions, err := judge.Read()
	if err != nil {
		t.Fatal(err)
	}
	if got := sessions.Work(session, created, sessionPID, foreground.Jobs{}); got != agents.NotAtWork {
		t.Errorf("Work = %+v, want none, its question with the terminal", got)
	}

	another := procs[suspended.PID]
	another.Started = created.Add(time.Second)
	read := procs[suspended.PID]
	judge.Processes.Read = func(int) (proctable.Process, error) { return read, nil }
	procs[suspended.PID] = another
	if sessions, err = judge.Read(); err != nil {
		t.Fatal(err)
	}
	if got := sessions.Work(session, created, sessionPID, foreground.Jobs{}); got != agents.WorkUntold {
		t.Errorf("Work = %+v, want nothing told, its pid another's by the listing", got)
	}
}

// What is reported with no program on the terminal can only be the word of one
// that runs on in the background.
func TestMaySpeak(t *testing.T) {
	alone, together := record(), record()
	together.Others = []backend.Process{helper}
	for _, tt := range []struct {
		name   string
		held   agents.Record
		procs  table
		unread []int
		want   bool
	}{
		{"one in the background", alone, table{}.running(background, program), nil, true},
		{"one suspended", alone, table{}.running(background, program).stopped(program), nil, false},
		{"one gone", alone, table{}, nil, false},
		{"one that can't be read", alone, table{}.running(background, program), []int{program.PID}, false},
		{"several in the background", together, table{}.running(background, program, helper), nil, false},
		{"several, one of them suspended", together, table{}.running(background, program, helper).stopped(helper), nil, false},
		{"nobody", agents.Record{}, table{}, nil, false},
	} {
		if got := tt.procs.processes(tt.unread...).Reading().MaySpeak(tt.held); got != tt.want {
			t.Errorf("%s: MaySpeak = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// Of a crowd nothing says which program reports, so it shows nothing but how work
// ended, and nobody can tell of its work till none of it has the terminal.
func TestOneOfACrowdReports(t *testing.T) {
	crowd := func(state programstatus.State) agents.Record {
		held := record(at(state, ""))
		held.Program, held.Crowd = backend.Process{}, front
		return held
	}
	elsewhere := func(p proctable.Process) table {
		p.PID, p.ForegroundGroup = helper.PID, background
		p.Group, p.Terminal = front, true
		return table{helper.PID: p}
	}
	for _, tt := range []struct {
		name  string
		procs table
		work  agents.Work
	}{
		{"with the terminal", table{}.running(front, helper), agents.WorkUntold},
		{"suspended", elsewhere(proctable.Process{Command: "agent", Stopped: true}), agents.WorkUntold},
		{"running on in the background", elsewhere(proctable.Process{Command: "agent"}), agents.NotAtWork},
		{"exiting", elsewhere(proctable.Process{Command: "agent", Stopped: true, Gone: true}), agents.NotAtWork},
		{"but for its shell gone", table{}.running(front, helper).as("sh", helper), agents.NotAtWork},
		{"gone", table{}, agents.NotAtWork},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sessions := judged(t, crowd(working), time.Time{}, tt.procs)
			assertDoing(t, sessions.Doing(session, created, sessionPID), agents.Shell, time.Time{})
			if got := sessions.Work(session, created, sessionPID, foreground.Jobs{}); got != tt.work {
				t.Errorf("Work = %+v, want %+v", got, tt.work)
			}
			assertDoing(t, judged(t, crowd(done), time.Time{}, tt.procs).Doing(session, created, sessionPID), agents.Waiting, minute(0))
			assertDoing(t, judged(t, crowd(done), minute(1), tt.procs).Doing(session, created, sessionPID), agents.Shell, time.Time{})
		})
	}
	t.Run("and with the processes unread", func(t *testing.T) {
		if got := judged(t, crowd(working), time.Time{}, nil, helper.PID).Work(session, created, sessionPID, foreground.Jobs{}); got != agents.WorkUntold {
			t.Errorf("Work = %+v, want nothing told", got)
		}
	})
}

// What a program behind the last to report said stands while that has the
// terminal again, or while the last has nothing left to say.
func TestAProgramBehindTheLastToReport(t *testing.T) {
	// behind is what program last said, and suspended before it.
	behind := func(last, before programstatus.Records) agents.Record {
		held := record()
		held.Said = last
		held.Behind = []agents.Record{{Created: created, PID: sessionPID, Program: suspended, Said: before}}
		return held
	}
	for _, tt := range []struct {
		name         string
		last, before programstatus.Records
		lookedAt     time.Time
		procs        table
		want         agents.Mark
		work         agents.Work
	}{
		{"the last with the terminal speaks", said(at(idle, "")), said(at(blocked, "")), time.Time{}, table{}.running(front, program).running(background, suspended).stopped(suspended), agents.Waiting, agents.NotAtWork},
		{"even with the one behind there beside it", said(at(idle, "")), said(at(blocked, "")), time.Time{}, table{}.running(front, program, suspended), agents.Waiting, agents.NotAtWork},
		{"though one behind it is at work, which counts", said(at(idle, "")), said(at(working, "")), time.Time{}, table{}.running(front, program).running(background, suspended).stopped(suspended), agents.Waiting, agents.AtWork},
		{"the one behind with the terminal again speaks", said(at(working, "")), said(at(blocked, "")), time.Time{}, table{}.running(background, program).stopped(program).running(front, suspended), agents.Asking, agents.AtWork},
		{"and with the last gone", said(at(working, "")), said(at(blocked, "")), time.Time{}, table{}.running(front, suspended), agents.Asking, agents.NotAtWork},
		{"and as one that waits on a shell of its own there", said(at(working, "")), said(at(blocked, "")), time.Time{}, table{}.running(background, program, suspended).stopped(program).waitedOn(suspended), agents.Asking, agents.AtWork},
		{"over what the last finished", said(at(done, "")), said(at(working, "")), time.Time{}, table{}.running(front, suspended), agents.Working, agents.AtWork},
		{"with a part of its own at work too", said(at(done, "")), said(at(working, "a")), time.Time{}, table{}.running(front, suspended), agents.Working, agents.AtWork},
		{"but not with its parts at rest and no word of its own", said(at(done, "")), said(at(idle, "a")), time.Time{}, table{}.running(front, suspended), agents.Waiting, agents.NotAtWork},
		{"at the prompt, what the last finished speaks", said(at(done, "")), said(at(blocked, "")), time.Time{}, table{}.running(background, suspended).stopped(suspended), agents.Waiting, agents.NotAtWork},
		{"on in the background, it may be at work", said(at(idle, "")), said(at(idle, "")), time.Time{}, table{}.running(front, program).running(background, suspended), agents.Waiting, agents.WorkUntold},
		{"though it has said nothing that is kept", said(at(idle, "")), nil, time.Time{}, table{}.running(front, program).running(background, suspended), agents.Waiting, agents.WorkUntold},
		{"which another known to be at work settles", said(at(working, "")), said(at(idle, "")), time.Time{}, table{}.running(front, program).running(background, suspended), agents.Working, agents.AtWork},
		{"until somebody looks", said(at(done, "")), said(at(blocked, "")), minute(1), table{}.running(background, suspended).stopped(suspended), agents.Asking, agents.NotAtWork},
		{"gone, it says nothing, however its work ended", said(at(idle, "")), said(at(done, ""), at(working, "a")), time.Time{}, table{}, agents.Shell, agents.NotAtWork},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sessions := judged(t, behind(tt.last, tt.before), tt.lookedAt, tt.procs)
			if got := sessions.Doing(session, created, sessionPID).Mark; got != tt.want {
				t.Errorf("Doing = %s, want %s", got, tt.want)
			}
			if got := sessions.Work(session, created, sessionPID, foreground.Jobs{}); got != tt.work {
				t.Errorf("Work = %+v, want %+v", got, tt.work)
			}
		})
	}

	t.Run("its parts at rest speak from when they were, once what the last finished is looked at", func(t *testing.T) {
		held, there := behind(said(at(cleared, ""), at(done, "")), said(at(idle, "a"))), table{}.running(front, suspended)
		assertDoing(t, judged(t, held, time.Time{}, there).Doing(session, created, sessionPID), agents.Waiting, minute(1))
		assertDoing(t, judged(t, held, minute(2), there).Doing(session, created, sessionPID), agents.Waiting, minute(0))
	})
	t.Run("once the session has ended it is what the last said, or the one behind with nothing said since", func(t *testing.T) {
		assertDoing(t, judged(t, behind(said(at(idle, "")), said(at(blocked, ""))), time.Time{}, nil).Last(session, created, sessionPID), agents.Waiting, minute(0))
		assertDoing(t, judged(t, behind(nil, said(at(blocked, ""))), time.Time{}, nil).Last(session, created, sessionPID), agents.Asking, minute(0))
	})
	t.Run("nobody can tell of the work of one that can't be read", func(t *testing.T) {
		held := behind(said(at(idle, "")), said(at(working, "")))
		if got := judged(t, held, time.Time{}, table{}.running(front, program), suspended.PID).Work(session, created, sessionPID, foreground.Jobs{}); got != agents.WorkUntold {
			t.Errorf("Work = %+v, want nothing told", got)
		}
	})
}
