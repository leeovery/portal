package hearing_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/portal/internal/agents"
)

// assertShows holds the session work to a mark and to whether anything in it is
// at work, whichever program is behind them.
func (w *world) assertShows(mark agents.Mark, atWork agents.Work) agents.Doing {
	w.t.Helper()
	got, works := w.doing(work), w.work(work)
	if got.Mark != mark || works != atWork {
		w.t.Errorf("it is %s, its work %d; want %s, %d\nwritten = %+v", got.Mark, works, mark, atWork, w.written()[work])
	}
	return got
}

// Several programs with the terminal at once, as an agent piped to another
// program or beside a script's helper is, can't be told apart: any of them may be
// the one that reports.
func TestHearingProgramsThatHaveTheTerminalTogether(t *testing.T) {
	const agent, helper = 4242, 4243

	hearingTest(t, "what one of them says stands as it would from one alone", func(t *testing.T, w *world) {
		w.hear()
		w.runsTogether(work, agent, helper)
		w.reports(work, "state=working")
		w.assertShows(agents.Working, agents.AtWork)
		w.reports(work, "state=blocked:id=a")
		w.assertShows(agents.Asking, agents.AtWork)
		w.reports(work, "state=idle")
		w.reports(work, "state=clear:id=a")
		w.assertShows(agents.Idle, agents.NotAtWork)
		w.restarts()
		w.assertShows(agents.Idle, agents.NotAtWork)
	})

	hearingTest(t, "until they have gone, but for how it ended", func(t *testing.T, w *world) {
		w.hear()
		w.runsTogether(work, agent, helper)
		w.reports(work, "state=working")
		w.exits(work, agent)
		w.exits(work, helper)
		w.assertShows(agents.Shell, agents.NotAtWork)

		w.runsTogether(work, agent, helper)
		w.assertShows(agents.Shell, agents.NotAtWork)
		w.reports(work, "state=done")
		w.exits(work, agent)
		w.exits(work, helper)
		w.assertShows(agents.Finished, agents.NotAtWork)
		w.look(work)
		w.assertShows(agents.Shell, agents.NotAtWork)
	})

	hearingTest(t, "or have the terminal no more, as a script's helper left behind it hasn't", func(t *testing.T, w *world) {
		w.hear()
		w.runsTogether(work, agent, helper)
		w.reports(work, "state=blocked")
		w.exits(work, agent)
		w.assertShows(agents.Shell, agents.NotAtWork)
	})

	hearingTest(t, "nobody can tell of its work while they are suspended, and it stands once they are back", func(t *testing.T, w *world) {
		w.hear()
		programs := w.runsTogether(work, agent, helper)
		w.reports(work, "state=working")
		w.foreground(work)
		w.assertShows(agents.Shell, agents.WorkUntold)
		w.foreground(work, programs...)
		w.assertShows(agents.Working, agents.AtWork)
	})

	hearingTest(t, "one of them exiting makes no new agent of the rest", func(t *testing.T, w *world) {
		w.hear()
		programs := w.runsTogether(work, agent, helper)
		w.reports(work, "state=working")
		w.reports(work, "state=blocked:id=a")
		asking := w.assertShows(agents.Asking, agents.AtWork)
		w.exits(work, helper)
		w.foreground(work, programs[0])
		if got := w.assertShows(agents.Asking, agents.AtWork); got != asking {
			t.Errorf("it is %+v, want %+v as before", got, asking)
		}

		w.reports(work, "state=working")
		if got := w.assertShows(agents.Asking, agents.AtWork); got != asking {
			t.Errorf("once it says more it is %+v, want %+v as before", got, asking)
		}
		w.reports(work, "state=clear:id=a")
		w.assertShows(agents.Working, agents.AtWork)
	})

	hearingTest(t, "nor does another joining it, which may be the one that says more", func(t *testing.T, w *world) {
		w.hear()
		first := w.runs(work, agent)
		w.reports(work, "state=blocked:id=a")
		w.foreground(work, first, w.starts(helper, agent))
		time.Sleep(time.Millisecond)
		w.reports(work, "state=working")
		w.assertShows(agents.Asking, agents.AtWork)

		w.exits(work, agent)
		w.foreground(work, w.program(helper))
		w.assertShows(agents.Asking, agents.AtWork)
	})

	hearingTest(t, "another given one's pid is none of them", func(t *testing.T, w *world) {
		w.hear()
		w.runsTogether(work, agent, helper)
		w.reports(work, "state=blocked:id=a")
		w.exits(work, agent)
		w.exits(work, helper)
		w.runsTogether(work, agent, helper)
		w.assertShows(agents.Shell, agents.NotAtWork)
		w.reports(work, "state=working")
		w.assertShows(agents.Working, agents.AtWork)
	})

	hearingTest(t, "nor one that began after the report", func(t *testing.T, w *world) {
		w.hear()
		one := w.runs(work, agent)
		w.reports(work, "state=idle")
		// The rest after one report leaves the next for the loop's next look.
		w.fake.Print(work, osc("state=idle"))
		synctest.Wait()
		w.fake.Print(work, osc("state=working"))
		synctest.Wait()
		time.Sleep(time.Millisecond)
		w.foreground(work, one, w.starts(helper, agent))
		settle()
		w.exits(work, agent)
		w.foreground(work, w.program(helper))
		w.assertShows(agents.Shell, agents.NotAtWork)
	})
}

// A program suspended while another runs says nothing the while, and is what it
// was once it has the terminal again.
func TestHearingAProgramSuspendedWhileAnotherRuns(t *testing.T) {
	const first, second = 4242, 4343

	for name, meanwhile := range map[string]func(w *world){
		"": func(*world) {}, ", whichever daemon hears": (*world).restarts,
	} {
		hearingTest(t, "what it was at stands again though it says nothing more"+name, func(t *testing.T, w *world) {
			w.hear()
			agent := w.runs(work, first)
			w.reports(work, "state=working")
			w.reports(work, "state=blocked:id=a")
			asking := w.assertShows(agents.Asking, agents.AtWork)

			w.runs(work, second)
			w.reports(work, "state=clear")
			w.reports(work, "state=idle")
			w.assertShows(agents.Idle, agents.AtWork)
			meanwhile(w)
			w.exits(work, second)
			w.foreground(work, agent)

			if got := w.assertShows(agents.Asking, agents.AtWork); got != asking {
				t.Errorf("it is %+v, want %+v as before", got, asking)
			}
			w.reports(work, "state=blocked:id=a")
			if got := w.assertShows(agents.Asking, agents.AtWork); got != asking {
				t.Errorf("said again it is %+v, want %+v as before", got, asking)
			}
			w.reports(work, "state=clear:id=a")
			w.assertShows(agents.Working, agents.AtWork)
		})
	}

	hearingTest(t, "the first it says once back is said of what it was at", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, first)
		w.reports(work, "state=working")
		w.reports(work, "state=blocked:id=a")
		w.runs(work, second)
		w.reports(work, "state=idle")
		w.exits(work, second)
		w.foreground(work, agent)
		w.reports(work, "state=clear:id=a")

		w.assertShows(agents.Working, agents.AtWork)
		if r := w.written()[work]; !r.Program.Same(agent) || len(r.Said) != 1 {
			t.Errorf("written = %+v, want what it said and nothing of the other's", r)
		}
	})

	hearingTest(t, "each stands in its turn, suspended for the other", func(t *testing.T, w *world) {
		w.hear()
		one := w.runs(work, first)
		w.reports(work, "state=blocked")
		two := w.runs(work, second)
		w.reports(work, "state=working")
		for range 3 {
			w.foreground(work, one)
			w.assertShows(agents.Asking, agents.AtWork)
			w.reports(work, "state=blocked")
			w.assertShows(agents.Asking, agents.AtWork)
			w.foreground(work, two)
			w.assertShows(agents.Working, agents.AtWork)
			w.reports(work, "state=working")
			w.assertShows(agents.Working, agents.AtWork)
		}
	})

	hearingTest(t, "at the prompt its question shows, as it did before the other, once that has nothing left to say", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, first)
		w.reports(work, "state=blocked")
		w.foreground(work)
		w.assertShows(agents.Asking, agents.NotAtWork)
		w.runs(work, second)
		w.reports(work, "state=done")
		w.exits(work, second)
		w.assertShows(agents.Finished, agents.NotAtWork)
		w.look(work)

		w.assertShows(agents.Asking, agents.NotAtWork)
	})

	hearingTest(t, "what the other finished stands beside its parts, before it speaks and after, until somebody looks", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, first)
		w.reports(work, "state=working:id=a")
		w.runs(work, second)
		w.reports(work, "state=done")
		w.exits(work, second)
		w.foreground(work, agent)
		finished := w.assertShows(agents.Finished, agents.AtWork)
		w.reports(work, "state=working:id=a")
		if got := w.assertShows(agents.Finished, agents.AtWork); got != finished {
			t.Errorf("once it speaks it is %+v, want %+v as before", got, finished)
		}
		w.look(work)
		w.assertShows(agents.Working, agents.AtWork)
	})

	hearingTest(t, "and what one before them both finished is no part of it", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4141)
		w.reports(work, "state=done")
		w.exits(work, 4141)
		w.runs(work, first)
		w.reports(work, "state=working:id=a")
		w.assertShows(agents.Finished, agents.AtWork)
		w.runs(work, second)
		w.reports(work, "state=idle")
		w.exits(work, second)

		w.assertShows(agents.Working, agents.AtWork)
	})

	hearingTest(t, "it goes with its session, though the other said nothing that is kept", func(t *testing.T, w *world) {
		w.saved(nil, work)
		w.hear()
		w.runs(work, first)
		w.reports(work, "state=working")
		w.runs(work, second)
		w.reports(work, "state=clear")
		w.assertShows(agents.Working, agents.AtWork)
		w.saved(nil)
		w.fake.Remove(work)
		settleFor(10 * time.Second)

		if got := w.written(); len(got) != 0 {
			t.Errorf("written = %+v, want nothing", got)
		}
	})

	hearingTest(t, "what it says as another's report is traced is kept", func(t *testing.T, w *world) {
		during := &interrupted{Fake: w.fake}
		w.backend = during
		w.hear()
		agent := w.runs(work, first)
		w.reports(work, "state=working")
		w.reports(work, "state=blocked:id=a")
		w.runs(work, second)
		during.next = func() {
			w.foreground(work, agent)
			time.Sleep(time.Millisecond)
			w.fake.Print(work, osc("state=blocked:id=b"))
			time.Sleep(time.Millisecond) // While it is heard.
		}
		w.reports(work, "state=idle")
		w.assertShows(agents.Asking, agents.AtWork)
		if r := w.written()[work]; !r.Program.Same(agent) || len(r.Said) != 3 || len(r.Behind) != 1 {
			t.Errorf("written = %+v, want all three it said, and the other behind it", r)
		}
	})

	hearingTest(t, "a session made since under the name has none of it", func(t *testing.T, w *world) {
		w.saved(nil, work)
		w.hear()
		w.runs(work, first)
		w.reports(work, "state=working")
		w.runs(work, second)
		w.reports(work, "state=clear")
		w.assertShows(agents.Working, agents.AtWork)
		w.fake.Remove(work)
		w.add(work, 101)
		settle()
		w.assertShows(agents.Shell, agents.NotAtWork)
		if got := w.written(); len(got) != 0 {
			t.Errorf("written = %+v, want nothing", got)
		}
	})

	hearingTest(t, "the last of them to report are kept, up to a bound", func(t *testing.T, w *world) {
		w.hear()
		for pid := range 12 {
			w.runs(work, 5000+pid)
			w.reports(work, "state=working")
		}
		held := w.written()[work]
		if len(held.Behind) != 8 || held.Program.PID != 5011 || held.Behind[0].Program.PID != 5010 || held.Behind[7].Program.PID != 5003 {
			t.Errorf("written = %+v, want the last to report and the 8 before it", held)
		}
	})

	hearingTest(t, "nothing of it is left once it has gone", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, first)
		w.reports(work, "state=working")
		w.runs(work, second)
		w.reports(work, "state=idle")
		w.assertShows(agents.Idle, agents.AtWork)
		w.exits(work, first)
		w.foreground(work, w.program(second))
		w.assertShows(agents.Idle, agents.NotAtWork)
		w.reports(work, "state=idle")
		w.reports(work, "state=working")
		w.assertShows(agents.Working, agents.AtWork)
	})

	hearingTest(t, "a report with nothing in the foreground is the one's that ran last", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, first)
		w.reports(work, "state=blocked")
		w.runs(work, second)
		w.reports(work, "state=idle")
		w.exits(work, second)
		w.reports(work, "state=working")

		w.assertShows(agents.Working, agents.AtWork)
		if r := w.written()[work]; !r.Program.Same(agent) {
			t.Errorf("written = %+v, want it by %+v", r, agent)
		}
	})
}
