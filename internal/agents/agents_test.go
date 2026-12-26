package agents_test

import (
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/programstatus"
)

const idle, working, done, blocked, failed = programstatus.Idle, programstatus.Working, programstatus.Done, programstatus.Blocked, programstatus.Error

// told is what reports, each an id and a state, one a minute from created, tell.
func told(reports ...programstatus.Report) agents.Told {
	var r programstatus.Records
	for i, report := range reports {
		r.Apply(report, minute(i))
	}
	return agents.Tell(agents.Told{}, &r)
}

func minute(n int) time.Time { return created.Add(time.Duration(n) * time.Minute) }

func TestTell(t *testing.T) {
	for _, tt := range []struct {
		name string
		// reported is each record's state, by its id.
		reported map[string]programstatus.State
		// want is the mark the session has, and beneath what stands after it.
		want, beneath agents.Mark
	}{
		{"no report is a shell", nil, agents.Shell, agents.Shell},
		{"idle", map[string]programstatus.State{"": idle}, agents.Idle, agents.Shell},
		{"working", map[string]programstatus.State{"": working}, agents.Working, agents.Shell},
		{"done", map[string]programstatus.State{"": done}, agents.Finished, agents.Shell},
		{"blocked", map[string]programstatus.State{"": blocked}, agents.Asking, agents.Shell},
		{"an error asks", map[string]programstatus.State{"": failed}, agents.Asking, agents.Shell},
		{"a record blocked anywhere asks, whatever its root says", map[string]programstatus.State{"": working, "a/b": blocked, "c": done}, agents.Asking, agents.Shell},
		{"and a root done has finished all the same", map[string]programstatus.State{"": done, "a": blocked}, agents.Asking, agents.Finished},
		{"the root speaks for what is beneath it", map[string]programstatus.State{"": idle, "a": working, "b": done}, agents.Idle, agents.Shell},
		{"a root at work speaks for a failure beneath it", map[string]programstatus.State{"": working, "a": failed}, agents.Working, agents.Shell},
		{"a root done speaks for one at work beneath it", map[string]programstatus.State{"": done, "a": working}, agents.Finished, agents.Shell},
		{"with no root, a failure presses most", map[string]programstatus.State{"a": done, "b": failed, "c": working}, agents.Asking, agents.Finished},
		{"then one done", map[string]programstatus.State{"a": working, "b": done, "c": idle}, agents.Finished, agents.Working},
		{"then one at work", map[string]programstatus.State{"a": working, "b": idle}, agents.Working, agents.Shell},
		{"then one idle, as one done is once it is looked at", map[string]programstatus.State{"a": idle, "b": done}, agents.Finished, agents.Shell},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var r programstatus.Records
			for id, state := range tt.reported {
				r.Apply(programstatus.Report{State: state, ID: id}, time.Now())
			}
			got, ok := agents.Tell(agents.Told{}, &r).Record()
			if got.Mark != tt.want || got.Beneath.Mark != tt.beneath || ok != (tt.want != agents.Shell) {
				t.Errorf("%v is %s over %s, %v; want %s over %s", tt.reported, got.Mark, got.Beneath.Mark, ok, tt.want, tt.beneath)
			}
		})
	}
}

func TestTellSinceWhen(t *testing.T) {
	assert := func(t *testing.T, got agents.Told, mark agents.Mark, since, finished time.Time) {
		t.Helper()
		if want := (agents.Told{Doing: agents.Doing{Mark: mark, Since: since}, Finished: finished, Root: got.Root}); got != want {
			t.Errorf("Tell = %+v, want %+v", got, want)
		}
	}
	at := func(state programstatus.State, id string) programstatus.Report {
		return programstatus.Report{State: state, ID: id}
	}

	t.Run("it asks from the first of what asks, for as long as that does", func(t *testing.T) {
		asking := []programstatus.Report{at(blocked, "a"), at(blocked, "b"), at(blocked, "a")}
		assert(t, told(asking...), agents.Asking, minute(0), time.Time{})
		assert(t, told(append(asking, at(programstatus.Clear, "a"))...), agents.Asking, minute(1), time.Time{})
	})

	t.Run("it finished with the last of what is done, for as long as that is", func(t *testing.T) {
		finished := []programstatus.Report{at(done, "a"), at(working, "b"), at(done, "b"), at(done, "a")}
		assert(t, told(finished...), agents.Shell, time.Time{}, minute(2))
		assert(t, told(append(finished, at(programstatus.Clear, "b"))...), agents.Shell, time.Time{}, minute(0))
	})

	t.Run("with a root, that alone says so", func(t *testing.T) {
		assert(t, told(at(done, "a"), at(done, ""), at(done, "b"), at(working, "c"), at(blocked, "d")), agents.Asking, minute(4), minute(1))
		assert(t, told(at(working, "a"), at(working, ""), at(done, "b")), agents.Working, minute(1), time.Time{})
	})
}

// The records behind what is recalled are lost, but for whether the program spoke
// for itself, which is what says how much its parts count for.
func TestTellBesideWhatIsRecalled(t *testing.T) {
	recalled := func(mark agents.Mark, finished time.Time, root bool) agents.Told {
		told := agents.Told{Finished: finished, Root: root}
		if mark != agents.Shell {
			told.Doing = agents.Doing{Mark: mark, Since: minute(0)}
		}
		return told
	}
	for _, tt := range []struct {
		name     string
		recalled agents.Told
		part     programstatus.State
		want     agents.Mark
	}{
		{"a program at work, one of its parts done", recalled(agents.Working, time.Time{}, true), done, agents.Working},
		{"one idle, a part at work", recalled(agents.Idle, time.Time{}, true), working, agents.Idle},
		{"one done, a part failed", recalled(agents.Shell, minute(0), true), failed, agents.Finished},
		{"one at work, a part that asks", recalled(agents.Working, time.Time{}, true), blocked, agents.Asking},
		{"a part at work, another done", recalled(agents.Working, time.Time{}, false), done, agents.Finished},
		{"a part idle, another at work", recalled(agents.Idle, time.Time{}, false), working, agents.Working},
		{"a part that asks, another at work", recalled(agents.Asking, time.Time{}, false), working, agents.Asking},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var r programstatus.Records
			r.Apply(programstatus.Report{State: tt.part, ID: "a"}, minute(1))
			told := agents.Tell(tt.recalled, &r)
			if got, _ := told.Record(); got.Mark != tt.want || told.Root != tt.recalled.Root {
				t.Errorf("Tell = %+v, want %s, the program's own word %v as before", told, tt.want, tt.recalled.Root)
			}
		})
	}
}

func TestToldSince(t *testing.T) {
	asking := told(programstatus.Report{State: done}, programstatus.Report{State: blocked, ID: "a"})
	for state, want := range map[programstatus.State]time.Time{
		done: minute(0), blocked: minute(1), failed: minute(1), working: {}, idle: {}, programstatus.Clear: {},
	} {
		if got := asking.Since(state); !got.Equal(want) {
			t.Errorf("Since(%s) = %v of one asking since %v that finished at %v, want %v", state, got, minute(1), minute(0), want)
		}
	}
}

// A daemon takes up what the one before it wrote.
func TestRecordKeepsWhatItWasTold(t *testing.T) {
	for _, mark := range []agents.Mark{agents.Shell, agents.Idle, agents.Working, agents.Asking} {
		for _, finished := range []time.Time{{}, minute(1)} {
			told := agents.Told{Finished: finished, Root: finished.IsZero()}
			if mark != agents.Shell {
				told.Doing = agents.Doing{Mark: mark, Since: minute(2)}
			}
			want := told
			if mark == agents.Idle && !finished.IsZero() {
				want.Doing = agents.Doing{}
			}
			if r, _ := told.Record(); r.Told() != want {
				t.Errorf("Told of the record of %+v = %+v, want %+v", told, r.Told(), want)
			}
		}
	}
}
