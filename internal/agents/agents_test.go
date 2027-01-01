package agents_test

import (
	"errors"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/programstatus"
)

const idle, working, done, blocked, failed, cleared = programstatus.Idle, programstatus.Working, programstatus.Done, programstatus.Blocked, programstatus.Error, programstatus.Clear

// said is what reports leave, one a minute from created.
func said(reports ...programstatus.Report) programstatus.Records {
	var r programstatus.Records
	for i, report := range reports {
		r.Apply(report, minute(i))
	}
	return r
}

func at(state programstatus.State, id string) programstatus.Report {
	return programstatus.Report{State: state, ID: id}
}

func minute(n int) time.Time { return created.Add(time.Duration(n) * time.Minute) }

// process is how the program reads when it is looked for.
type process struct {
	name string
	proctable.Process
	err error
}

func programRuns() process {
	return process{"while its program runs", proctable.Process{PID: program.PID, Started: program.Started, Command: "agent", Group: program.PID, Terminal: true, ForegroundGroup: program.PID}, nil}
}

// programGone is each way the program can no longer be there.
func programGone() []process {
	another, shell, exiting := programRuns(), programRuns(), programRuns()
	another.name, another.Started = "once its program's pid is another's", program.Started.Add(time.Second)
	shell.name, shell.Command = "once its program has become the user's shell", "zsh"
	exiting.name, exiting.Gone = "once its program is exiting", true
	return []process{
		another, shell, exiting,
		{"once its program has exited", proctable.Process{}, proctable.ErrGone},
		{"while its program can't be read", proctable.Process{}, errors.New("operation not permitted")},
	}
}

// doing is what a reader finds the session doing by held, looked at last at
// lookedAt, zero for never, with its program read as p.
func doing(t *testing.T, held agents.Record, lookedAt time.Time, p process) agents.Doing {
	t.Helper()
	return reading(t, held, lookedAt, p).Doing(session, created, sessionPID)
}

func reading(t *testing.T, held agents.Record, lookedAt time.Time, p process) agents.Sessions {
	t.Helper()
	dir := t.TempDir()
	if !lookedAt.IsZero() {
		lookAt(t, dir, lookedAt)
	}
	return read(t, dir, held, p)
}

// read is the states file in dir once held is the session's, with its program
// read as p.
func read(t *testing.T, dir string, held agents.Record, p process) agents.Sessions {
	t.Helper()
	write(t, dir, agents.Records{session: held})
	judge := agents.In(dir)
	judge.Processes.Read = func(pid int) (proctable.Process, error) {
		if pid != program.PID {
			return proctable.Process{}, proctable.ErrGone
		}
		return p.Process, p.err
	}
	sessions, err := judge.Read()
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	return sessions
}

func assertDoing(t *testing.T, got agents.Doing, mark agents.Mark, since time.Time) {
	t.Helper()
	if got.Mark != mark || !got.Since.Equal(since) {
		t.Errorf("Doing = %s since %v, want %s since %v", got.Mark, got.Since, mark, since)
	}
}

func TestDoingOfEachReport(t *testing.T) {
	for _, tt := range []struct {
		state programstatus.State
		want  agents.Mark
	}{{idle, agents.Waiting}, {working, agents.Working}, {blocked, agents.Asking}} {
		held := record(at(tt.state, ""))
		t.Run(tt.state.String()+" stands while its program runs, looked at or not", func(t *testing.T) {
			assertDoing(t, doing(t, held, time.Time{}, programRuns()), tt.want, minute(0))
			assertDoing(t, doing(t, held, minute(1), programRuns()), tt.want, minute(0))
		})
		for _, p := range programGone() {
			t.Run(tt.state.String()+" goes "+p.name, func(t *testing.T) {
				assertDoing(t, doing(t, held, time.Time{}, p), agents.Shell, time.Time{})
			})
		}
		t.Run(tt.state.String()+" by no program known never stands", func(t *testing.T) {
			held.Program = backend.Process{}
			assertDoing(t, doing(t, held, time.Time{}, programRuns()), agents.Shell, time.Time{})
		})
	}

	held := record(at(done, ""))
	for _, p := range append(programGone(), programRuns()) {
		t.Run("done is waiting "+p.name+", with nobody looking since", func(t *testing.T) {
			assertDoing(t, doing(t, held, time.Time{}, p), agents.Waiting, minute(0))
			assertDoing(t, doing(t, held, minute(-1), p), agents.Waiting, minute(0))
		})
	}
	t.Run("done is waiting while its program runs, since its turn ended, however often it is looked at", func(t *testing.T) {
		for _, lookedAt := range []time.Time{minute(0), minute(1), minute(9)} {
			assertDoing(t, doing(t, held, lookedAt, programRuns()), agents.Waiting, minute(0))
		}
	})
	for _, next := range []struct {
		state programstatus.State
		want  agents.Mark
	}{{working, agents.Working}, {idle, agents.Waiting}, {blocked, agents.Asking}} {
		t.Run("done gives way, and its time with it, as its program says it is "+next.state.String(), func(t *testing.T) {
			held := record(at(done, ""), at(next.state, ""))
			assertDoing(t, doing(t, held, time.Time{}, programRuns()), next.want, minute(1))
		})
	}
	for _, p := range programGone() {
		t.Run("done and looked at goes "+p.name, func(t *testing.T) {
			assertDoing(t, doing(t, held, minute(1), p), agents.Shell, time.Time{})
		})
	}
	t.Run("done again after a look is waiting from then", func(t *testing.T) {
		held := record(at(done, ""), at(working, ""), at(done, ""))
		assertDoing(t, doing(t, held, minute(1), programRuns()), agents.Waiting, minute(2))
	})
}

// An error waits on the user as a question does, but outlasts its program as a
// finish does.
func TestDoingOfAnError(t *testing.T) {
	held, nobodys := record(at(failed, "")), record(at(failed, ""))
	nobodys.Program = backend.Process{}

	t.Run("it asks while its program runs, looked at or not", func(t *testing.T) {
		assertDoing(t, doing(t, held, time.Time{}, programRuns()), agents.Asking, minute(0))
		assertDoing(t, doing(t, held, minute(1), programRuns()), agents.Asking, minute(0))
	})
	for _, p := range programGone() {
		t.Run("it asks until somebody looks, and is then gone, "+p.name, func(t *testing.T) {
			assertDoing(t, doing(t, held, time.Time{}, p), agents.Asking, minute(0))
			assertDoing(t, doing(t, held, minute(-1), p), agents.Asking, minute(0))
			assertDoing(t, doing(t, held, minute(1), p), agents.Shell, time.Time{})
		})
	}
	t.Run("and by no program known", func(t *testing.T) {
		assertDoing(t, doing(t, nobodys, time.Time{}, programRuns()), agents.Asking, minute(0))
		assertDoing(t, doing(t, nobodys, minute(1), programRuns()), agents.Shell, time.Time{})
	})

	gone := programGone()[0]
	t.Run("said again after a look, it asks again", func(t *testing.T) {
		again := record(at(failed, ""), at(working, "a"), at(failed, ""))
		assertDoing(t, doing(t, again, minute(1), gone), agents.Asking, minute(2))
		assertDoing(t, doing(t, again, minute(2), gone), agents.Shell, time.Time{})
	})
	t.Run("a part's asks once the root that spoke for it has gone", func(t *testing.T) {
		part := record(at(failed, "a"), at(working, ""))
		assertDoing(t, doing(t, part, time.Time{}, programRuns()), agents.Working, minute(1))
		assertDoing(t, doing(t, part, time.Time{}, gone), agents.Asking, minute(0))
	})
	t.Run("it outlasts what its program is blocked on", func(t *testing.T) {
		blockedToo := record(at(failed, "a"), at(blocked, "b"))
		assertDoing(t, doing(t, blockedToo, minute(1), gone), agents.Shell, time.Time{})
		assertDoing(t, doing(t, blockedToo, time.Time{}, gone), agents.Asking, minute(0))
	})

	// left is what an earlier program was stopped by as the one running reported.
	left := func(reports ...programstatus.Report) agents.Record {
		held := record(append([]programstatus.Report{at(failed, "")}, reports...)...)
		held.Said.GiveWay(minute(1))
		return held
	}
	t.Run("an earlier program's asks over the parts of a later one until it is looked at", func(t *testing.T) {
		assertDoing(t, doing(t, left(at(working, "a")), time.Time{}, programRuns()), agents.Asking, minute(0))
		assertDoing(t, doing(t, left(at(working, "a")), minute(2), programRuns()), agents.Working, minute(1))
	})
	t.Run("and goes at the later one's own word", func(t *testing.T) {
		assertDoing(t, doing(t, left(at(working, "")), time.Time{}, programRuns()), agents.Working, minute(1))
	})
}

func TestDoingOfSeveralRecords(t *testing.T) {
	for _, tt := range []struct {
		name    string
		reports []programstatus.Report
		want    agents.Mark
		since   time.Time
	}{
		{"one blocked anywhere asks, whatever the root says", []programstatus.Report{at(working, ""), at(blocked, "a/b"), at(done, "c")}, agents.Asking, minute(1)},
		{"and with the root done", []programstatus.Report{at(blocked, "a"), at(done, "")}, agents.Asking, minute(0)},
		{"a root at work speaks for a part at work", []programstatus.Report{at(working, "a"), at(working, "")}, agents.Working, minute(1)},
		{"and one in an error", []programstatus.Report{at(working, "a"), at(failed, "")}, agents.Asking, minute(1)},
		{"one done gives way to a part at work, since the first began", []programstatus.Report{at(working, "a"), at(working, "b"), at(done, "")}, agents.Working, minute(0)},
		{"and one idle", []programstatus.Report{at(working, "a"), at(working, "b"), at(idle, "")}, agents.Working, minute(0)},
		{"though another part is in an error", []programstatus.Report{at(done, ""), at(failed, "a"), at(working, "b")}, agents.Working, minute(2)},
		{"or done", []programstatus.Report{at(idle, ""), at(done, "a"), at(working, "b")}, agents.Working, minute(2)},
		{"but one blocked asks over them all", []programstatus.Report{at(done, ""), at(working, "a"), at(blocked, "b")}, agents.Asking, minute(2)},
		{"one done speaks for a failure beneath it", []programstatus.Report{at(done, ""), at(failed, "a")}, agents.Waiting, minute(0)},
		{"one idle for a failure and for what is done", []programstatus.Report{at(failed, "a"), at(done, "b"), at(idle, "")}, agents.Waiting, minute(2)},
		{"one at work for a failure beneath it", []programstatus.Report{at(failed, "a"), at(working, "")}, agents.Working, minute(1)},
		{"one done for what goes on beneath it", []programstatus.Report{at(done, ""), at(working, "a"), at(idle, "b"), at(cleared, "a")}, agents.Waiting, minute(0)},
		{"one that goes on is no longer done", []programstatus.Report{at(done, ""), at(working, "")}, agents.Working, minute(1)},
		{"nor a part that goes on", []programstatus.Report{at(done, "a"), at(working, "a")}, agents.Working, minute(1)},
		{"nor one that is cleared", []programstatus.Report{at(done, "a"), at(cleared, "a")}, agents.Shell, time.Time{}},
		{"with no root, a failure presses most", []programstatus.Report{at(done, "a"), at(failed, "b"), at(working, "c")}, agents.Asking, minute(1)},
		{"then one at work, since it began", []programstatus.Report{at(idle, "a"), at(working, "b"), at(done, "c")}, agents.Working, minute(1)},
		{"then one done", []programstatus.Report{at(cleared, ""), at(done, "a")}, agents.Waiting, minute(1)},
		{"or idle", []programstatus.Report{at(idle, "a")}, agents.Waiting, minute(0)},
		{"it asks from the first that asks", []programstatus.Report{at(working, ""), at(blocked, "a"), at(blocked, "b"), at(blocked, "a")}, agents.Asking, minute(1)},
		{"it works from the first at work", []programstatus.Report{at(working, "a"), at(working, "b"), at(working, "a")}, agents.Working, minute(0)},
		{"it waits from the last to come to rest, done", []programstatus.Report{at(working, "b"), at(idle, "a"), at(done, "b")}, agents.Waiting, minute(2)},
		{"or idle", []programstatus.Report{at(working, "b"), at(done, "a"), at(idle, "b")}, agents.Waiting, minute(2)},
		{"a clear of them all is a shell", []programstatus.Report{at(done, ""), at(blocked, "a"), at(cleared, "")}, agents.Shell, time.Time{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assertDoing(t, doing(t, record(tt.reports...), time.Time{}, programRuns()), tt.want, tt.since)
		})
	}
}

// A report whose program is yet to be looked for is known to be nobody's, so it
// shows nothing but a finish or an error, whichever program runs.
func TestDoingOfWhatIsUntraced(t *testing.T) {
	// untraced is reports with those from the second on yet to be traced.
	untraced := func(reports ...programstatus.Report) agents.Record {
		held := record(reports...)
		held.Untraced = minute(1)
		return held
	}
	for _, state := range []programstatus.State{idle, working, blocked} {
		t.Run(state.String()+" shows nothing", func(t *testing.T) {
			assertDoing(t, doing(t, untraced(at(cleared, ""), at(state, "")), time.Time{}, programRuns()), agents.Shell, time.Time{})
		})
	}
	t.Run("done is waiting, until somebody looks", func(t *testing.T) {
		held := untraced(at(working, ""), at(done, ""))
		assertDoing(t, doing(t, held, time.Time{}, programRuns()), agents.Waiting, minute(1))
		assertDoing(t, doing(t, held, minute(2), programRuns()), agents.Shell, time.Time{})
	})
	t.Run("an error asks, until somebody looks", func(t *testing.T) {
		held := untraced(at(working, ""), at(failed, ""))
		assertDoing(t, doing(t, held, time.Time{}, programRuns()), agents.Asking, minute(1))
		assertDoing(t, doing(t, held, minute(2), programRuns()), agents.Shell, time.Time{})
	})
	t.Run("what the program before it said shows beside it, while that runs", func(t *testing.T) {
		held := untraced(at(working, ""), at(blocked, "a"))
		assertDoing(t, doing(t, held, time.Time{}, programRuns()), agents.Working, minute(0))
		assertDoing(t, doing(t, held, time.Time{}, programGone()[0]), agents.Shell, time.Time{})
	})
	t.Run("and so does what both have said, as that program's", func(t *testing.T) {
		held := untraced(at(blocked, ""), at(blocked, ""))
		assertDoing(t, doing(t, held, time.Time{}, programRuns()), agents.Asking, minute(0))
		assertDoing(t, doing(t, held, time.Time{}, programGone()[0]), agents.Shell, time.Time{})
	})
}

// What an agent finished stands for itself: beside what else it is at, and once
// the rest has gone with its program.
func TestDoingOfWhatIsDoneAmongSeveral(t *testing.T) {
	gone := programGone()[0]

	t.Run("done shows again once the program that asks has gone", func(t *testing.T) {
		held := record(at(done, ""), at(blocked, "a"))
		assertDoing(t, doing(t, held, time.Time{}, gone), agents.Waiting, minute(0))
		assertDoing(t, doing(t, held, minute(2), gone), agents.Shell, time.Time{})
	})
	t.Run("and once a part that works has gone with it", func(t *testing.T) {
		held := record(at(working, "a"), at(done, ""))
		assertDoing(t, doing(t, held, time.Time{}, programRuns()), agents.Working, minute(0))
		assertDoing(t, doing(t, held, time.Time{}, gone), agents.Waiting, minute(1))
	})
	t.Run("a part's shows once the root that spoke for it has gone", func(t *testing.T) {
		assertDoing(t, doing(t, record(at(done, "a"), at(working, "")), time.Time{}, gone), agents.Waiting, minute(0))
	})
	t.Run("a part's shows once none of the others is at work, looked at or not", func(t *testing.T) {
		atWork, over := record(at(working, "a"), at(done, "b")), record(at(working, "a"), at(done, "b"), at(cleared, "a"))
		for _, lookedAt := range []time.Time{{}, minute(3)} {
			assertDoing(t, doing(t, atWork, lookedAt, programRuns()), agents.Working, minute(0))
			assertDoing(t, doing(t, over, lookedAt, programRuns()), agents.Waiting, minute(1))
		}
	})
	t.Run("a look at one part's hides none done since, once their program has gone", func(t *testing.T) {
		held := record(at(done, "a"), at(done, "b"))
		assertDoing(t, doing(t, held, minute(0), gone), agents.Waiting, minute(1))
	})

	// left is what an earlier program had finished as the one running reported.
	left := func(reports ...programstatus.Report) agents.Record {
		held := record(append([]programstatus.Report{at(done, "")}, reports...)...)
		held.Said.GiveWay(minute(1))
		return held
	}
	t.Run("an earlier program's stands beside the parts of a later one at rest, and outlasts them until it is looked at", func(t *testing.T) {
		held := left(at(idle, "a"))
		assertDoing(t, doing(t, held, time.Time{}, programRuns()), agents.Waiting, minute(1))
		assertDoing(t, doing(t, held, time.Time{}, gone), agents.Waiting, minute(0))
		assertDoing(t, doing(t, held, minute(2), gone), agents.Shell, time.Time{})
	})
	t.Run("but not over one at work, looked at or not", func(t *testing.T) {
		held := left(at(working, "a"))
		assertDoing(t, doing(t, held, time.Time{}, programRuns()), agents.Working, minute(1))
		assertDoing(t, doing(t, held, minute(2), programRuns()), agents.Working, minute(1))
	})
	t.Run("and is no agent's once looked at, with nothing held of the later one's", func(t *testing.T) {
		assertDoing(t, doing(t, left(at(working, "a"), at(cleared, "a")), minute(3), programRuns()), agents.Shell, time.Time{})
	})
	t.Run("and speaks for none of its parts", func(t *testing.T) {
		assertDoing(t, doing(t, left(at(failed, "a")), time.Time{}, programRuns()), agents.Asking, minute(1))
	})
	t.Run("and goes at the later one's own word", func(t *testing.T) {
		assertDoing(t, doing(t, left(at(idle, "")), time.Time{}, programRuns()), agents.Waiting, minute(1))
	})
}

// What an agent that has gone was last at is judged as Doing would, were its
// program there still.
func TestLastOfAnAgentThatHasGone(t *testing.T) {
	untraced := record(at(cleared, ""), at(working, ""))
	untraced.Untraced = minute(1)
	unknown := record(at(blocked, ""))
	unknown.Program = backend.Process{}
	for _, tt := range []struct {
		name     string
		held     agents.Record
		lookedAt time.Time
		want     agents.Mark
		since    time.Time
	}{
		{"at work", record(at(working, "")), time.Time{}, agents.Working, minute(0)},
		{"waiting, looked at or not", record(at(done, "")), minute(1), agents.Waiting, minute(0)},
		{"stopped by an error, looked at or not", record(at(failed, "")), minute(1), agents.Asking, minute(0)},
		{"at several things, one of which asks", record(at(done, ""), at(blocked, "a")), time.Time{}, agents.Asking, minute(1)},
		{"at work, by a report not yet traced", untraced, time.Time{}, agents.Working, minute(1)},
		{"asking, by no program known", unknown, time.Time{}, agents.Asking, minute(0)},
		{"cleared", record(at(cleared, "")), time.Time{}, agents.Shell, time.Time{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sessions := reading(t, tt.held, tt.lookedAt, programGone()[0])
			assertDoing(t, sessions.Last(session, created, sessionPID), tt.want, tt.since)
			if got := sessions.Last(session, created, sessionPID+1); got != (agents.Doing{}) {
				t.Errorf("Last of another session of the name = %+v, want none", got)
			}
		})
	}
}

func TestWork(t *testing.T) {
	gone, unread := programGone()[0], programGone()[4]
	// since is reports with those from the second on yet to be traced.
	since := func(reports ...programstatus.Report) agents.Record {
		held := record(reports...)
		held.Untraced = minute(1)
		return held
	}
	left := record(at(done, ""), at(idle, ""))
	left.Said[0].State, left.Said[0].Left = done, true
	nobodys := record(at(working, ""))
	nobodys.Program = backend.Process{}

	for _, tt := range []struct {
		name string
		held agents.Record
		of   process
		want agents.Work
	}{
		{"one that works", record(at(working, "")), programRuns(), agents.AtWork},
		{"one that asks, a part at work", record(at(blocked, ""), at(working, "a")), programRuns(), agents.AtWork},
		{"one at work, a part asking", record(at(working, ""), at(blocked, "a")), programRuns(), agents.AtWork},
		{"one that has finished, a part at work", record(at(done, ""), at(working, "a")), programRuns(), agents.AtWork},
		{"one stopped by an error, a part at work", record(at(failed, ""), at(working, "a/b")), programRuns(), agents.AtWork},
		{"one at work, with more yet to be traced", since(at(working, ""), at(blocked, "a")), programRuns(), agents.AtWork},

		{"a report of work yet to be traced", since(at(idle, ""), at(working, "a")), programRuns(), agents.WorkUntold},
		{"work said again since its program went, by one yet to be traced", since(at(working, ""), at(working, "")), gone, agents.WorkUntold},
		{"work by a program that can't be read", record(at(working, "")), unread, agents.WorkUntold},
		{"work beneath an ask, by one that can't be read", record(at(blocked, ""), at(working, "a")), unread, agents.WorkUntold},

		{"an ask yet to be traced", since(at(cleared, ""), at(blocked, "")), programRuns(), agents.NotAtWork},
		{"an error yet to be traced", since(at(cleared, ""), at(failed, "")), gone, agents.NotAtWork},
		{"rest by one that can't be read", record(at(idle, "")), unread, agents.NotAtWork},
		{"an ask by one that can't be read", record(at(blocked, "")), unread, agents.NotAtWork},
		{"a finish yet to be traced", since(at(cleared, ""), at(done, "")), programRuns(), agents.NotAtWork},
		{"rest yet to be traced", since(at(cleared, ""), at(idle, "")), programRuns(), agents.NotAtWork},
		{"one that only asks", record(at(blocked, "")), programRuns(), agents.NotAtWork},
		{"one stopped by an error", record(at(failed, "")), programRuns(), agents.NotAtWork},
		{"one idle", record(at(idle, "")), programRuns(), agents.NotAtWork},
		{"one that has finished", record(at(done, "")), programRuns(), agents.NotAtWork},
		{"one that worked and has gone", record(at(working, "")), gone, agents.NotAtWork},
		{"work by a program that had gone before it was looked for", nobodys, programRuns(), agents.NotAtWork},
		{"what an earlier program left, beside an idle one", left, programRuns(), agents.NotAtWork},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := read(t, t.TempDir(), tt.held, tt.of).Work(session, created, sessionPID, foreground.Jobs{}); got != tt.want {
				t.Errorf("Work = %+v, want %+v", got, tt.want)
			}
		})
	}

	t.Run("it is of the session's own creation", func(t *testing.T) {
		sessions := read(t, t.TempDir(), record(at(working, "")), programRuns())
		for _, tt := range []struct {
			name    string
			created time.Time
			pid     int
			want    agents.Work
		}{
			{"one made since what is held", created.Add(time.Second), sessionPID, agents.NotAtWork},
			{"one made again since, as on a row out of date", created.Add(-time.Second), sessionPID - 1, agents.WorkUntold},
			{"one that gave no creation", time.Time{}, sessionPID, agents.WorkUntold},
			{"one that gave no pid", created, 0, agents.WorkUntold},
		} {
			if got := sessions.Work(session, tt.created, tt.pid, foreground.Jobs{}); got != tt.want {
				t.Errorf("Work of %s = %+v, want %+v", tt.name, got, tt.want)
			}
		}
		if got := sessions.Work("web-Qm3pLz", created, 7, foreground.Jobs{}); got != agents.NotAtWork {
			t.Errorf("Work of a session with nothing said = %+v, want none", got)
		}
	})
}
