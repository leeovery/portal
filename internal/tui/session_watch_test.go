package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// watcherStub tells the watch what stands behind the list, and counts its
// looks.
type watcherStub struct {
	stamp Stamp
	doing map[string]agents.Doing
	looks int
}

func (w *watcherStub) Stamp() Stamp {
	w.looks++
	return w.stamp
}

func (w *watcherStub) Doing(sessions []Session) []Session {
	next := slices.Clone(sessions)
	for i := range next {
		if d, heard := w.doing[next[i].Name]; heard {
			next[i].Doing = d
		}
	}
	return next
}

// askedLister lists sessions, counting how often it is asked.
type askedLister struct {
	sessions []Session
	err      error
	asked    int
}

func (l *askedLister) ListSessions() ([]Session, error) {
	l.asked++
	return l.sessions, l.err
}

// countingProjects holds the projects, counting how often they are loaded.
type countingProjects struct {
	stubProjectStore
	catalog project.Catalog
	loads   int
}

func (p *countingProjects) Load() (project.Catalog, error) {
	p.loads++
	return p.catalog, nil
}

// watchedPicker is an open list of sessions, and all that stands behind it. The
// clock is the test's.
type watchedPicker struct {
	Model
	watcher  *watcherStub
	lister   *askedLister
	projects *countingProjects
	now      *time.Time
}

func watchedList(t *testing.T, sessions ...Session) *watchedPicker {
	t.Helper()
	return watchedListOn(t, func(*Model) {}, sessions...)
}

// watchedListOn is watchedList, staged before its first list is read, as what the
// picker opens on is.
func watchedListOn(t *testing.T, stage func(*Model), sessions ...Session) *watchedPicker {
	t.Helper()
	now := testNow
	p := &watchedPicker{
		watcher:  &watcherStub{stamp: Stamp{Sessions: "s1", Projects: "p1"}},
		lister:   &askedLister{sessions: sessions},
		projects: &countingProjects{catalog: orderedCatalog()},
		now:      &now,
	}
	m := Build(Deps{
		Lister: p.lister, ProjectStore: p.projects, Watcher: p.watcher, WatchEvery: time.Millisecond,
		InitialMode: prefs.ModeMostRecent, AgesAsOf: func() time.Time { return *p.now },
	})
	m.now = func() time.Time { return *p.now }
	stage(&m)
	m = resizedTo(t, m, 120, 40)
	m = asModel(t, dropCmd(m.Update(m.readListing())))
	p.Model = stood(asModel(t, dropCmd(m.Update(m.readProjects()))))
	t.Cleanup(func() { p.StopWatching() })
	p.watcher.looks, p.lister.asked, p.projects.loads = 0, 0, 0
	return p
}

// watch is the watch the picker would begin now.
func (p *watchedPicker) watch() sessionWatch { return p.sessionWatch() }

// takeIn lands what the watch under way found.
func (p *watchedPicker) takeIn(t *testing.T, found tea.Msg) tea.Cmd {
	t.Helper()
	updated, cmd := p.Update(watchedMsg{gen: p.watchGen, found: found, listed: p.watcher.stamp.Sessions})
	p.Model = updated.(Model)
	return cmd
}

// An open list with nothing happening is looked at and nothing more: no
// session is listed, no project loaded, and nothing said, so nothing is drawn.
func TestAListNothingHappensToCostsALook(t *testing.T) {
	p := watchedList(t, workingSessions(3)...)
	w := p.watch()
	for range 50 {
		if found, changed := w.look(); changed {
			t.Fatalf("a look found %T with nothing changed", found)
		}
	}
	if p.watcher.looks != 50 || p.lister.asked != 0 || p.projects.loads != 0 {
		t.Errorf("50 looks read the files' stamps %d times, listed %d and loaded the projects %d; want 50, 0 and 0",
			p.watcher.looks, p.lister.asked, p.projects.loads)
	}
}

// Nothing behind the list changes as a session stops answering, or starts to, or
// its daemon is killed outright, so the sessions are listed again every so often
// all the same: soon, while one isn't answering.
func TestAWatchListsAgainEverySoOften(t *testing.T) {
	mute := []Session{doing("s00", agents.Working, time.Minute), {Name: "mute", NotAnswering: true}}
	for name, tt := range map[string]struct {
		was, is []Session
		within  time.Duration
		want    string
	}{
		"one not answering answers":       {mute, []Session{mute[0], doing("mute", agents.Idle, time.Minute)}, 5 * time.Second, "mute s00"},
		"one stops answering":             {workingSessions(2), []Session{workingSessions(1)[0], {Name: "s01", NotAnswering: true}}, 30 * time.Second, "s00 s01"},
		"one's daemon is killed outright": {workingSessions(2), workingSessions(1), 30 * time.Second, "s00"},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, tt.was...)
			w := p.watch()
			*p.now = p.now.Add(tt.within - time.Second)
			if _, changed := w.look(); p.lister.asked != 0 {
				t.Fatalf("listed %d times before its time, changed %v", p.lister.asked, changed)
			}
			*p.now = p.now.Add(time.Second)
			// Nothing has changed, so nothing is said, and it waits its time out again.
			w.reads = time.Time{}
			for range 3 {
				if found, changed := w.look(); changed {
					t.Fatalf("with nothing changed a look found %T", found)
				}
			}
			if p.lister.asked != 1 {
				t.Fatalf("listed %d times, want once", p.lister.asked)
			}
			p.lister.sessions = tt.is
			*p.now = p.now.Add(tt.within)
			found, changed := w.look()
			if !changed {
				t.Fatal("the change was never seen")
			}
			p.takeIn(t, found)
			if got := itemsOf(p.sessionList.Items()); got != tt.want {
				t.Errorf("the list holds %q, want %q", got, tt.want)
			}
		})
	}
}

// A watch that ends with something else found has still listed when it did, so
// the next lists no sooner.
func TestTheNextWatchKnowsWhenTheSessionsWereListed(t *testing.T) {
	p := watchedList(t, doing("s00", agents.Working, time.Minute))
	*p.now = p.now.Add(30 * time.Second)
	p.watcher.stamp.Sessions = "s2"
	p.watcher.doing = map[string]agents.Doing{"s00": {Mark: agents.Asking, Since: testNow}}
	w := p.watch()
	found, _ := w.look()
	if p.lister.asked != 1 {
		t.Fatalf("listed %d times, want once", p.lister.asked)
	}
	p.takeIn(t, found)
	w = p.watch()
	if w.look(); p.lister.asked != 1 {
		t.Errorf("the next watch listed them again at once")
	}
}

// The taken screen's read of its session corrects its row for good: a watch
// begun before it knows only the row as it was.
func TestATakenSessionsReadIsAReading(t *testing.T) {
	sessions := []Session{{Name: "mute", NotAnswering: true}, doing("s00", agents.Working, time.Minute)}
	answering := doing("mute", agents.Idle, time.Minute)
	taken := func(t *testing.T) *watchedPicker {
		p := watchedList(t, sessions...)
		p.sessionReader = readerFunc(func(string) (Session, bool, error) { return answering, true, nil })
		p.takenWatch.every = time.Millisecond
		p.modal, p.takenSession = modalTaken, sessions[0]
		return p
	}
	read := func(t *testing.T, p *watchedPicker) {
		p.Model = listedAs(t, p.Model, p.readTaken(takenWatchTickMsg{gen: p.takenWatch.gen})())
	}
	requireAnswering := func(t *testing.T, p *watchedPicker) {
		t.Helper()
		if p.rowOf("mute").NotAnswering {
			t.Error("its row says it isn't answering again")
		}
	}

	t.Run("an agent's change, seen by the watch it was read under", func(t *testing.T) {
		p := taken(t)
		w, gen := p.watch(), p.watchGen
		read(t, p)
		p.watcher.doing = map[string]agents.Doing{"s00": {Mark: agents.Asking, Since: testNow}}
		seen, _ := w.look()
		p.Model = listedAs(t, p.Model, watchedMsg{gen: gen, found: seen})
		requireAnswering(t, p)
		w = p.watch()
		seen, changed := w.look()
		if !changed {
			t.Fatal("the watch after it sees nothing of the agent's change")
		}
		p.takeIn(t, seen)
		requireAnswering(t, p)
		if p.rowOf("s00").Doing.Mark != agents.Asking {
			t.Error("the agent's change was lost")
		}
	})
	t.Run("one that finds nothing new leaves the watch to its work", func(t *testing.T) {
		p := taken(t)
		read(t, p)
		gen := p.watchGen
		if read(t, p); p.watchGen != gen {
			t.Error("the watch of the list began again")
		}
	})
	t.Run("a listing begun before it", func(t *testing.T) {
		p := taken(t)
		older := p.readListing()
		read(t, p)
		p.Model = listedAs(t, p.Model, older)
		requireAnswering(t, p)
	})
}

type readerFunc func(string) (Session, bool, error)

func (f readerFunc) ReadSession(name string) (Session, bool, error) { return f(name) }

func TestAWatchSaysWhatChanged(t *testing.T) {
	asking := agents.Doing{Mark: agents.Asking, Since: testNow}

	t.Run("an agent's state, listing nothing", func(t *testing.T) {
		p := watchedList(t, workingSessions(3)...)
		p.watcher.doing = map[string]agents.Doing{"s02": asking}
		w := p.watch()
		found, changed := w.look()
		if !changed || p.lister.asked != 0 {
			t.Fatalf("changed %v, listed %d times; want the change from the agents alone", changed, p.lister.asked)
		}
		p.takeIn(t, found)
		if got := itemsOf(p.sessionList.Items()); got != "s02 s00 s01" {
			t.Errorf("the list holds %q, want the one asking first", got)
		}
	})
	t.Run("a session more, once the files say something may have changed", func(t *testing.T) {
		p := watchedList(t, workingSessions(1)...)
		p.lister.sessions = workingSessions(2)
		w := p.watch()
		if _, changed := w.look(); changed || p.lister.asked != 0 {
			t.Fatal("the sessions were listed with the files as they were")
		}
		p.watcher.stamp.Sessions = "s2"
		found, changed := w.look()
		if !changed {
			t.Fatal("a session more changed nothing")
		}
		p.takeIn(t, found)
		if got := itemsOf(p.sessionList.Items()); got != "s00 s01" {
			t.Errorf("the list holds %q, want both", got)
		}
	})
	t.Run("nothing, where the files changed and no row did", func(t *testing.T) {
		p := watchedList(t, workingSessions(2)...)
		p.watcher.stamp.Sessions = "s2"
		w := p.watch()
		for range 5 {
			if found, changed := w.look(); changed {
				t.Fatalf("a look found %T", found)
			}
		}
		if p.lister.asked != 1 {
			t.Errorf("the sessions were listed %d times, want once for the one change", p.lister.asked)
		}
	})
	t.Run("nothing of a listing that failed, asked again", func(t *testing.T) {
		p := watchedList(t, workingSessions(2)...)
		p.watcher.stamp.Sessions, p.lister.err = "s2", errors.New("zmx: listing timed out")
		w := p.watch()
		if _, changed := w.look(); changed {
			t.Fatal("a failed listing changed something")
		}
		p.lister.err, p.lister.sessions = nil, workingSessions(3)
		if _, changed := w.look(); !changed {
			t.Error("the listing that answered next was never asked for")
		}
	})
	t.Run("the projects", func(t *testing.T) {
		p := watchedList(t, in(acmeAPI, doing("schema", agents.Working, 0)))
		p.watcher.stamp.Projects = "p2"
		p.projects.catalog.Projects[0].Name = "service"
		w := p.watch()
		found, changed := w.look()
		if !changed || p.projects.loads != 1 {
			t.Fatalf("changed %v, the projects loaded %d times; want once", changed, p.projects.loads)
		}
		p.takeIn(t, found)
		if row := rowWith(t, p.Model, "schema"); !containsWord(row, "acme/service") {
			t.Errorf("the row is %q, want its project's new name", row)
		}
	})
	t.Run("an age, as it turns and not before", func(t *testing.T) {
		p := watchedList(t, doing("schema", agents.Working, 90*time.Second))
		w := p.watch()
		*p.now = testNow.Add(29 * time.Second)
		if _, changed := w.look(); changed {
			t.Fatal("an age that reads the same was drawn again")
		}
		*p.now = testNow.Add(30 * time.Second)
		found, changed := w.look()
		if !changed {
			t.Fatal("an age that turned was not drawn")
		}
		p.takeIn(t, found)
		if row := rowWith(t, p.Model, "schema"); !containsWord(row, "2m") {
			t.Errorf("the row is %q, want its age 2m", row)
		}
	})
}

func containsWord(line, word string) bool { return slices.Contains(strings.Fields(line), word) }

// Whatever lands begins the next watch, in place of the last: there is one at a
// time, and what an old one saw is let go.
func TestOneWatchAtATime(t *testing.T) {
	p := watchedList(t, workingSessions(2)...)
	old := p.watchGen
	p.takeIn(t, nil)
	if p.watchGen != old+1 {
		t.Fatalf("the watch went from %d to %d, want the next", old, p.watchGen)
	}
	updated, cmd := p.Update(watchedMsg{gen: old, found: SessionsMsg{}})
	if m := updated.(Model); cmd != nil || itemsOf(m.sessionList.Items()) != "s00 s01" || m.watchGen != old+1 {
		t.Error("what an old watch saw was taken in")
	}
}

// A watch waits without a word, and ends when it is stopped.
func TestAWatchEndsWhenStopped(t *testing.T) {
	p := watchedList(t, workingSessions(1)...)
	cmd := (&p.Model).watchSessions()
	said := make(chan tea.Msg, 1)
	go func() { said <- cmd() }()
	select {
	case msg := <-said:
		t.Fatalf("a watch with nothing to see said %T", msg)
	case <-time.After(50 * time.Millisecond):
	}
	p.StopWatching()
	select {
	case msg := <-said:
		if msg != nil {
			t.Errorf("a stopped watch said %T, want nothing", msg)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a stopped watch goes on")
	}
}

func TestNoWatchBeforeTheSessionsAreIn(t *testing.T) {
	p := watchedList(t)
	p.sessionsLoaded = false
	if (&p.Model).watchSessions() != nil {
		t.Error("a watch began behind the loading page")
	}
	p.sessionsLoaded, p.Model.watcher = true, nil
	if (&p.Model).watchSessions() != nil {
		t.Error("a watch began with nothing to look through")
	}
}

// A session just killed doesn't come back for a moment from a reading of
// before, whichever lands first.
func TestAnOlderReadingUndoesNothing(t *testing.T) {
	sessions := workingSessions(3)
	left := without(sessions, "s01")
	killed := func(p *watchedPicker) tea.Msg {
		_, over := p.actOn(&sessionAct{session: sessions[1], fate: dies}, func() error { return nil })
		return over()
	}

	t.Run("a listing begun before the kill, landing after it", func(t *testing.T) {
		p := watchedList(t, sessions...)
		older := p.readListing()
		p.lister.sessions = left
		p.Model = listedAs(t, p.Model, killed(p))
		p.Model = listedAs(t, p.Model, older)
		if got := itemsOf(p.sessionList.Items()); got != "s00 s02" {
			t.Errorf("the list holds %q, want s01 gone for good", got)
		}
	})
	t.Run("an agent's change seen before the kill, landing after it", func(t *testing.T) {
		p := watchedList(t, sessions...)
		p.watcher.doing = map[string]agents.Doing{"s02": {Mark: agents.Asking, Since: testNow}}
		w, gen := p.watch(), p.watchGen
		seen, _ := w.look()
		p.lister.sessions = left
		p.Model = listedAs(t, p.Model, killed(p))
		p.Model = listedAs(t, p.Model, watchedMsg{gen: gen, found: seen})
		if got := itemsOf(p.sessionList.Items()); got != "s00 s02" {
			t.Errorf("the list holds %q, want s01 gone for good", got)
		}
	})
	t.Run("the kill's own listing, landing after an agent's change seen since", func(t *testing.T) {
		p := watchedList(t, sessions...)
		p.lister.sessions = left
		over := killed(p)
		p.watcher.doing = map[string]agents.Doing{"s02": {Mark: agents.Asking, Since: testNow}}
		w := p.watch()
		seen, _ := w.look()
		p.takeIn(t, seen)
		p.Model = listedAs(t, p.Model, over)
		if got := itemsOf(p.sessionList.Items()); got != "s00 s02" {
			t.Errorf("the list holds %q, want s01 gone as its kill lands", got)
		}
	})
	t.Run("a project renamed, and a load begun before", func(t *testing.T) {
		p := watchedList(t, in(acmeAPI, sessions[0]))
		older := p.readProjects()
		older.Projects = slices.Clone(older.Projects)
		p.projects.catalog = orderedCatalog()
		p.projects.catalog.Projects[0].Name = "service"
		p.Model = listedAs(t, p.Model, p.readProjects())
		p.Model = listedAs(t, p.Model, older)
		if row := rowWith(t, p.Model, "s00"); !containsWord(row, "acme/service") {
			t.Errorf("the row is %q, want the new name kept", row)
		}
	})
}

func listedAs(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	return asModel(t, dropCmd(m.Update(msg)))
}

// Two readings that show the same are the same, so neither is drawn.
func TestSessionsTheSame(t *testing.T) {
	s := doing("one", agents.Working, time.Minute)
	s.Created = testNow
	elsewhere := s
	elsewhere.Created = testNow.In(time.FixedZone("away", 3600))
	elsewhere.Doing.Since = s.Doing.Since.In(time.FixedZone("away", 3600))
	if !s.same(elsewhere) {
		t.Error("one read in another zone is told apart")
	}
	again := s
	again.Created = testNow.Add(time.Second)
	if s.same(again) {
		t.Error("another session made since under its name is taken for it")
	}

	running := s
	running.Foreground = foreground.Running("sleep", 100, testNow)
	next := running
	next.Foreground = foreground.Running("sleep", 101, testNow.Add(time.Second))
	if !running.same(next) {
		t.Error("a program run again under the same name is told apart")
	}
	for _, has := range []foreground.State{foreground.Running("vim", 100, testNow), foreground.AtPrompt(), {}} {
		if next.Foreground = has; running.same(next) || next.same(running) {
			t.Errorf("%+v is taken for the program there before", has)
		}
	}
}
