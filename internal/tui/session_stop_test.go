package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/theme"
)

// stopKept is the last stop as it is kept, counting how often it is told of.
type stopKept struct {
	last Stop
	told int
	// locked keeps nothing it is told.
	locked bool
}

func (k *stopKept) LastStop() Stop { return k.last }

func (k *stopKept) TellStop() {
	k.told++
	k.last.Untold = k.last.Untold && k.locked
}

// restartedAt is a restart nobody has been told of.
func restartedAt(at time.Time) Stop { return Stop{At: at, Restarted: true, Untold: true} }

// ran is a session a stop ended.
func ran(name string, mark agents.Mark, ago time.Duration) Session {
	s := doing(name, mark, ago)
	s.Asleep = true
	return s
}

func napSince(at time.Time) Session {
	return Session{Name: "nap", Asleep: true, Snoozed: true, Doing: agents.Doing{Since: at}}
}

// stoppedList is a settled picker w by h on the sessions given, once they
// stopped as stop has it.
func stoppedList(t *testing.T, order prefs.SessionListMode, w, h int, stop Stop, sessions ...Session) (Model, *stopKept) {
	t.Helper()
	kept := &stopKept{last: stop}
	m := Build(Deps{
		Lister: &askedLister{sessions: sessions}, StopKeeper: kept, ProjectStore: stubProjectStore{},
		Theme: theme.ConstantNomination(testDarkTheme(t)), InitialMode: order,
		AgesAsOf: func() time.Time { return testNow },
	})
	m = resizedTo(t, m, w, h)
	m = asModel(t, dropCmd(m.Update(m.readListing())))
	catalog := orderedCatalog()
	return stood(asModel(t, dropCmd(m.Update(ProjectsLoadedMsg{Projects: catalog.Projects, Groups: catalog.Groups})))), kept
}

// headingsOf is the headings of the list, in order, its rows' names after each.
func headingsOf(m Model) string {
	var parts []string
	for line := range strings.SplitSeq(listText(m), "\n") {
		fields := strings.Fields(strings.Replace(line, selectorBar, " ", 1))
		switch {
		case len(fields) == 0:
		case line == strings.ToUpper(line):
			parts = append(parts, strings.Join(fields[1:len(fields)-1], " ")+":")
		default:
			parts = append(parts, fields[1])
		}
	}
	return strings.Join(parts, " ")
}

// Running or asleep until then, each a stop has asleep is asleep and no more, among
// those snoozed since, whatever the order.
func TestAfterAStop_ASessionIsAsleepAndNoMore(t *testing.T) {
	sessions := []Session{
		asleepFor("nap", time.Minute), ran("worker", agents.Working, time.Hour), ran("asker", agents.Asking, 40*time.Minute), ran("shell", agents.Shell, time.Hour),
		doing("eager", agents.Working, time.Minute), {Name: "wedge", NotAnswering: true, Asleep: true},
	}
	for _, o := range orderNames {
		m, _ := stoppedList(t, o.order, 120, 50, restartedAt(testNow), sessions...)
		if text := listText(m); strings.Contains(text, "was ") || strings.Contains(text, "BEFORE") {
			t.Errorf("%s: the list is\n%s\nwant nothing said of before the stop", o.name, text)
		}
		if row := rowWith(t, m, "asker"); o.order != prefs.ModeByState && !strings.Contains(row, "asleep") {
			t.Errorf("%s: the row reads %q, want it asleep", o.name, row)
		}
		if got, want := headingsOf(m), "WORKING: eager ASLEEP: asker nap shell worker NOT ANSWERING: wedge"; o.order == prefs.ModeByState && got != want {
			t.Errorf("the list is\n%s\nwant\n%s", got, want)
		}
	}
}

func TestTheStopBand_SaysWhatStoppedAndWhen(t *testing.T) {
	slept := ran("ledger", agents.Waiting, time.Hour)
	at := func(day int, clock string) time.Time {
		t.Helper()
		of, err := time.Parse("15:04", clock)
		if err != nil {
			t.Fatal(err)
		}
		return time.Date(testNow.Year(), testNow.Month(), testNow.Day()+day, of.Hour(), of.Minute(), 0, 0, testNow.Location())
	}
	weekday := at(-3, "08:12").Format("Monday")
	date := at(-20, "08:12").Format("2 January")
	for name, tt := range map[string]struct {
		stop     Stop
		sessions []Session
		want     string
	}{
		"a restart today":             {restartedAt(at(0, "00:12")), []Session{slept}, "This Mac restarted at 00:12. Everything is asleep until you open it."},
		"yesterday":                   {restartedAt(at(-1, "23:59")), []Session{slept}, "This Mac restarted yesterday at 23:59. Everything is asleep until you open it."},
		"this week":                   {restartedAt(at(-3, "08:12")), []Session{slept}, "This Mac restarted on " + weekday + " at 08:12. Everything is asleep until you open it."},
		"weeks ago":                   {restartedAt(at(-20, "08:12")), []Session{slept}, "This Mac restarted on " + date + " at 08:12. Everything is asleep until you open it."},
		"a logout":                    {Stop{At: at(0, "00:12"), Untold: true}, []Session{slept}, "Your sessions stopped at 00:12. Everything is asleep until you open it."},
		"nothing tells when":          {Stop{Untold: true}, []Session{slept}, "Your sessions stopped. Everything is asleep until you open it."},
		"with one running":            {restartedAt(at(0, "00:12")), []Session{slept, doing("eager", agents.Working, 0)}, "This Mac restarted at 00:12. Everything else is asleep until you open it."},
		"with all asleep before":      {restartedAt(at(0, "00:12")), []Session{napSince(at(-1, "12:00"))}, "This Mac restarted at 00:12. Everything is asleep until you open it."},
		"once told of":                {Stop{At: testNow, Restarted: true}, []Session{slept}, ""},
		"with none asleep":            {restartedAt(testNow), []Session{doing("eager", agents.Working, 0)}, ""},
		"with one snoozed since":      {restartedAt(at(0, "00:12")), []Session{napSince(testNow)}, ""},
		"with no session":             {restartedAt(testNow), nil, ""},
		"with one not answering":      {restartedAt(testNow), []Session{{Name: "wedge", NotAnswering: true, Asleep: true}}, ""},
		"with no stop there ever was": {Stop{}, []Session{asleepFor("nap", time.Minute)}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := stoppedList(t, prefs.ModeByState, 160, 30, tt.stop, tt.sessions...)
			if got := bandText(m); got != tt.want && got != noticeBarGlyph+" "+tt.want {
				t.Errorf("the band reads %q, want %q", got, tt.want)
			}
		})
	}
}

// The time is the person's own, whatever clock the machine's is kept on.
func TestWhenWas_IsOnThePersonsClock(t *testing.T) {
	east := time.FixedZone("east", 10*60*60)
	at := time.Date(2026, 11, 3, 22, 12, 0, 0, time.UTC)
	if got := whenWas(at, time.Date(2026, 11, 4, 9, 0, 0, 0, east)); got != " at 08:12" {
		t.Errorf("whenWas = %q, want this morning at 08:12", got)
	}
	if got := whenWas(at, time.Date(2026, 11, 4, 9, 0, 0, 0, time.UTC)); got != " yesterday at 22:12" {
		t.Errorf("whenWas = %q, want yesterday at 22:12", got)
	}
	if got := whenWas(at, time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)); got != " on 3 November 2026 at 22:12" {
		t.Errorf("whenWas = %q, want the year it was in", got)
	}
}

func TestEscTakesTheStopBandDownForGood(t *testing.T) {
	restart := restartedAt(testNow.Add(-time.Hour))
	m, kept := stoppedList(t, prefs.ModeByState, 120, 30, restart, ran("ledger", agents.Waiting, time.Hour))

	listed := m.readListing()
	m, cmd := pressKeys(m, keyEsc)
	if quits(cmd) || bandText(m) != "" {
		t.Fatalf("Esc quits %v, the band reads %q; want it down and the list open", quits(cmd), bandText(m))
	}
	if kept.told != 1 {
		t.Fatalf("it was told %d times, want once", kept.told)
	}
	m = asModel(t, dropCmd(m.Update(listed)))
	if got := bandText(m); got != "" {
		t.Errorf("a listing read before that was kept brings back %q", got)
	}
	if _, cmd = pressKeys(m, keyEsc); !quits(cmd) {
		t.Error("with the band down, Esc doesn't leave")
	}

	kept.last = restartedAt(testNow)
	m = asModel(t, dropCmd(m.Update(m.readListing())))
	if bandText(m) == "" {
		t.Error("another restart shows no band, want it told of")
	}
}

// The band tells the day by the calendar, which turns at midnight whatever the
// sessions' ages do.
func TestTheStopBandSaysTheDayPastMidnight(t *testing.T) {
	midnight := time.Date(testNow.Year(), testNow.Month(), testNow.Day()+1, 0, 0, 0, 0, testNow.Location())
	open := func(t *testing.T, untold bool) *watchedPicker {
		// Its age next reads otherwise after the next midnight.
		p := watchedList(t, ran("ledger", agents.Waiting, 400*24*time.Hour+time.Hour))
		stop := restartedAt(testNow.Add(-time.Hour))
		stop.Untold = untold
		p.stopKeeper, p.stop = &stopKept{last: stop}, stop
		return p
	}

	p := open(t, true)
	w := p.watch()
	*p.now = midnight.Add(-time.Second)
	if _, changed := w.look(); changed || !strings.Contains(bandText(p.Model), "restarted at 11:00") {
		t.Fatalf("before midnight the watch woke %v, the band %q; want it asleep and today's", changed, bandText(p.Model))
	}
	*p.now = midnight
	found, changed := w.look()
	if !changed {
		t.Fatal("the watch slept through midnight")
	}
	p.takeIn(t, found)
	if got := bandText(p.Model); !strings.Contains(got, "restarted yesterday at 11:00") {
		t.Errorf("past midnight the band reads %q, want it yesterday's", got)
	}

	told := open(t, false)
	w = told.watch()
	*told.now = midnight
	if _, changed := w.look(); changed {
		t.Error("with no band shown the watch woke at midnight for nothing")
	}
}

// Told of in another picker, or by a session opened anywhere, the band goes
// from every open list.
func TestTheStopBandGoesOnceToldOfElsewhere(t *testing.T) {
	m, kept := stoppedList(t, prefs.ModeByState, 120, 30, restartedAt(testNow), ran("ledger", agents.Waiting, time.Hour))
	watcher := &watcherStub{stamp: Stamp{Sessions: "s1"}}
	m.watcher = watcher
	watch := m.sessionWatch()

	kept.last.Untold = false
	watcher.stamp.Sessions = "s2"
	found, changed := watch.look()
	if !changed {
		t.Fatal("the watch found nothing changed")
	}
	if m = asModel(t, dropCmd(m.Update(found))); bandText(m) != "" {
		t.Errorf("the band reads %q, want it gone", bandText(m))
	}
}

// Finding and a pick have Esc and the band's place for their own.
func TestTheStopBandStandsAsideForFindingAndAPick(t *testing.T) {
	for name, keys := range map[string][]string{"finding": {"/"}, "found": {"/", "l", "tab"}, "a pick": {"m"}} {
		t.Run(name, func(t *testing.T) {
			m, kept := stoppedList(t, prefs.ModeByState, 120, 30, restartedAt(testNow), ran("ledger", agents.Waiting, time.Hour))
			for _, k := range keys {
				if k == "tab" {
					m, _ = pressKeys(m, keyTab)
				} else {
					m, _ = pressKeys(m, press([]rune(k)[0]))
				}
			}
			if got := bandText(m); strings.Contains(got, "restarted") {
				t.Errorf("the band reads %q", got)
			}
			if m, _ = pressKeys(m, keyEsc); !strings.Contains(bandText(m), "restarted") || kept.told != 0 {
				t.Errorf("after its own Esc the band reads %q, told of %d times; want it back, untold", bandText(m), kept.told)
			}
		})
	}
}

// A band nobody can keep word of is told again by the next picker, and by this
// one no more.
func TestAStopThatCantBeKeptAsToldStaysDownHere(t *testing.T) {
	m, kept := stoppedList(t, prefs.ModeByState, 120, 30, restartedAt(testNow), ran("ledger", agents.Waiting, time.Hour))
	kept.locked = true
	m, _ = pressKeys(m, keyEsc)
	m = asModel(t, dropCmd(m.Update(m.readListing())))
	if bandText(m) != "" {
		t.Errorf("the band reads %q, want it down", bandText(m))
	}
}

// Each look at the list needs the rows of the band over it, and counting them draws
// it, so a key does that once, not at each look.
func TestAKeyDrawsTheStopBandOnce(t *testing.T) {
	drawn := 0.0
	allocs := func(untold bool) float64 {
		sessions := append(workingSessions(30), ran("zed", agents.Waiting, time.Hour))
		stop := restartedAt(testNow.Add(-time.Hour))
		stop.Untold = untold
		p := watchedList(t, sessions...)
		p.Model = stood(asModel(t, dropCmd(p.Update(SessionsMsg{Sessions: sessions, Stop: stop}))))
		if shows := bandText(p.Model) != ""; shows != untold {
			t.Fatalf("setup: the band shows %v, want %v", shows, untold)
		}
		if untold {
			drawn = testing.AllocsPerRun(20, func() { p.renderSessionBandSlot() })
		}
		return testing.AllocsPerRun(20, func() { pressKeys(p.Model, keyDown) })
	}
	if with, without := allocs(true), allocs(false); with > without+1.5*drawn {
		t.Errorf("a key allocates %.0f times under the band and %.0f without it, the band itself %.0f", with, without, drawn)
	}
}
