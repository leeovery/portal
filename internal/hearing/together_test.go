package hearing_test

import (
	"fmt"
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
		w.t.Errorf("it is %s, its work %+v; want %s, %+v\nwritten = %+v", got.Mark, works, mark, atWork, w.written()[work])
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
		w.assertShows(agents.Waiting, agents.NotAtWork)
		w.restarts()
		w.assertShows(agents.Waiting, agents.NotAtWork)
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
		w.assertShows(agents.Waiting, agents.NotAtWork)
		w.look(work)
		w.assertShows(agents.Shell, agents.NotAtWork)
	})

	hearingTest(t, "or have the terminal no more, as a script's helper left behind it hasn't", func(t *testing.T, w *world) {
		w.hear()
		w.runsTogether(work, agent, helper)
		w.reports(work, "state=working")
		w.exits(work, agent)
		w.assertShows(agents.Shell, agents.NotAtWork)

		later := w.runs(work, 4343)
		w.reports(work, "state=idle")
		w.assertShows(agents.Waiting, agents.NotAtWork)
		if r := w.written()[work]; !r.Program.Same(later) || len(r.Behind) != 0 {
			t.Errorf("written = %+v, want the later agent's alone", r)
		}
	})

	hearingTest(t, "while they are suspended it stands, as one suspended alone does, whichever program speaks meanwhile", func(t *testing.T, w *world) {
		w.hear()
		programs := w.runsTogether(work, agent, helper)
		w.reports(work, "state=working")
		w.foreground(work)
		w.assertShows(agents.Working, agents.AtWork)
		w.runs(work, 4343)
		w.reports(work, "state=idle")
		w.assertShows(agents.Waiting, agents.AtWork)
		w.exits(work, 4343)
		w.assertShows(agents.Working, agents.AtWork)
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

	hearingTest(t, "of a crowd, nobody can tell, and none is named, till it is back to a few", func(t *testing.T, w *world) {
		w.hear()
		pids := make([]int, 300)
		for i := range pids {
			pids[i] = 6000 + i
		}
		crowd := w.runsTogether(work, pids[:agents.MaxTogether]...)
		w.reports(work, "state=working")
		w.assertShows(agents.Working, agents.AtWork)
		crowd = append(crowd, w.joins(pids[0], pids[agents.MaxTogether:]...)...)
		w.foreground(work, crowd...)
		w.reports(work, "state=working")
		w.assertShows(agents.Shell, agents.WorkUntold)
		if r := w.written()[work]; len(r.Programs()) != 0 || r.Crowd != pids[0] {
			t.Errorf("written = %+v, want no program named, and their group", r)
		}
		w.restarts()

		w.foreground(work)
		w.assertShows(agents.Shell, agents.WorkUntold)
		w.runs(work, 4343)
		w.reports(work, "state=idle")
		w.assertShows(agents.Waiting, agents.WorkUntold)
		w.exits(work, 4343)
		w.foreground(work, crowd[:3]...)
		w.reports(work, "state=blocked:id=a")
		w.assertShows(agents.Asking, agents.AtWork)

		w.foreground(work, crowd...)
		w.reports(work, "state=done")
		w.assertShows(agents.Waiting, agents.NotAtWork)
		w.reports(work, "state=working")
		w.assertShows(agents.Shell, agents.WorkUntold)
		w.exits(work, pids[0])
		w.assertShows(agents.Shell, agents.NotAtWork)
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
			w.assertShows(agents.Waiting, agents.AtWork)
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
		w.assertShows(agents.Waiting, agents.NotAtWork)
		w.look(work)

		w.assertShows(agents.Asking, agents.NotAtWork)
	})

	hearingTest(t, "what the other finished stands beside its parts at rest, before it speaks and after, until somebody looks", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, first)
		w.reports(work, "state=idle:id=a")
		w.runs(work, second)
		w.reports(work, "state=done")
		w.exits(work, second)
		w.foreground(work, agent)
		finished := w.assertShows(agents.Waiting, agents.NotAtWork)
		w.reports(work, "state=idle:id=a")
		if got := w.assertShows(agents.Waiting, agents.NotAtWork); got != finished {
			t.Errorf("once it speaks it is %+v, want %+v as before", got, finished)
		}
		w.look(work)
		if got := w.assertShows(agents.Waiting, agents.NotAtWork); !got.Since.Before(finished.Since) {
			t.Errorf("looked at it is %+v, want its parts' own rest, from before %v", got, finished.Since)
		}
	})

	hearingTest(t, "but not beside one at work, which shows until it is over", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, first)
		w.reports(work, "state=working:id=a")
		w.runs(work, second)
		w.reports(work, "state=done")
		w.exits(work, second)
		w.foreground(work, agent)
		w.assertShows(agents.Working, agents.AtWork)
		w.reports(work, "state=clear:id=a")

		w.assertShows(agents.Waiting, agents.NotAtWork)
	})

	hearingTest(t, "and what one before them both finished is no part of it", func(t *testing.T, w *world) {
		w.hear()
		w.runs(work, 4141)
		w.reports(work, "state=done")
		w.exits(work, 4141)
		w.runs(work, first)
		w.reports(work, "state=idle:id=a")
		w.assertShows(agents.Waiting, agents.NotAtWork)
		w.runs(work, second)
		w.reports(work, "state=idle")
		w.exits(work, second)

		w.assertShows(agents.Waiting, agents.NotAtWork)
		w.exits(work, first)
		w.assertShows(agents.Shell, agents.NotAtWork)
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
		w.assertShows(agents.Waiting, agents.AtWork)
		w.exits(work, first)
		w.foreground(work, w.program(second))
		w.assertShows(agents.Waiting, agents.NotAtWork)
		w.reports(work, "state=idle")
		w.reports(work, "state=working")
		w.assertShows(agents.Working, agents.AtWork)
	})

	// A program's last word is often traced once it has gone: the second of two it
	// says as it ends waits out the rest that follows the first.
	for _, was := range []struct {
		says string
		mark agents.Mark
		work agents.Work
	}{{"state=working", agents.Working, agents.AtWork}, {"state=blocked", agents.Asking, agents.NotAtWork}} {
		for _, last := range []struct {
			says string
			// mark is what is news of it at the prompt, Shell for nothing.
			mark agents.Mark
		}{{"state=clear", agents.Shell}, {"state=idle", agents.Shell}, {"state=working", agents.Shell}, {"state=blocked", agents.Shell}, {"state=done", agents.Waiting}, {"state=error", agents.Asking}} {
			for _, heard := range []bool{true, false} {
				hearingTest(t, fmt.Sprintf("the other's last word, %s, is none of its, %s, the other's first told %v", last.says, was.says, heard), func(t *testing.T, w *world) {
					w.hear()
					agent := w.runs(work, first)
					w.reports(work, was.says)
					before := w.assertShows(was.mark, was.work)
					if heard {
						w.runs(work, second)
						w.reports(work, "state=idle")
						w.lastWord(second, "state=idle", last.says)
					} else {
						w.resting(was.says)
						w.runs(work, second)
						w.lastWord(second, last.says)
					}
					ended := time.Now()
					settle()

					want := before
					if last.mark != agents.Shell {
						want = agents.Doing{Mark: last.mark, Since: ended.UTC()}
					}
					if got := w.assertShows(want.Mark, was.work); got.Mark != want.Mark || !got.Since.Equal(want.Since) {
						t.Errorf("at the prompt it is %+v, want %+v", got, want)
					}
					w.foreground(work, agent)
					if got := w.assertShows(was.mark, was.work); got != before {
						t.Errorf("once back it is %+v, want %+v as before", got, before)
					}
					w.reports(work, was.says)
					if got := w.assertShows(was.mark, was.work); got != before {
						t.Errorf("once it speaks it is %+v, want %+v as before", got, before)
					}
				})
			}
		}
	}

	hearingTest(t, "nor is one's last word the other's, suspended though it was the last to report", func(t *testing.T, w *world) {
		w.hear()
		one := w.runs(work, first)
		w.reports(work, "state=idle")
		two := w.runs(work, second)
		w.reports(work, "state=working")
		w.resting("state=working")
		w.foreground(work, one)
		time.Sleep(time.Millisecond)
		w.lastWord(first, "state=clear")
		settle()

		w.assertShows(agents.Working, agents.AtWork)
		w.foreground(work, two)
		w.assertShows(agents.Working, agents.AtWork)
	})

	hearingTest(t, "on in the background, what it says is its own while it is the last to report", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, first)
		w.reports(work, "state=idle")
		w.foreground(work)
		w.background(agent)
		w.assertShows(agents.Waiting, agents.WorkUntold)
		w.reports(work, "state=working")
		w.assertShows(agents.Working, agents.AtWork)
		w.reports(work, "state=idle")
		w.assertShows(agents.Waiting, agents.WorkUntold)
		w.foreground(work, agent)
		w.assertShows(agents.Waiting, agents.NotAtWork)
	})

	hearingTest(t, "and may be at work whatever it is given of another's", func(t *testing.T, w *world) {
		w.hear()
		agent := w.runs(work, first)
		w.reports(work, "state=working")
		w.resting("state=working")
		w.foreground(work)
		w.background(agent)
		w.runs(work, second)
		w.lastWord(second, "state=clear")
		settle()
		w.assertShows(agents.Shell, agents.WorkUntold)
	})

	for _, last := range []string{"state=idle", "state=done", "state=blocked", "state=clear"} {
		hearingTest(t, "on in the background after another, whether it is at work can't be told, though it last said "+last, func(t *testing.T, w *world) {
			w.hear()
			agent := w.runs(work, first)
			w.reports(work, last)
			w.runs(work, second)
			w.reports(work, "state=idle")
			w.exits(work, second)
			w.background(agent)
			w.reports(work, "state=working")
			w.assertWork(agents.WorkUntold)
			w.restarts()
			w.assertWork(agents.WorkUntold)

			w.foreground(work, agent)
			w.reports(work, "state=working")
			w.assertShows(agents.Working, agents.AtWork)
		})
	}
}

// Every process is listed once at most as the reports there are to trace are,
// however many programs of however many sessions run on without the terminal.
func TestHearingListsTheProcessesOnceATrace(t *testing.T) {
	hearingTest(t, "for every program behind", func(t *testing.T, w *world) {
		names := []string{work, "api-x7Kd9a", "docs-Rf4TmZ", "blog-Kd92mQ"}
		for i, name := range names[1:] {
			w.add(name, 200+i)
		}
		w.hear()
		for i, name := range names {
			agent := w.runsTogether(name, 5000+10*i, 5001+10*i)
			w.reports(name, "state=working")
			w.runs(name, 6000+i)
			w.background(agent...)
		}
		before := w.listed()
		for _, name := range names {
			w.fake.Print(name, osc("state=idle"))
		}
		settle()
		// The first heard may be traced before the rest are.
		if got := w.listed() - before; got == 0 || got > 2 {
			t.Errorf("listed %d times for four sessions, want once a trace", got)
		}
	})
}

// resting has the session print a report again, traced at once, so that what
// comes next waits out the rest that follows.
func (w *world) resting(says string) {
	w.fake.Print(work, osc(says))
	synctest.Wait()
}

// lastWord has the program of pid print reports, the last of them as it exits,
// before it can be traced.
func (w *world) lastWord(pid int, says ...string) {
	for _, report := range says {
		w.fake.Print(work, osc(report))
		synctest.Wait()
	}
	w.exits(work, pid)
}

func (w *world) assertWork(want agents.Work) {
	w.t.Helper()
	if got := w.work(work); got != want {
		w.t.Errorf("its work is %+v, want %+v\nwritten = %+v", got, want, w.written()[work])
	}
}
