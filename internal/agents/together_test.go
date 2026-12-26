package agents_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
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
	foreground = 1
	background = 2
)

// running is each of programs in the process group group, of the session's
// terminal, which foreground has.
func (procs table) running(group int, programs ...backend.Process) table {
	for _, p := range programs {
		procs[p.PID] = proctable.Process{PID: p.PID, Started: p.Started, Command: "agent", Group: group, Terminal: true, ForegroundGroup: foreground}
	}
	return procs
}

func (procs table) as(command string, program backend.Process) table {
	p := procs[program.PID]
	p.Command = command
	procs[program.PID] = p
	return procs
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
	judge.Process = func(pid int) (proctable.Process, error) {
		if slices.Contains(unread, pid) {
			return proctable.Process{}, errors.New("operation not permitted")
		}
		if p, ok := procs[pid]; ok {
			return p, nil
		}
		return proctable.Process{}, proctable.ErrGone
	}
	sessions, err := judge.Read()
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	return sessions
}

// Any of several programs that had the terminal together may be the one that
// reported, so what was said stands as long as they have it, and any of them runs.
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
		{"all there", table{}.running(foreground, program, helper), nil, agents.Working, agents.AtWork},
		{"the first there alone", table{}.running(foreground, program), nil, agents.Working, agents.AtWork},
		{"another there alone", table{}.running(foreground, helper), nil, agents.Working, agents.AtWork},
		{"one there, one unread", table{}.running(foreground, program), []int{helper.PID}, agents.Working, agents.AtWork},
		{"suspended together", table{}.running(background, program, helper), nil, agents.Shell, agents.WorkUntold},
		{"one left running without the terminal", table{}.running(background, helper), nil, agents.Shell, agents.WorkUntold},
		{"one gone, one unread", table{}, []int{helper.PID}, agents.Shell, agents.WorkUntold},
		{"all gone", table{}, nil, agents.Shell, agents.NotAtWork},
		{"one's pid another's since", table{}.running(foreground, again), nil, agents.Shell, agents.NotAtWork},
		{"one become a shell, the rest gone", table{}.running(foreground, helper).as("zsh", helper), nil, agents.Shell, agents.NotAtWork},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sessions := judged(t, together(at(working, "")), time.Time{}, tt.procs, tt.unread...)
			if got := sessions.Doing(session, created, sessionPID).Mark; got != tt.stands {
				t.Errorf("at work it is %s, want %s", got, tt.stands)
			}
			if got := sessions.Work(session, created, sessionPID); got != tt.work {
				t.Errorf("Work = %d, want %d", got, tt.work)
			}
			wantAsk := agents.Shell
			if tt.stands != agents.Shell {
				wantAsk = agents.Asking
			}
			if got := judged(t, together(at(blocked, "")), time.Time{}, tt.procs, tt.unread...).Doing(session, created, sessionPID).Mark; got != wantAsk {
				t.Errorf("blocked it is %s, want %s", got, wantAsk)
			}
			for state, mark := range map[programstatus.State]agents.Mark{done: agents.Finished, failed: agents.Asking} {
				if got := judged(t, together(at(state, "")), time.Time{}, tt.procs, tt.unread...).Doing(session, created, sessionPID).Mark; got != mark {
					t.Errorf("%s and not looked at it is %s, want %s", state, got, mark)
				}
			}
		})
	}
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
		{"the last with the terminal speaks", said(at(idle, "")), said(at(blocked, "")), time.Time{}, table{}.running(foreground, program).running(background, suspended), agents.Idle, agents.NotAtWork},
		{"though one behind it is at work, which counts", said(at(idle, "")), said(at(working, "")), time.Time{}, table{}.running(foreground, program).running(background, suspended), agents.Idle, agents.AtWork},
		{"the one behind with the terminal again speaks", said(at(working, "")), said(at(blocked, "")), time.Time{}, table{}.running(background, program).running(foreground, suspended), agents.Asking, agents.AtWork},
		{"and with the last gone", said(at(working, "")), said(at(blocked, "")), time.Time{}, table{}.running(foreground, suspended), agents.Asking, agents.NotAtWork},
		{"over what the last finished", said(at(done, "")), said(at(working, "")), time.Time{}, table{}.running(foreground, suspended), agents.Working, agents.AtWork},
		{"but not over what it finished with no word of the program's own", said(at(done, "")), said(at(working, "a")), time.Time{}, table{}.running(foreground, suspended), agents.Finished, agents.AtWork},
		{"until that is looked at", said(at(done, "")), said(at(working, "a")), minute(1), table{}.running(foreground, suspended), agents.Working, agents.AtWork},
		{"at the prompt, what the last finished speaks", said(at(done, "")), said(at(blocked, "")), time.Time{}, table{}.running(background, suspended), agents.Finished, agents.NotAtWork},
		{"until somebody looks", said(at(done, "")), said(at(blocked, "")), minute(1), table{}.running(background, suspended), agents.Asking, agents.NotAtWork},
		{"gone, it says nothing, however its work ended", said(at(idle, "")), said(at(done, ""), at(working, "a")), time.Time{}, table{}, agents.Shell, agents.NotAtWork},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sessions := judged(t, behind(tt.last, tt.before), tt.lookedAt, tt.procs)
			if got := sessions.Doing(session, created, sessionPID).Mark; got != tt.want {
				t.Errorf("Doing = %s, want %s", got, tt.want)
			}
			if got := sessions.Work(session, created, sessionPID); got != tt.work {
				t.Errorf("Work = %d, want %d", got, tt.work)
			}
		})
	}

	t.Run("once the session has ended it is what the last said, or the one behind with nothing said since", func(t *testing.T) {
		assertDoing(t, judged(t, behind(said(at(idle, "")), said(at(blocked, ""))), time.Time{}, nil).Last(session, created, sessionPID), agents.Idle, minute(0))
		assertDoing(t, judged(t, behind(nil, said(at(blocked, ""))), time.Time{}, nil).Last(session, created, sessionPID), agents.Asking, minute(0))
	})
	t.Run("nobody can tell of the work of one that can't be read", func(t *testing.T) {
		held := behind(said(at(idle, "")), said(at(working, "")))
		if got := judged(t, held, time.Time{}, table{}.running(foreground, program), suspended.PID).Work(session, created, sessionPID); got != agents.WorkUntold {
			t.Errorf("Work = %d, want nothing told", got)
		}
	})
}
