package tui_test

import (
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/tui"
)

var twoProjects = []project.Project{
	{Name: "alpha", Path: "/tmp/alpha"},
	{Name: "beta", Path: "/tmp/beta"},
}

var (
	pressEnter = tea.KeyPressMsg{Code: tea.KeyEnter}
	pressDown  = tea.KeyPressMsg{Code: tea.KeyDown}
	pressEsc   = tea.KeyPressMsg{Code: tea.KeyEscape}
)

// commandDeps is what `x -e <command>` builds: a command to run, and on a cold
// start a receiver for the bootstrap behind the picker.
func commandDeps(creator tui.SessionCreator, receiver tea.Cmd) tui.Deps {
	return tui.Deps{
		Lister:           &mockSessionLister{sessions: []tui.Session{}},
		Creator:          creator,
		CWD:              "/tmp/cwd",
		Command:          []string{"npm", "run", "dev"},
		ProgressReceiver: receiver,
	}
}

func bootstrapping() tea.Msg { return tui.BootstrapProgressMsg{Index: 1} }

// opened is the picker deps builds, sized, with two projects.
func opened(t *testing.T, deps tui.Deps) tea.Model {
	t.Helper()
	now := time.Now()
	return openedAt(t, &now, deps)
}

// openedAt is opened by the clock now.
func openedAt(t *testing.T, now *time.Time, deps tui.Deps) tea.Model {
	t.Helper()
	m := tui.Build(deps)
	tui.WithClock(func() time.Time { return *now })(&m)
	model, _ := update(m, tea.WindowSizeMsg{Width: 100, Height: 30}, tui.ProjectsLoadedMsg{Projects: twoProjects})
	// A key as the projects land may have been meant for what was there before.
	*now = now.Add(time.Second)
	if !model.(tui.Model).StartingSession() {
		t.Fatal("a command didn't open the new-session card")
	}
	return model
}

func update(model tea.Model, msgs ...tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, msg := range msgs {
		model, cmd = model.Update(msg)
	}
	return model, cmd
}

// runCmd executes cmd and returns its message, or nil for a nil cmd.
func runCmd(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	return cmd()
}

// initMessages runs every command Init batched and returns what they produced,
// skipping the ones that do not answer promptly (the appearance-gate timeout).
func initMessages(t *testing.T, m tui.Model) []tea.Msg {
	t.Helper()
	batch, ok := runCmd(m.Init()).(tea.BatchMsg)
	if !ok {
		t.Fatal("Init() returned no batch")
	}
	var msgs []tea.Msg
	for _, c := range batch {
		if c == nil {
			continue
		}
		done := make(chan tea.Msg, 1)
		go func() { done <- c() }()
		select {
		case got := <-done:
			msgs = append(msgs, got)
		case <-time.After(100 * time.Millisecond):
		}
	}
	return msgs
}

// Every session the card starts runs the command, by whichever way it is reached.
func TestACommandRunsInTheSessionTheCardStarts(t *testing.T) {
	for name, tt := range map[string]struct {
		filter string
		keys   []tea.Msg
		want   string
	}{
		"in the folder Portal is run from": {want: "/tmp/cwd"},
		"in a project":                     {keys: []tea.Msg{pressDown}, want: "/tmp/alpha"},
		"in what was typed for it":         {filter: "bet", want: "/tmp/beta"},
	} {
		t.Run(name, func(t *testing.T) {
			creator := &mockSessionCreator{sessionName: "made"}
			deps := commandDeps(creator, nil)
			deps.InitialFilter = tt.filter
			model := opened(t, deps)
			for _, msg := range tt.keys {
				model, _ = model.Update(msg)
			}
			model, cmd := model.Update(pressEnter)
			model, cmd = model.Update(runCmd(cmd))
			if creator.createdDir != tt.want || strings.Join(creator.createdCommand, " ") != "npm run dev" {
				t.Errorf("started %q in %q, want npm run dev in %q", creator.createdCommand, creator.createdDir, tt.want)
			}
			if _, quit := runCmd(cmd).(tea.QuitMsg); !quit || model.(tui.Model).Selected() != "made" {
				t.Errorf("selected %q, quit %v; want the session attached", model.(tui.Model).Selected(), quit)
			}
		})
	}
}

func TestTheCardSaysWhatItRuns(t *testing.T) {
	if view := visible(opened(t, commandDeps(&mockSessionCreator{}, nil))); !strings.Contains(view, "Start a new session to run npm run dev") {
		t.Errorf("the card doesn't name the command:\n%s", view)
	}
}

// The card is up from the first frame, with the bootstrap still running behind it.
// What it is asked to start waits for that to end.
func TestTheCardOverABootstrap(t *testing.T) {
	cold := func(t *testing.T, creator *mockSessionCreator) tea.Model {
		return opened(t, commandDeps(creator, bootstrapping))
	}

	t.Run("the bootstrap's events reach it", func(t *testing.T) {
		for _, msg := range initMessages(t, tui.Build(commandDeps(&mockSessionCreator{}, func() tea.Msg { return tui.BootstrapProgressMsg{Index: 3} }))) {
			if progress, ok := msg.(tui.BootstrapProgressMsg); ok && progress.Index == 3 {
				return
			}
		}
		t.Error("Init() did not issue the progress receiver")
	})

	t.Run("a session asked for starts as the bootstrap ends", func(t *testing.T) {
		creator := &mockSessionCreator{sessionName: "made"}
		model, cmd := update(cold(t, creator), pressDown, pressEnter)
		if msg := runCmd(cmd); msg != nil || creator.createdDir != "" {
			t.Fatalf("Enter produced %T, with a session made in %q; want it to wait", msg, creator.createdDir)
		}
		if !strings.Contains(visible(model), "Finishing startup") {
			t.Errorf("the card doesn't say it waits:\n%s", visible(model))
		}
		// The first asked for stands: the card has said it will start.
		model, cmd = update(model, pressDown, pressEnter)
		if msg := runCmd(cmd); msg != nil {
			t.Errorf("a second Enter produced %T, want nothing", msg)
		}

		warnings := []tui.BootstrapWarning{{Lines: []string{"Portal's session saver is not running."}}}
		model, cmd = update(model, tui.BootstrapCompleteMsg{Warnings: warnings})
		if _, made := runCmd(cmd).(tui.SessionCreatedMsg); !made || creator.createdDir != "/tmp/alpha" {
			t.Errorf("made %v in %q, want the session asked for", made, creator.createdDir)
		}
		if got := model.(tui.Model).WarningsOwedAtTeardown(); len(got) != 1 {
			t.Errorf("the teardown owes %v, want the bootstrap's warning", got)
		}
	})

	t.Run("esc leaves Portal, and gives up what was asked for", func(t *testing.T) {
		creator := &mockSessionCreator{sessionName: "made"}
		model, cmd := update(cold(t, creator), pressEnter, pressEsc)
		if _, quit := runCmd(cmd).(tea.QuitMsg); !quit {
			t.Fatalf("esc didn't quit:\n%s", visible(model))
		}
		_, _ = update(model, tui.LoadingMinElapsedMsg{}, tui.BootstrapCompleteMsg{})
		if creator.createdDir != "" {
			t.Errorf("a session was made in %q after all", creator.createdDir)
		}
	})

	t.Run("the list comes up behind it", func(t *testing.T) {
		model, _ := update(cold(t, &mockSessionCreator{}), tui.LoadingMinElapsedMsg{}, tui.BootstrapCompleteMsg{})
		if got := model.(tui.Model); !got.StartingSession() || got.ActivePage() != tui.PageSessions {
			t.Errorf("card open %v over page %d, want it over the list", got.StartingSession(), got.ActivePage())
		}
	})

	t.Run("a fatal takes its place, and starts nothing", func(t *testing.T) {
		creator := &mockSessionCreator{sessionName: "made"}
		fatal := errors.New("lower the restoring flag: permission denied")
		model, _ := update(cold(t, creator), pressEnter, tui.BootstrapFatalMsg{FailedStep: 5, Message: "bootstrap failed", Err: fatal})
		if got := model.(tui.Model); got.StartingSession() || !errors.Is(got.FatalError(), fatal) || !strings.Contains(visible(model), "bootstrap failed") {
			t.Errorf("card open %v, fatal %v:\n%s", got.StartingSession(), got.FatalError(), visible(model))
		}
		model, _ = update(model, pressEnter, tui.BootstrapCompleteMsg{})
		if creator.createdDir != "" || model.(tui.Model).Selected() != "" {
			t.Errorf("a session was made in %q against a bootstrap that failed", creator.createdDir)
		}
		if _, cmd := model.Update(tea.KeyPressMsg{Code: 'q', Text: "q"}); runCmd(cmd) == nil {
			t.Error("q on the error frame doesn't quit")
		}
	})
}

// A command can be run with no list to go back to, so a listing that failed ends
// the picker only once the card is closed.
func TestAListThatCouldntBeReadLeavesTheCardUp(t *testing.T) {
	unread := tui.SessionsMsg{Err: errors.New("no zmx")}
	t.Run("a session can still be started", func(t *testing.T) {
		creator := &mockSessionCreator{sessionName: "made"}
		model, cmd := update(opened(t, commandDeps(creator, nil)), unread)
		if msg := runCmd(cmd); msg != nil {
			t.Fatalf("the failed listing produced %T, want nothing", msg)
		}
		model, cmd = update(model, pressEnter)
		model, _ = model.Update(runCmd(cmd))
		if got := model.(tui.Model); got.Selected() != "made" || got.ListError() != nil {
			t.Errorf("selected %q with the listing's error %v, want the session and no error", got.Selected(), got.ListError())
		}
	})
	t.Run("esc ends the picker with why", func(t *testing.T) {
		model, cmd := update(opened(t, commandDeps(&mockSessionCreator{}, nil)), unread, pressEsc)
		if _, quit := runCmd(cmd).(tea.QuitMsg); !quit || model.(tui.Model).ListError() == nil {
			t.Errorf("quit %v with %v, want the listing's error", quit, model.(tui.Model).ListError())
		}
	})
}

// Esc on the card a command opens leaves Portal, once it has cleared what was typed, and
// the card says each.
func TestEscOnTheCardACommandOpensLeavesPortal(t *testing.T) {
	for _, text := range []string{"", "bet"} {
		creator := &mockSessionCreator{sessionName: "made"}
		deps := commandDeps(creator, nil)
		deps.InitialFilter = text
		model, _ := update(opened(t, deps), tui.SessionsMsg{Sessions: []tui.Session{{Name: "there"}}})
		if text != "" {
			if !strings.Contains(visible(model), "esc clear") {
				t.Errorf("with %q typed, the card doesn't say what esc does:\n%s", text, visible(model))
			}
			var cmd tea.Cmd
			model, cmd = update(model, pressEsc)
			if _, quit := runCmd(cmd).(tea.QuitMsg); quit || !model.(tui.Model).StartingSession() || !strings.Contains(visible(model), "/tmp/alpha") {
				t.Errorf("with %q typed, esc quit %v, and left\n%s", text, quit, visible(model))
			}
		}
		if !strings.Contains(visible(model), "esc cancel") {
			t.Errorf("with nothing typed, the card doesn't say what esc does:\n%s", visible(model))
		}
		model, cmd := update(model, pressEsc)
		if _, quit := runCmd(cmd).(tea.QuitMsg); !quit {
			t.Errorf("with nothing typed, esc didn't quit:\n%s", visible(model))
		}
		model, _ = update(model, pressEnter)
		if failed, _ := model.(tui.Model).SeeThrough(io.Discard); creator.createdDir != "" || model.(tui.Model).Selected() != "" || len(failed) != 0 {
			t.Errorf("it left with %q selected, a session made in %q and %v to tell", model.(tui.Model).Selected(), creator.createdDir, failed)
		}
	}
}

// slowCreator makes a session once it is let.
type slowCreator struct {
	begun, let chan struct{}
	made       atomic.Bool
	err        error
}

func (c *slowCreator) CreateFromDir(string, []string) (string, error) {
	close(c.begun)
	<-c.let
	c.made.Store(true)
	return "made", c.err
}

// A session already starting as the card is left is seen through, as at any quit: made,
// and not attached, or its failure told.
func TestLeavingTheCardACommandOpensWaitsForASessionStarting(t *testing.T) {
	refused := errors.New("no zmx")
	for name, err := range map[string]error{"one made": nil, "one that couldn't be": refused} {
		t.Run(name, func(t *testing.T) {
			creator := &slowCreator{begun: make(chan struct{}), let: make(chan struct{}), err: err}
			model, _ := update(opened(t, commandDeps(creator, nil)), pressEnter)
			<-creator.begun
			model, cmd := update(model, pressEsc)
			if _, quit := runCmd(cmd).(tea.QuitMsg); !quit {
				t.Fatalf("esc didn't quit:\n%s", visible(model))
			}

			seen := make(chan []error)
			go func() {
				failed, _ := model.(tui.Model).SeeThrough(io.Discard)
				seen <- failed
			}()
			select {
			case <-seen:
				t.Fatal("Portal left before the session was made")
			case <-time.After(20 * time.Millisecond):
			}
			close(creator.let)
			failed := <-seen
			if !creator.made.Load() || model.(tui.Model).Selected() != "" {
				t.Errorf("made %v, selected %q; want it made and not attached", creator.made.Load(), model.(tui.Model).Selected())
			}
			if told := errors.Join(failed...); (told != nil) != (err != nil) || err != nil && !strings.Contains(told.Error(), err.Error()) {
				t.Errorf("it told of %v, want %v", told, err)
			}
		})
	}
}

// A project's card is over it, so esc there only goes back.
func TestEscOnACardOverTheOneACommandOpensGoesBackToIt(t *testing.T) {
	deps := commandDeps(&mockSessionCreator{}, nil)
	deps.ProjectEditor, deps.AliasEditor = &mockProjectEditor{}, &mockAliasEditor{}
	model, _ := update(opened(t, deps), pressDown, tea.KeyPressMsg{Code: tea.KeyTab})
	if !strings.Contains(visible(model), "Edit project alpha") {
		t.Fatalf("tab opened no project's card:\n%s", visible(model))
	}
	model, cmd := update(model, pressEsc)
	if runCmd(cmd) != nil || !model.(tui.Model).StartingSession() {
		t.Errorf("esc went past the card a command opened:\n%s", visible(model))
	}
}
