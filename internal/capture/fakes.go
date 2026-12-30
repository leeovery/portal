// Package capture provides the in-memory fakes and deterministic fixtures the
// offline visual-capture harness (cmd/capturetool) renders. Every backend seam
// the TUI model depends on is canned, and nothing here discovers config, so a
// capture never reaches a zmx session, spawns a daemon or reads the real
// ~/.config/portal.
//
// The shipped portal binary must not import this package.
package capture

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/tui"
)

// Blocks forever once the seeded events drain — BootstrapCompleteMsg never
// arrives, so the capture stays parked on the loading page.
func loadingProgressReceiver(events []tui.BootstrapProgressMsg) tea.Cmd {
	ch := make(chan tui.BootstrapProgressMsg, len(events))
	for _, e := range events {
		ch <- e
	}
	return func() tea.Msg {
		return <-ch
	}
}

// Blocks forever after the fatal, so the error frame never transitions to the
// picker.
func loadingFatalReceiver(events []tui.BootstrapProgressMsg, fatal tui.BootstrapFatalMsg) tea.Cmd {
	ch := make(chan tea.Msg, len(events)+1)
	for _, e := range events {
		ch <- e
	}
	ch <- fatal
	return func() tea.Msg {
		return <-ch
	}
}

type fakeLister struct {
	// mu guards the sessions, which a snooze under way changes as they are listed.
	mu       sync.Mutex
	sessions []tui.Session
}

// notRunning are the sessions asleep or killed, which have no History.
func (f *fakeLister) notRunning() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var names []string
	for _, s := range f.sessions {
		if s.Asleep || !s.Killed.IsZero() {
			names = append(names, s.Name)
		}
	}
	return names
}

func (f *fakeLister) ListSessions() ([]tui.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	// Copy: a caller mutating the slice must not perturb the fixture across rebuilds.
	return slices.Clone(f.sessions), nil
}

// change makes of the session name what become does.
func (f *fakeLister) change(name string, become func(*tui.Session)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.sessions {
		if f.sessions[i].Name == name {
			become(&f.sessions[i])
		}
	}
}

func (f *fakeLister) remove(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions = slices.DeleteFunc(f.sessions, func(s tui.Session) bool { return s.Name == name })
}

func (f *fakeLister) add(s tui.Session) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions = append(f.sessions, s)
}

// timedLister lists a scenario's sessions as a cold start's listings read them
// either side of its restore: none before restoredAt into the act, every
// one from then on.
type timedLister struct {
	elapsed    func() time.Duration
	restoredAt time.Duration
	from       tui.SessionLister
}

func (l timedLister) ListSessions() ([]tui.Session, error) {
	if l.elapsed() < l.restoredAt {
		return nil, nil
	}
	return l.from.ListSessions()
}

// bootReceiver is a scenario's bootstrap as the loading page receives it, one
// event a call, as the model re-issues the receive after each: a call waits
// until its event's moment, then hands it over. The cues end at the complete,
// after which the model asks no more; a call past them answers nil at once, so
// no receive outlives the scenario, as the fixtures' parked one would.
type bootReceiver struct {
	elapsed func() time.Duration
	mu      sync.Mutex
	cues    []bootCue
}

func (r *bootReceiver) receive() tea.Msg {
	r.mu.Lock()
	if len(r.cues) == 0 {
		r.mu.Unlock()
		return nil
	}
	next := r.cues[0]
	r.cues = r.cues[1:]
	r.mu.Unlock()
	time.Sleep(next.at - r.elapsed())
	return next.msg
}

// fakeSnoozer lists each session it snoozes as asleep from then on.
type fakeSnoozer struct {
	lister *fakeLister
	// ends is what a snooze of each session it names would cut short.
	ends map[string]agents.Work
}

func (f fakeSnoozer) Work(sessions ...tui.Session) []agents.Work {
	work := make([]agents.Work, len(sessions))
	for i, s := range sessions {
		work[i] = f.workOf(s)
	}
	return work
}

func (f fakeSnoozer) workOf(s tui.Session) agents.Work {
	ends, set := f.ends[s.Name]
	switch {
	case set:
		return ends
	case s.NotAnswering:
		return agents.WorkUntold
	case s.Doing.Mark == agents.Unheard:
		return agents.Runs(foreground.Job{Name: s.Doing.Program})
	}
	return agents.NotAtWork
}

func (f fakeSnoozer) Snooze(s tui.Session, _ bool) error {
	f.lister.change(s.Name, func(s *tui.Session) {
		s.Asleep, s.Snoozed, s.Doing = true, true, being(agents.Shell, 0)
		s.Attached = false
	})
	return nil
}

// fakeStopKeeper keeps the sessions' last stop, and that it was answered, no
// longer than the picker it is given to.
type fakeStopKeeper struct {
	// mu guards the stop, which a watched list reads as the user answers it.
	mu   sync.Mutex
	stop tui.Stop
}

func (f *fakeStopKeeper) LastStop() tui.Stop {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stop
}

func (f *fakeStopKeeper) TellStop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stop.Untold = false
}

// fakeKiller lists each session it kills as killed from then on, and none it deletes.
type fakeKiller struct{ lister *fakeLister }

func (f fakeKiller) KillSession(s tui.Session, _ bool) error {
	f.lister.change(s.Name, func(s *tui.Session) {
		s.Killed, s.Asleep, s.Attached, s.Doing = fixtureNow, false, false, agents.Doing{}
	})
	return nil
}

func (f fakeKiller) DeleteKilled(s tui.Session) error {
	f.lister.remove(s.Name)
	return nil
}

// fakeLabeller refuses what the index refuses, on an index of its own that
// nothing reads, and lands every other label nowhere.
type fakeLabeller struct{}

func (fakeLabeller) SetLabel(name, label string) error {
	var idx sessionindex.Index
	return idx.SetLabel(name, label)
}

type fakeCreator struct{}

func (fakeCreator) CreateFromDir(string, []string) (string, error) { return "", nil }

type fakeProjectStore struct {
	projects []project.Project
	groups   []project.Group
	err      error
}

func (f *fakeProjectStore) Load() (project.Catalog, error) {
	if f.err != nil {
		return project.Catalog{}, f.err
	}
	return project.Catalog{Projects: slices.Clone(f.projects), Groups: slices.Clone(f.groups)}, nil
}

// clone is a store of the picker's own, so a group a drawing hides shows in the
// next.
func (f *fakeProjectStore) clone() *fakeProjectStore {
	return &fakeProjectStore{projects: f.projects, groups: slices.Clone(f.groups), err: f.err}
}

// change makes a change to the groups, as the catalog has it.
func (f *fakeProjectStore) change(made func(project.Catalog) project.Catalog) error {
	c := made(project.Catalog{Projects: f.projects, Groups: f.groups})
	f.projects, f.groups = c.Projects, c.Groups
	return nil
}

func (f *fakeProjectStore) HideGroup(group string, hidden bool, _ string) error {
	return f.change(func(c project.Catalog) project.Catalog { return c.GroupHidden(group, hidden) })
}

func (f *fakeProjectStore) ShowEveryGroup(string) error {
	return f.change(project.Catalog.EveryGroupShown)
}

func (f *fakeProjectStore) AddGroup(name, _ string) error {
	return f.change(func(c project.Catalog) project.Catalog { return c.GroupAdded(name) })
}

func (f *fakeProjectStore) RenameGroup(group, to, _ string) (project.GroupChange, error) {
	return project.GroupChange{}, f.change(func(c project.Catalog) project.Catalog { return c.GroupRenamed(group, to) })
}

func (f *fakeProjectStore) DeleteGroup(group, _ string) (project.GroupChange, error) {
	return project.GroupChange{}, f.change(func(c project.Catalog) project.Catalog { return c.GroupDeleted(group) })
}

func (f *fakeProjectStore) ReplaceFolder(was, folder, from, group, _ string) (bool, error) {
	return true, f.change(func(c project.Catalog) project.Catalog {
		return c.FolderReplaced(was, folder, from, group, filepath.Clean)
	})
}

func (f *fakeProjectStore) MoveFolder(folder, from, to, _ string) (bool, error) {
	return true, f.change(func(c project.Catalog) project.Catalog { return c.FolderMoved(folder, from, to, filepath.Clean) })
}

func (f *fakeProjectStore) CleanStale() ([]project.Project, error) { return nil, nil }

func (f *fakeProjectStore) Remove(string, string) error { return nil }

type fakeProjectEditor struct{}

func (fakeProjectEditor) Rename(string, string, string) error { return nil }

func (fakeProjectEditor) SetExistingGroup(string, string, string) (project.GroupChange, error) {
	return project.GroupChange{}, nil
}

func (fakeProjectEditor) SetNewGroup(string, string, string) (project.GroupChange, error) {
	return project.GroupChange{}, nil
}

func (fakeProjectEditor) ClearGroup(string, string) (project.GroupChange, error) {
	return project.GroupChange{}, nil
}

// fakeFolders has every folder there but those gone, and in each folder those
// inside names.
type fakeFolders struct {
	gone   []string
	inside map[string][]string
}

func (f fakeFolders) Look(path string) tui.FolderLook {
	if slices.Contains(f.gone, path) {
		return tui.FolderGone
	}
	return tui.FolderThere
}

func (f fakeFolders) Folders(dir string) []string {
	var folders []string
	for _, name := range f.inside[dir] {
		folders = append(folders, filepath.Join(dir, name))
	}
	return folders
}

type fakeAliasEditor struct {
	aliases map[string]string
}

func (f fakeAliasEditor) Load() (map[string]string, error) {
	out := make(map[string]string, len(f.aliases))
	maps.Copy(out, f.aliases)
	return out, nil
}

func (fakeAliasEditor) SetAndSave(string, string, string) error { return nil }

func (fakeAliasEditor) DeleteNaming(string, string, func(string) bool) (string, error) {
	return "", nil
}

// fakeHistory answers a session's History with its own content where histories
// holds some, and otherwise every session's with the same content, or with
// file's bytes when it names one. Seeded content stays generic terminal output
// — Portal's preview is tool-agnostic, so no fixture references any specific
// tool. An asleep session has none.
type fakeHistory struct {
	content   string
	file      string
	histories map[string]string
	asleep    []string
}

func (h fakeHistory) History(_ context.Context, name string, _ int) ([]byte, error) {
	if slices.Contains(h.asleep, name) {
		return nil, backend.ErrNoSuchSession
	}
	if own, ok := h.histories[name]; ok {
		return []byte(own), nil
	}
	if h.file != "" {
		return os.ReadFile(h.file)
	}
	if h.content != "" {
		return []byte(h.content), nil
	}
	return []byte("$ portal open\n(canned preview history)\n"), nil
}

// fakeTranscripts answers a session's saved transcript where transcripts
// holds one; any other session has none.
type fakeTranscripts struct {
	transcripts map[string]string
}

func (t fakeTranscripts) Transcript(name string) ([]byte, error) {
	vt, ok := t.transcripts[name]
	if !ok {
		return nil, fmt.Errorf("no saved transcript for %q", name)
	}
	return []byte(vt), nil
}

func (t fakeTranscripts) Stamp(name string) (string, error) {
	vt, err := t.Transcript(name)
	return string(vt), err
}

// zmxHistoryFile is a History answer zmx itself serialised, recorded by the zmx
// package's integration test. It is found beside this source file rather than
// from the working directory, which differs between capturetool's live view
// and the test lanes.
func zmxHistoryFile() string {
	_, self, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(self), "..", "backend", "zmx", "testdata", "history.vt")
}
