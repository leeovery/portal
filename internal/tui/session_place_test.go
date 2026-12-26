package tui

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// placedBy is a picker by group whose directories key finds, sized.
func placedBy(t *testing.T, key func(string) string) Model {
	t.Helper()
	m := Build(Deps{Lister: fakeLister{}, ProjectStore: stubProjectStore{}, InitialMode: prefs.ModeByGroup, DirKey: key})
	return asModel(t, dropCmd(resizedTo(t, m, 120, 40).Update(ProjectsLoadedMsg{})))
}

// commands runs cmd and all it leads to beside the test, as a program would,
// handing on what they say.
func commands(cmd tea.Cmd, said chan<- tea.Msg) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, each := range msg {
				commands(each, said)
			}
		default:
			said <- msg
		}
	}()
}

// A folder's key is read from the disk, which one on a dead mount holds for
// good. The picker opens all the same, every row saying what can be told, and
// only that one waits.
func TestAFolderThatNeverAnswersHoldsUpNothing(t *testing.T) {
	const dead, linked = "/Volumes/share/archive", "/code/link/tool"
	never := make(chan struct{})
	t.Cleanup(func() { close(never) })
	key := func(dir string) string {
		switch dir {
		case dead:
			<-never
		case linked:
			return "/real/tool"
		}
		return dir
	}

	said := make(chan tea.Msg, 16)
	opened := make(chan *Model, 1)
	go func() {
		m := placedBy(t, key)
		next, cmd := m.Update(SessionsMsg{Sessions: []Session{
			in(dead, doing("old", agents.Working, time.Minute)),
			in(linked, doing("new", agents.Working, 2*time.Minute)),
		}})
		commands(cmd, said)
		next, cmd = next.Update(ProjectsLoadedMsg{
			Projects: []project.Project{{Path: "/real/tool", Name: "kiln"}},
			Groups:   []project.Group{{Name: "acme", Folders: []string{"/real"}}},
		})
		commands(cmd, said)
		placed := next.(Model)
		opened <- &placed
	}()
	var m Model
	select {
	case placed := <-opened:
		m = *placed
	case <-time.After(5 * time.Second):
		t.Fatal("the picker is held up by the folder that never answers")
	}

	for name, folder := range map[string]string{"old": "archive", "new": "tool"} {
		if row := rowWith(t, m, name); !containsWord(row, folder) {
			t.Errorf("until its place is known the row is %q, want its folder's name, %s", row, folder)
		}
	}
	deadline := time.After(5 * time.Second)
	for !containsWord(rowWith(t, m, "new"), "kiln") {
		select {
		case msg := <-said:
			next, cmd := m.Update(msg)
			commands(cmd, said)
			m = next.(Model)
		case <-deadline:
			t.Fatalf("the row of the folder that answers never came to say its project:\n%s", listText(m))
		}
	}
	if got, want := itemsOf(m.sessionList.Items()), "[acme] new [] old"; got != want {
		t.Errorf("the list holds %q, want %q", got, want)
	}
}

// One that answers late is placed as it does, and each is asked for once.
func TestAFolderIsAskedForOnce(t *testing.T) {
	asked := make(chan string, 16)
	m := placedBy(t, func(dir string) string { asked <- dir; return dir })
	sessions := []Session{in(acmeAPI, doing("one", agents.Working, 0)), in(acmeAPI, doing("two", agents.Working, 0))}
	for range 3 {
		next, cmd := m.Update(SessionsMsg{Sessions: sessions})
		said := make(chan tea.Msg, 16)
		commands(cmd, said)
		m = next.(Model)
		select {
		case msg := <-said:
			m = listedAs(t, m, msg)
		case <-time.After(100 * time.Millisecond):
		}
	}
	if len(asked) != 1 {
		t.Errorf("the disk was asked %d times for one folder, want once", len(asked))
	}
}

// gitRunner answers git for the folder it is run in.
type gitRunner func(dir string) (string, error)

func (r gitRunner) Run(_ string, args ...string) (string, error) { return r(args[1]) }

// One session with no folder recorded, its cwd on a dead mount, keeps no other
// waiting for its place, and git is asked of each cwd once.
func TestACwdThatNeverAnswersHoldsUpNoOther(t *testing.T) {
	root := t.TempDir()
	dead, well := filepath.Join(root, "archive"), filepath.Join(root, "kiln")
	for _, dir := range []string{dead, well} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	never := make(chan struct{})
	t.Cleanup(func() { close(never) })
	asked := make(chan string, 64)
	m := placedBy(t, func(dir string) string { return dir })
	m.dirRunner = gitRunner(func(dir string) (string, error) {
		asked <- dir
		if dir == dead {
			<-never
		}
		return "", errors.New("no repository")
	})
	sessions := []Session{
		{Name: "old", Cwd: dead, Doing: agents.Doing{Mark: agents.Working}},
		{Name: "new", Cwd: well, Doing: agents.Doing{Mark: agents.Working}},
	}

	said := make(chan tea.Msg, 64)
	update := func(msg tea.Msg) {
		next, cmd := m.Update(msg)
		commands(cmd, said)
		m = next.(Model)
	}
	for range 3 {
		update(SessionsMsg{Sessions: sessions})
	}
	deadline := time.After(5 * time.Second)
	for !containsWord(rowWith(t, m, "new"), "kiln") {
		select {
		case msg := <-said:
			update(msg)
		case <-deadline:
			t.Fatalf("the folder that answers waited for the one that doesn't:\n%s", listText(m))
		}
	}
	update(SessionsMsg{Sessions: sessions})
	time.Sleep(50 * time.Millisecond)
	if len(asked) != 2 {
		t.Errorf("git was asked %d times of 2 folders, want once each", len(asked))
	}
}
