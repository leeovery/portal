package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/sessionindex"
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
	heard := func(t *testing.T, mark agents.Mark) agents.Records {
		return agents.Records{"dock": {Created: made, PID: pid, Mark: mark, Since: changed, Program: thisProcess(t)}}
	}
	live := []backend.Session{{Name: "dock", Created: made, PID: pid, Dir: "/work"}}

	for name, tt := range map[string]struct {
		live   []backend.Session
		entry  sessionindex.Entry
		heard  func(t *testing.T) agents.Records
		asleep bool
		want   agents.Doing
	}{
		"running, its agent at work": {
			live, entry(sessionindex.Asleep{}), func(t *testing.T) agents.Records { return heard(t, agents.Working) }, false,
			agents.Doing{Mark: agents.Working, Since: changed},
		},
		"running with no agent, a shell since it was made": {
			live, entry(sessionindex.Asleep{}), nil, false, agents.Doing{Since: made},
		},
		"snoozed, asleep since": {
			nil, entry(sessionindex.Asleep{At: stopped, By: sessionindex.AsleepBySnooze}),
			func(t *testing.T) agents.Records { return heard(t, agents.Idle) }, true, agents.Doing{Since: stopped},
		},
		"asleep since a stop, which changed nothing of its age": {
			nil, entry(sessionindex.Asleep{At: stopped, By: sessionindex.AsleepByStop}),
			func(t *testing.T) agents.Records { return heard(t, agents.Idle) }, true, agents.Doing{Mark: agents.Idle, Since: changed},
		},
		"asleep since a stop with no agent, counted from when it was made": {
			nil, entry(sessionindex.Asleep{At: stopped, By: sessionindex.AsleepByStop}), nil, true, agents.Doing{Since: made},
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := backendtest.New(tt.live...)
			withBackendDeps(t, BackendDeps{Backend: fake})
			dir := seedIndex(t, tt.entry)
			if tt.heard != nil {
				stageAgents(t, dir, tt.heard(t))
			}
			rows, err := pickerLister{ctx: t.Context(), b: fake}.ListSessions()
			if err != nil || len(rows) != 1 {
				t.Fatalf("ListSessions = %+v, %v; want one row", rows, err)
			}
			if got := rows[0]; got.Asleep != tt.asleep || got.Doing.Mark != tt.want.Mark || !got.Doing.Since.Equal(tt.want.Since) {
				t.Errorf("asleep %v, doing %+v; want asleep %v, doing %+v", got.Asleep, got.Doing, tt.asleep, tt.want)
			}
		})
	}
}

// The watcher reads what the agents are doing afresh, and nothing else: it asks
// no session anything, and what it was given stays as it was.
func TestPickerWatcher_Doing(t *testing.T) {
	made := testBoot.Add(time.Hour)
	dir := isolateStateDir(t)
	stageAgents(t, dir, agents.Records{
		"dock": {Created: made, PID: 7, Mark: agents.Asking, Since: made.Add(time.Minute), Program: thisProcess(t)},
		"gone": {Created: made, PID: 8, Mark: agents.Asking, Since: made.Add(time.Minute), Program: thisProcess(t)},
		"mute": {Created: made, PID: 9, Mark: agents.Asking, Since: made.Add(time.Minute), Program: thisProcess(t)},
	})
	slept := agents.Doing{Since: made.Add(time.Hour)}
	given := []tui.Session{
		{Name: "dock", Created: made, PID: 7},
		{Name: "gone", Asleep: true, Doing: slept},
		{Name: "mute", NotAnswering: true},
		{Name: "bare", Created: made, PID: 10},
	}
	before := slices.Clone(given)

	got := newPickerWatcher(t.TempDir()).Doing(given)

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
	w := newPickerWatcher(zmxDir)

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
	picker := &playedPicker{said: make(chan tea.Msg, 64)}
	withFuncSeam(t, &runProgramFunc, func(m tui.Model) (tea.Model, error) {
		picker.model, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		picker.run(m.Init())
		picker.awaitFrame(t, "SHELL  2")

		stageAgents(t, dir, agents.Records{"api-x7Kd9a": {
			Created: joinCreated, PID: 4242, Mark: agents.Asking, Since: joinCreated.Add(time.Minute), Program: thisProcess(t),
		}})
		picker.awaitFrame(t, "ASKING  1")

		saveIndex(t, dir, sessionindex.Entry{Name: "api-x7Kd9a", Label: "renamed elsewhere", CreatedAt: joinCreated, PID: 4242})
		picker.awaitFrame(t, "renamed elsewhere")
		return picker.model, nil
	})

	if _, _, err := runRootCmd(t, "open"); err != nil {
		t.Fatalf("open: %v", err)
	}
	closed := make(chan struct{})
	go func() { picker.running.Wait(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Error("the closed picker still looks at its sessions")
	}
}
