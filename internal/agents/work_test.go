package agents_test

import (
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/programstatus"
)

// jobOf is p as a session runs it, called name.
func jobOf(name string, p backend.Process) foreground.Job {
	return foreground.Job{Name: name, PID: p.PID, Started: p.Started}
}

func jobs(there ...foreground.Job) foreground.Jobs { return foreground.Jobs{There: there} }

// Whatever a session runs is work, but for an agent that has said it is at none.
func TestWorkIsWhateverNoAgentHasSaidIsAtRest(t *testing.T) {
	build, agent := jobOf("npm", helper), jobOf("agent", program)
	editor := jobOf("vim", helper)
	editor.Suspended = true
	paused := agent
	paused.Suspended = true
	nameless, unseen := jobOf("", helper), foreground.Jobs{Untold: true}
	editing := agents.Runs(editor)
	if !editing.Suspended || editing.Program != "vim" {
		t.Fatalf("Runs(%+v) = %+v", editor, editing)
	}
	there := func() table { return table{}.running(front, program, helper) }
	away := func() table { return table{}.running(background, program).stopped(program) }

	for _, tt := range []struct {
		name string
		runs foreground.Jobs
		want agents.Work
	}{
		{"a shell at its prompt", jobs(), agents.NotAtWork},
		{"a program", jobs(build), agents.Runs(build)},
		{"one suspended at the prompt", jobs(editor), editing},
		{"one there and one suspended", jobs(build, editor), agents.Runs(build)},
		{"one of no name that can be shown", jobs(nameless), agents.RunsUntold},
		{"one that can't be told", unseen, agents.RunsUntold},
		{"one suspended, and one there that can't be told", foreground.Jobs{There: []foreground.Job{editor}, Untold: true}, editing},
	} {
		t.Run("no agent heard, "+tt.name, func(t *testing.T) {
			sessions := judged(t, record(at(idle, "")), time.Time{}, there())
			if got := sessions.Work("web-Qm3pLz", created, 7, tt.runs); got != tt.want {
				t.Errorf("Work = %+v, want %+v", got, tt.want)
			}
		})
	}

	for _, state := range []programstatus.State{idle, done, blocked, failed} {
		for _, tt := range []struct {
			name  string
			runs  foreground.Jobs
			procs table
			want  agents.Work
		}{
			{"there", jobs(agent), there(), agents.NotAtWork},
			{"suspended", jobs(paused), away(), agents.NotAtWork},
			{"there, a program beside it", jobs(agent, build), there(), agents.Runs(build)},
			{"there, an editor suspended", jobs(agent, editor), there(), editing},
			{"suspended, a program there", jobs(build, paused), away(), agents.Runs(build)},
			{"suspended, what is there not told", foreground.Jobs{There: []foreground.Job{paused}, Untold: true}, away(), agents.RunsUntold},
			{"gone, another program there", jobs(build), table{}, agents.Runs(build)},
			{"gone, another with its pid there", jobs(jobOf("npm", backend.Process{PID: program.PID, Started: created.Add(time.Second)})), there(), agents.Runs(build)},
			{"in the background, at the prompt", jobs(), table{}.running(background, program), agents.WorkUntold},
			{"in the background, a program there", jobs(build), table{}.running(background, program), agents.Runs(build)},
		} {
			t.Run(state.String()+" "+tt.name, func(t *testing.T) {
				if got := judged(t, record(at(state, "")), time.Time{}, tt.procs).Work(session, created, sessionPID, tt.runs); got != tt.want {
					t.Errorf("Work = %+v, want %+v", got, tt.want)
				}
			})
		}
	}

	untraced := record(at(cleared, ""), at(idle, ""))
	untraced.Untraced = minute(1)
	together := record(at(idle, ""))
	together.Others = []backend.Process{helper}
	left := record(at(done, ""))
	left.Said[0].Left = true
	for _, tt := range []struct {
		name string
		held agents.Record
		runs foreground.Jobs
		want agents.Work
	}{
		{"an agent at work says so over what else runs", record(at(working, "")), jobs(build, agent), agents.AtWork},
		{"one that asks, a part at work", record(at(blocked, ""), at(working, "a")), jobs(agent), agents.AtWork},
		{"one that has said nothing that stands", record(at(idle, ""), at(cleared, "")), jobs(agent), agents.Runs(agent)},
		{"one there after another finished, and heard to say nothing", left, jobs(agent), agents.Runs(agent)},
		{"rest that may be another program's", untraced, jobs(agent), agents.Runs(agent)},
		{"rest that either of two may have said", together, jobs(agent, build), agents.Runs(agent)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := judged(t, tt.held, time.Time{}, there()).Work(session, created, sessionPID, tt.runs); got != tt.want {
				t.Errorf("Work = %+v, want %+v", got, tt.want)
			}
		})
	}

	t.Run("each of two agents speaks for itself", func(t *testing.T) {
		held := record(at(idle, ""))
		held.Behind = []agents.Record{{Created: created, PID: sessionPID, Program: suspended, Said: said(at(blocked, ""))}}
		procs := table{}.running(front, program).running(background, suspended).stopped(suspended)
		other := jobOf("agent", suspended)
		other.Suspended = true
		if got := judged(t, held, time.Time{}, procs).Work(session, created, sessionPID, jobs(agent, other)); got != agents.NotAtWork {
			t.Errorf("Work = %+v, want none", got)
		}
	})
}
