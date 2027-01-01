package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/programstatus"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

func TestPickerRowsSayWhatTheirSessionsDo(t *testing.T) {
	const pid = 4242
	made := testBoot.Add(time.Hour)
	changed := made.Add(10 * time.Minute)
	stopped := made.Add(time.Hour)

	entry := func(asleep sessionindex.Asleep) sessionindex.Entry {
		return sessionindex.Entry{Name: "dock", CreatedAt: made, PID: pid, Owed: true, Asleep: asleep}
	}
	heard := func(t *testing.T, said programstatus.State) agents.Records {
		return agents.Records{"dock": heardOf(made, pid, said, changed, thisProcess(t))}
	}
	live := []backend.Session{{Name: "dock", Created: made, PID: pid, Dir: "/work"}}

	// left is dock's agent as it was last heard, its program gone since.
	left := func(said programstatus.State) func(t *testing.T) agents.Records {
		return func(t *testing.T) agents.Records {
			records := heard(t, said)
			dock := records["dock"]
			dock.Program.Started = dock.Program.Started.Add(-time.Hour)
			records["dock"] = dock
			return records
		}
	}
	before, after := changed.Add(-time.Minute), changed.Add(time.Minute)

	for name, tt := range map[string]struct {
		live   []backend.Session
		entry  sessionindex.Entry
		heard  func(t *testing.T) agents.Records
		asleep bool
		want   agents.Doing
		looked time.Time
		// attached is that a terminal has the session open.
		attached bool
	}{
		"running, its agent gone and nobody there since": {
			live: live, entry: entry(sessionindex.Asleep{}), heard: left(programstatus.Working), looked: before, want: agents.Doing{Since: changed},
		},
		"running, its agent gone and the session left since": {
			live: live, entry: entry(sessionindex.Asleep{}), heard: left(programstatus.Idle), looked: after, want: agents.Doing{Since: after},
		},
		"running, its agent finished, gone, and looked at": {
			live: live, entry: entry(sessionindex.Asleep{}), heard: left(programstatus.Done), looked: after, want: agents.Doing{Since: after},
		},
		"running, its agent's turn ended, and opened and left since": {
			live: live, entry: entry(sessionindex.Asleep{}), heard: func(t *testing.T) agents.Records { return heard(t, programstatus.Done) },
			looked: after, want: agents.Doing{Mark: agents.Waiting, Since: changed},
		},
		"running, its agent's turn ended with a terminal on it since before": {
			live: live, attached: true, entry: entry(sessionindex.Asleep{}), heard: func(t *testing.T) agents.Records { return heard(t, programstatus.Done) },
			looked: before, want: agents.Doing{Mark: agents.Waiting, Since: changed},
		},
		"running, no record of an agent, and the session left since": {
			live: live, entry: entry(sessionindex.Asleep{}), looked: after, want: agents.Doing{Since: after},
		},
		"running, last looked at before it was made, under its name": {
			live: live, entry: entry(sessionindex.Asleep{}), looked: made.Add(-time.Minute), want: agents.Doing{Since: made},
		},
		"running, its agent at work": {
			live, entry(sessionindex.Asleep{}), func(t *testing.T) agents.Records { return heard(t, programstatus.Working) }, false,
			agents.Doing{Mark: agents.Working, Since: changed}, time.Time{}, false,
		},
		"running, its agent having done nothing since it started": {
			live, entry(sessionindex.Asleep{}), func(t *testing.T) agents.Records { return heard(t, programstatus.Idle) }, false,
			agents.Doing{Mark: agents.Waiting, Since: changed}, time.Time{}, false,
		},
		"running with no agent, a shell since it was made": {
			live, entry(sessionindex.Asleep{}), nil, false, agents.Doing{Since: made}, time.Time{}, false,
		},
		"snoozed, asleep since": {
			nil, entry(sessionindex.Asleep{At: stopped, By: sessionindex.AsleepBySnooze}),
			func(t *testing.T) agents.Records { return heard(t, programstatus.Idle) }, true, agents.Doing{Since: stopped}, time.Time{}, false,
		},
		"asleep since a stop, which changed nothing of its age": {
			nil, entry(sessionindex.Asleep{At: stopped, By: sessionindex.AsleepByStop}),
			func(t *testing.T) agents.Records { return heard(t, programstatus.Idle) }, true, agents.Doing{Since: changed}, time.Time{}, false,
		},
		"asleep since a stop with no agent, counted from when somebody was last there": {
			entry: entry(sessionindex.Asleep{At: stopped, By: sessionindex.AsleepByStop}), asleep: true, looked: after, want: agents.Doing{Since: after},
		},
		"asleep since a stop, its agent left for a shell, counted from its last word": {
			entry: entry(sessionindex.Asleep{At: stopped, By: sessionindex.AsleepByStop}).Having(foreground.AtPrompt()),
			heard: left(programstatus.Working), looked: before, asleep: true, want: agents.Doing{Since: changed},
		},
		"asleep since a stop, its agent left for a shell somebody was in since, counted from then": {
			entry: entry(sessionindex.Asleep{At: stopped, By: sessionindex.AsleepByStop}).Having(foreground.AtPrompt()),
			heard: left(programstatus.Working), looked: after, asleep: true, want: agents.Doing{Since: after},
		},
		"asleep since a stop with its agent there, a look since saying nothing of it": {
			entry: entry(sessionindex.Asleep{At: stopped, By: sessionindex.AsleepByStop}).Having(foreground.Running("agent", pid, made)),
			heard: left(programstatus.Working), looked: after, asleep: true, want: agents.Doing{Since: changed},
		},
		"asleep since a stop with no agent, counted from when it was made": {
			nil, entry(sessionindex.Asleep{At: stopped, By: sessionindex.AsleepByStop}), nil, true, agents.Doing{Since: made}, time.Time{}, false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := backendtest.New(tt.live...)
			if tt.attached {
				fake.SetAttached("dock", 1)
			}
			withBackendDeps(t, BackendDeps{Backend: fake})
			dir := seedIndex(t, tt.entry)
			if tt.heard != nil {
				stageAgents(t, dir, tt.heard(t))
			}
			if !tt.looked.IsZero() {
				lookedAt(t, dir, "dock", tt.looked)
			}
			rows, err := pickerLister{ctx: t.Context(), b: fake}.ListSessions()
			if err != nil || len(rows) != 1 {
				t.Fatalf("ListSessions = %+v, %v; want one row", rows, err)
			}
			if got := rows[0]; got.Asleep != tt.asleep || got.Attached != tt.attached || got.Doing.Mark != tt.want.Mark || !got.Doing.Since.Equal(tt.want.Since) {
				t.Errorf("asleep %v, attached %v, doing %+v; want asleep %v, attached %v, doing %+v", got.Asleep, got.Attached, got.Doing, tt.asleep, tt.attached, tt.want)
			}
		})
	}
}

// npmAs is npm found with a session's terminal, the process p.
func npmAs(p backend.Process) foreground.State {
	return foreground.Running("npm", p.PID, p.Started)
}

// endedProgram is a program that ran and has gone.
func endedProgram(t *testing.T) backend.Process {
	t.Helper()
	held, program := startProgram(t)
	if err := held.Signal(held.PID(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if !harnesstest.PollUntil(t, 10*time.Second, time.Millisecond, func() bool {
		_, err := proctable.Read(program.PID)
		return errors.Is(err, proctable.ErrGone)
	}) {
		t.Fatalf("process %d never ended", program.PID)
	}
	return program
}

// With no agent heard, a row says what the saver last found with its session's
// terminal. While the session runs, that is only of its own creation and a
// program that runs still.
func TestPickerRowsSayWhatTheirSessionsRun(t *testing.T) {
	made := testBoot.Add(time.Hour)
	ended := endedProgram(t)
	here, gone := npmAs(thisProcess(t)), npmAs(ended)
	// The sessions' own process is one that has gone, never whatever runs here.
	pid := ended.PID
	reused := here
	reused.Started = reused.Started.Add(-time.Hour)
	live := []backend.Session{{Name: "dock", Created: made, PID: pid, Dir: "/work"}}
	entry := func(has foreground.State) sessionindex.Entry {
		return sessionindex.Entry{Name: "dock", CreatedAt: made, PID: pid}.Having(has)
	}
	stopped := entry(here)
	stopped.Owed, stopped.Asleep = true, sessionindex.Asleep{At: made.Add(time.Hour), By: sessionindex.AsleepByStop}
	another := entry(here)
	another.CreatedAt, another.Owed = made.Add(-time.Minute), true
	another = another.Having(foreground.State{}).Having(here)
	running, shell := agents.Doing{Mark: agents.Unheard, Program: "npm"}, agents.Doing{}

	for name, tt := range map[string]struct {
		live  []backend.Session
		entry sessionindex.Entry
		// heard is that the program found reported that it works.
		heard bool
		want  agents.Doing
	}{
		"running a program":                        {live: live, entry: entry(here), want: running},
		"its program gone since it was found":      {live: live, entry: entry(gone), want: shell},
		"its program heard, and gone":              {live: live, entry: entry(gone), heard: true, want: shell},
		"its program's pid another's since":        {live: live, entry: entry(reused), want: shell},
		"at its prompt":                            {live: live, entry: entry(foreground.AtPrompt()), want: shell},
		"running, never looked at":                 {live: live, entry: entry(foreground.State{}), want: shell},
		"running, its entry an earlier creation's": {live: live, entry: another, want: shell},
		"stopped running a program":                {entry: stopped, want: shell},
	} {
		t.Run(name, func(t *testing.T) {
			fake := backendtest.New(tt.live...)
			withBackendDeps(t, BackendDeps{Backend: fake})
			dir := seedIndex(t, tt.entry)
			if tt.heard {
				found := backend.Process{PID: tt.entry.Foreground.PID, Started: tt.entry.Foreground.Started}
				stageAgents(t, dir, agents.Records{"dock": heardOf(made, pid, programstatus.Working, made, found)})
			}
			rows, err := pickerLister{ctx: t.Context(), b: fake}.ListSessions()
			if err != nil || len(rows) != 1 {
				t.Fatalf("ListSessions = %+v, %v; want one row", rows, err)
			}
			want := tt.want
			want.Since = made
			if got := rows[0].Doing; got != want {
				t.Errorf("doing %+v, want %+v", got, want)
			}
			if again := newPickerWatcher(t.TempDir(), &terminalWatch{b: backendtest.New()}).Doing(rows)[0].Doing; again != want {
				t.Errorf("watched, it is doing %+v, want %+v", again, want)
			}
		})
	}
}

// lookedAt records that somebody last looked at the session name at at.
func lookedAt(t *testing.T, dir, name string, at time.Time) {
	t.Helper()
	if err := state.Look(dir, name); err != nil {
		t.Fatalf("Look: %v", err)
	}
	stem, err := state.SessionStem(name)
	if err != nil {
		t.Fatalf("SessionStem: %v", err)
	}
	if err := os.Chtimes(filepath.Join(dir, "looked", stem), at, at); err != nil {
		t.Fatal(err)
	}
}

// The watcher reads what the agents are doing afresh, and nothing else: it asks
// no session anything, and what it was given stays as it was.
func TestPickerWatcher_Doing(t *testing.T) {
	made := testBoot.Add(time.Hour)
	dir := isolateStateDir(t)
	stageAgents(t, dir, agents.Records{
		"dock": heardOf(made, 7, programstatus.Blocked, made.Add(time.Minute), thisProcess(t)),
		"gone": heardOf(made, 8, programstatus.Blocked, made.Add(time.Minute), thisProcess(t)),
		"mute": heardOf(made, 9, programstatus.Blocked, made.Add(time.Minute), thisProcess(t)),
	})
	slept := agents.Doing{Since: made.Add(time.Hour)}
	given := []tui.Session{
		{Name: "dock", Created: made, PID: 7},
		{Name: "gone", Asleep: true, Doing: slept},
		{Name: "mute", NotAnswering: true},
		{Name: "bare", Created: made, PID: 10},
	}
	before := slices.Clone(given)

	got := newPickerWatcher(t.TempDir(), &terminalWatch{b: backendtest.New()}).Doing(given)

	want := slices.Clone(given)
	want[0].Doing = agents.Doing{Mark: agents.Asking, Since: made.Add(time.Minute)}
	want[3].Doing = agents.Doing{Since: made}
	if !slices.EqualFunc(got, want, func(a, b tui.Session) bool {
		return a.Name == b.Name && a.Doing.Mark == b.Doing.Mark && a.Doing.Since.Equal(b.Doing.Since)
	}) {
		t.Errorf("Doing =\n%+v\nwant\n%+v", got, want)
	}
	if !slices.Equal(given, before) {
		t.Errorf("the sessions given were changed: %+v", given)
	}
}

// Terminals come and go with no listing of the sessions: they are counted as a runner
// comes or goes, and once more after, since its session has it only then, and not while
// nothing does.
func TestPickerWatcher_CountsTerminalsAsRunnersComeAndGo(t *testing.T) {
	dir := isolateStateDir(t)
	fake := backendtest.New(backend.Session{Name: "dock", Created: joinCreated}, backend.Session{Name: "mute", Created: joinCreated})
	w := newPickerWatcher(t.TempDir(), &terminalWatch{b: fake})
	sessions := []tui.Session{{Name: "dock", Created: joinCreated}, {Name: "mute", NotAnswering: true}}
	look := func(want bool) {
		t.Helper()
		sessions = w.Doing(sessions)
		if sessions[0].Attached != want || sessions[1].Attached {
			t.Fatalf("attached are %v and %v, want %v and never one that isn't answering", sessions[0].Attached, sessions[1].Attached, want)
		}
	}
	counts := func() int { return len(fake.CallsTo(backendtest.OpAttached)) }
	look(false)
	look(false)
	quiet := counts()
	for range 5 {
		look(false)
	}
	if got := counts(); got != quiet {
		t.Errorf("with nothing come or gone the terminals were counted %d times", got-quiet)
	}

	runner := filepath.Join(runnerreg.New(dir).Dir(), "one.json")
	if err := errors.Join(os.Mkdir(filepath.Dir(runner), 0o700), os.WriteFile(runner, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	look(false)
	fake.SetAttached("dock", 1)
	fake.SetAttached("mute", 1)
	look(true)
	fake.Fail(backendtest.OpAttached, errListBoom)
	if err := os.Remove(runner); err != nil {
		t.Fatal(err)
	}
	look(true) // What couldn't be told stays.
	fake.Fail(backendtest.OpAttached, nil)
	fake.SetAttached("dock", 0)
	look(false)
}

// A listing whose terminals can't all be counted keeps what was last known of the rest, and
// the next look counts them again.
func TestPickerLister_KeepsTheTerminalsItCantCount(t *testing.T) {
	isolateStateDir(t)
	named := func(name string) backend.Session { return backend.Session{Name: name, Created: joinCreated} }
	fake := backendtest.New(named("chart"), named("dock"))
	terminals := &terminalWatch{b: fake}
	lister, w := pickerLister{ctx: t.Context(), b: fake, terminals: terminals}, newPickerWatcher(t.TempDir(), terminals)
	on := func(sessions []tui.Session) string {
		var names []string
		for _, s := range sessions {
			if s.Attached {
				names = append(names, s.Name)
			}
		}
		slices.Sort(names)
		return strings.Join(names, " ")
	}
	list := func(want string) []tui.Session {
		t.Helper()
		sessions, err := lister.ListSessions()
		if err != nil || on(sessions) != want {
			t.Fatalf("listed with terminals on %q, %v; want them on %q", on(sessions), err, want)
		}
		return sessions
	}
	fake.SetAttached("dock", 1)
	w.Doing(w.Doing(list("dock"))) // The first two looks count, as a picker opens.

	fake.Fail(backendtest.OpAttached, errListBoom)
	fake.SetAttached("dock", 0)
	sessions := list("dock")
	fake.Fail(backendtest.OpAttached, nil)
	if got := on(w.Doing(sessions)); got != "" {
		t.Errorf("the next look has terminals on %q, want them counted again", got)
	}
}

// A stamp is the same until something the list shows may have changed, and tells
// the sessions from the projects.
func TestPickerWatcher_Stamp(t *testing.T) {
	zmxDir, stateDir := t.TempDir(), isolateStateDir(t)
	projects := filepath.Join(t.TempDir(), "projects.json")
	t.Setenv("PORTAL_PROJECTS_FILE", projects)
	write := func(path, text string) func() {
		return func() {
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatalf("write %s: %v", path, err)
			}
		}
	}
	w := newPickerWatcher(zmxDir, &terminalWatch{b: backendtest.New()})

	for _, step := range []struct {
		name               string
		change             func()
		sessions, projects bool
	}{
		{"nothing", func() {}, false, false},
		{"a session begun", write(filepath.Join(zmxDir, "dock"), ""), true, false},
		{"a session ended", func() { _ = os.Remove(filepath.Join(zmxDir, "dock")) }, true, false},
		{"the index written", write(sessionindex.Path(stateDir), "{}"), true, false},
		{"the projects written", write(projects, "{}"), false, true},
		{"what the agents do, which is read each time", write(agents.Path(stateDir), "{}"), false, false},
		{"the projects gone", func() { _ = os.Remove(projects) }, false, true},
	} {
		before := w.Stamp()
		if again := w.Stamp(); again != before {
			t.Fatalf("before %s two stamps differ: %+v, %+v", step.name, before, again)
		}
		step.change()
		after := w.Stamp()
		if (after.Sessions != before.Sessions) != step.sessions || (after.Projects != before.Projects) != step.projects {
			t.Errorf("%s: %+v became %+v; want the sessions' to change %v and the projects' %v", step.name, before, after, step.sessions, step.projects)
		}
	}
}

// playedPicker runs a picker's commands as its program would, until its frame
// shows until or the time is up.
type playedPicker struct {
	model   tea.Model
	said    chan tea.Msg
	running sync.WaitGroup
}

// playPicker has the test wait at its end for the picker to stop looking. One left
// at it forks, and a child holds any lock file open until it execs: for a moment, but
// all of the wait of a later test in a bubble, whose clock jumps.
func playPicker(t *testing.T) *playedPicker {
	t.Helper()
	p := &playedPicker{said: make(chan tea.Msg, 64)}
	t.Cleanup(func() {
		closed := make(chan struct{})
		go func() { p.running.Wait(); close(closed) }()
		select {
		case <-closed:
		case <-time.After(10 * time.Second):
			t.Error("the closed picker still looks at its sessions")
		}
	})
	return p
}

func (p *playedPicker) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	p.running.Go(func() {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, each := range batch {
				p.run(each)
			}
			return
		}
		p.said <- msg
	})
}

func (p *playedPicker) awaitFrame(t *testing.T, until string) {
	t.Helper()
	deadline := time.After(20 * time.Second)
	for !strings.Contains(frameOf(p.model), until) {
		select {
		case msg := <-p.said:
			var cmd tea.Cmd
			p.model, cmd = p.model.Update(msg)
			p.run(cmd)
		case <-deadline:
			t.Fatalf("the picker never showed %q:\n%s", until, frameOf(p.model))
		}
	}
}

// An open picker comes to show what changes under it, with nobody touching it,
// and leaves nothing looking once it has closed.
func TestPicker_KeepsItsListAsItsSessionsAre(t *testing.T) {
	fake, dir, _ := stageSnoozable(t)
	stageRealPickers(t, fake)
	setPrefsFile(t, `{"session_list_mode":"by-state"}`)
	picker := playPicker(t)
	withFuncSeam(t, &runProgramFunc, func(m tui.Model, _ <-chan struct{}) (tea.Model, error) {
		picker.model, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		picker.run(m.Init())
		picker.awaitFrame(t, "SHELL  2")

		stageAgents(t, dir, agents.Records{
			"api-x7Kd9a": heardRecord(programstatus.Blocked, joinCreated.Add(time.Minute), thisProcess(t)),
		})
		picker.awaitFrame(t, "ASKING  1")

		saveIndex(t, dir, sessionindex.Entry{Name: "api-x7Kd9a", Label: "renamed elsewhere", CreatedAt: joinCreated, PID: 4242})
		picker.awaitFrame(t, "renamed elsewhere")
		return picker.model, nil
	})

	if _, _, err := runRootCmd(t, "open"); err != nil {
		t.Fatalf("open: %v", err)
	}
}
