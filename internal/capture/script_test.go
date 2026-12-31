package capture

import (
	"fmt"
	"image/color"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/tui"
)

// saysSo is a screen that names its beat, how long it has shown, and what is typed.
func saysSo(name string) func(time.Duration, string) string {
	return func(at time.Duration, typed string) string { return fmt.Sprintf("%s %s %q", name, at, typed) }
}

// A script goes on by its clock, and by a key where one is awaited, from which all that
// follows is counted, however late it comes.
func TestAScriptGoesOnByTimeAndByTheKeysItAwaits(t *testing.T) {
	var now time.Duration
	s := scriptsOf(map[string][]beat{"a": {
		{screen: saysSo("reads")},
		{after: 2 * time.Second, mark: agents.Asking, screen: saysSo("asks")},
		{on: "enter", mark: agents.Working, screen: saysSo("edits")},
		{after: time.Second, mark: agents.Working, screen: saysSo("tests")},
		{after: 3 * time.Second, mark: agents.Waiting, screen: saysSo("done")},
	}}, func() time.Duration { return now })["a"]
	for _, step := range []struct {
		at     time.Duration
		key    tea.KeyPressMsg
		screen string
		mark   agents.Mark
		its    bool
	}{
		{at: 1999 * time.Millisecond, screen: `reads 1.999s ""`},
		{at: 2 * time.Second, screen: `asks 0s ""`, mark: agents.Asking, its: true},
		{at: 60 * time.Second, screen: `asks 58s ""`, mark: agents.Asking, its: true},
		{at: 60 * time.Second, key: keyRune('1'), screen: `asks 58s "1"`, mark: agents.Asking, its: true},
		{at: 61 * time.Second, key: keyEnter(), screen: `edits 0s ""`, mark: agents.Working, its: true},
		{at: 62 * time.Second, screen: `tests 0s ""`, mark: agents.Working, its: true},
		{at: 64 * time.Second, key: keyEnter(), screen: `tests 2s ""`, mark: agents.Working, its: true},
		{at: 70 * time.Second, screen: `done 5s ""`, mark: agents.Waiting, its: true},
	} {
		now = step.at
		if step.key != (tea.KeyPressMsg{}) {
			s.hears(step.key.String(), step.key.Text)
		}
		mark, its := s.mark()
		if screen := s.screen(); screen != step.screen || mark != step.mark || its != step.its {
			t.Errorf("%s in, after %q, it shows %s, %s (%t), want %s, %s (%t)", step.at, step.key, screen, mark, its, step.screen, step.mark, step.its)
		}
	}
}

// A session does what its world has it doing till its script changes that, and one
// asleep has no agent to do anything.
func TestWhatAScriptedSessionIsDoingIsItsWorldsTillTheScriptChangesIt(t *testing.T) {
	var now time.Duration
	st := act{beats: map[string][]beat{
		"a": {{screen: saysSo("")}, {after: time.Second, mark: agents.Asking, screen: saysSo("")}},
		"z": {{screen: saysSo("")}, {after: time.Second, mark: agents.Asking, screen: saysSo("")}},
	}}.stagedOn([]tui.Session{
		{Name: "a", Doing: being(agents.Working, time.Hour)},
		{Name: "b", Doing: being(agents.Waiting, time.Hour)},
		{Name: "z", Doing: being(agents.Shell, time.Hour), Asleep: true},
	}, func() time.Duration { return now })
	doing := func() (marks []agents.Doing) {
		sessions, err := st.ListSessions()
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range sessions {
			marks = append(marks, s.Doing)
		}
		return marks
	}
	before := []agents.Doing{being(agents.Working, time.Hour), being(agents.Waiting, time.Hour), being(agents.Shell, time.Hour)}
	after := []agents.Doing{being(agents.Asking, 0), before[1], before[2]}
	if got := doing(); fmt.Sprint(got) != fmt.Sprint(before) {
		t.Errorf("at first they do %v, want what their world has them doing, %v", got, before)
	}
	now = time.Second
	if got := doing(); fmt.Sprint(got) != fmt.Sprint(after) {
		t.Errorf("a second in they do %v, want only the one running with a script to have changed, %v", got, after)
	}
}

// scripted is a scenario of two sessions, "alpha" with a script, and a restart at 10.
func scripted(t *testing.T) Scenario {
	t.Helper()
	world := func() *Fixture {
		fx := tourWorld()
		fx.initialCursor = "alpha"
		fx.Lister = &fakeLister{sessions: []tui.Session{
			{Name: "alpha", Dir: designedDir("quill"), Doing: being(agents.Working, time.Hour), Attached: true},
			{Name: "beta", Dir: designedDir("quill"), Doing: being(agents.Waiting, time.Hour)},
		}}
		return fx
	}
	return Scenario{
		Name: "scripted", Size: harnessSize, theme: framesTheme(t),
		act: act{world: world, beats: map[string][]beat{"alpha": {
			{screen: saysSo("reads")},
			{after: 2 * time.Second, mark: agents.Asking, screen: saysSo("asks"), prose: true},
			{on: "enter", mark: agents.Working, screen: saysSo("edits")},
		}}},
		restart: &restart{at: 10 * time.Second, greeting: "Hello again", then: act{
			world: func() *Fixture {
				fx := world()
				fx.Lister.change("alpha", func(s *tui.Session) { s.Asleep = true })
				return fx
			},
			boot: []bootCue{checks(0.2), completes(1)}, restoredAt: time.Second,
			histories: map[string]string{"alpha": "what was saved"},
			beats: map[string][]beat{"alpha": {
				{screen: saysSo("asleep")},
				{on: wakes, mark: agents.Shell, screen: saysSo("replays")},
				{after: time.Second, mark: agents.Waiting, screen: saysSo("resumes")},
			}},
		}},
	}
}

// An open list and its preview follow a scripted session as it goes on, opened or not,
// and the highlight goes with it.
func TestTheListAndThePreviewFollowAScript(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := playScenario(t, scripted(t), harnessSize)
		p.press(offset(1), keySpace)
		if screen := p.screen(); !strings.Contains(screen, "WORKING  1") || !strings.Contains(screen, "reads 1s") {
			t.Fatalf("previewed, the screen is\n%s\nwant it working, its script's screen beside it", screen)
		}
		p.until(offset(2) + 2*lookEvery)
		screen := p.highlighted()
		if !strings.Contains(screen, "ASKING  1") || !strings.Contains(screen, `asks`) || !strings.Contains(screen, "▌ ? alpha") {
			t.Fatalf("as it asks, the screen is\n%s\nwant it asking, highlighted, its preview with it", screen)
		}
		p.press(offset(4), keyEnter())
		p.press(offset(5), keyEnter())
		p.press(offset(6), tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt})
		screen = p.screen()
		if !strings.Contains(screen, "WORKING  1") || !strings.Contains(screen, "◉ preview alpha") || !strings.Contains(screen, "edits 1s") {
			t.Errorf("answered and left, the screen is\n%s\nwant it at work, its preview open as it was left", screen)
		}
		if strings.Contains(screen, "●") {
			t.Errorf("opened here and left, the screen is\n%s\nwant it on no terminal now", screen)
		}
	})
}

// An opened session's screen is drawn as its time passes, with nothing pressed.
func TestAnOpenedScriptIsDrawnAsItGoesOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := playScenario(t, scripted(t), harnessSize)
		p.press(offset(1), keyEnter())
		for i, says := range []string{"asks 1s", "asks 2s"} {
			p.until(offset(3) + time.Duration(i)*time.Second)
			if screen := p.screen(); !strings.HasPrefix(screen, says) {
				t.Errorf("left alone, the screen drawn is\n%s\nwant %q", screen, says)
			}
		}
		turn := turnMsg{&openedSession{}}
		if _, cmd := p.scenarioModel().inSession(turn); cmd != nil {
			t.Error("a turn of a session opened before brings another")
		}
	})
}

// The picker's watch of its list ends as a session is opened over it, however long that
// is left open.
func TestThePickersWatchEndsAsASessionIsOpened(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := scripted(t)
		s.beats["beta"] = []beat{{screen: saysSo("beta")}}
		p := playScenario(t, s, harnessSize)
		var looks atomic.Int32
		beta := p.scenarioModel().stage.scripts["beta"]
		beta.elapsed = func() time.Duration {
			looks.Add(1)
			return 0
		}
		p.until(offset(3))
		if looks.Load() == 0 {
			t.Fatal("the open list looks at no session")
		}
		p.press(offset(3), keyEnter())
		opened := looks.Load()
		if p.until(offset(6)); looks.Load() != opened {
			t.Errorf("with a session opened, the list behind it looked %d times", looks.Load()-opened)
		}
	})
}

// The black gives way to the new terminal by itself, and takes no key before it does.
func TestTheNewTerminalComesByItselfAndTakesNoKeyBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := playScenario(t, scripted(t), harnessSize)
		p.press(offset(10.2), keyRune('x'), keyEnter())
		if screen := p.screen(); strings.TrimSpace(screen) != "" {
			t.Errorf("a key pressed in the black, the screen is\n%s\nwant nothing still", screen)
		}
		p.until(offset(10) + blackFor)
		if screen := p.screen(); !strings.HasPrefix(screen, "Hello again") || strings.Contains(screen, "$ x") {
			t.Errorf("with nothing pressed since, the screen drawn is\n%s\nwant the new terminal, nothing typed in it", screen)
		}
	})
}

// A sentence typed shows no keycap, but the key that sends it does.
func TestASentenceTypedShowsNoKeycaps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := playScenario(t, scripted(t), harnessSize)
		p.press(offset(1), keyEnter())
		p.press(offset(4), keysTyping("so be it")...)
		if row := gutterRow(p); !strings.HasPrefix(row, `asks 2s "so be it"`) || strings.TrimSpace(row) != `asks 2s "so be it"` {
			t.Errorf("a sentence typed, the first row reads %q, want it at the prompt, and no keycap", row)
		}
		p.press(offset(4.5), keyEnter())
		if row := gutterRow(p); !strings.HasSuffix(row, " ⏎   ") {
			t.Errorf("sent, the first row reads %q, want Enter's keycap", row)
		}
	})
}

// A restart takes everything off the screen, whatever was on it: black, then a new
// terminal, where Portal is run for the act after, its bootstrap from then.
func TestARestartBeginsTheNextActInANewTerminal(t *testing.T) {
	for name, before := range map[string][]tea.KeyPressMsg{"from the list": {keySpace}, "from a session": {keySpace, keyEnter()}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := playScenario(t, scripted(t), harnessSize)
				p.press(offset(9.5), before...)
				p.until(offset(10))
				if screen := p.screen(); strings.TrimSpace(screen) != "" || !sameColour(p.drawn.BackgroundColor, color.Black) {
					t.Fatalf("as it restarts, the screen is\n%s\non %v, want nothing, on black", screen, p.drawn.BackgroundColor)
				}
				p.press(offset(10)+blackFor, keyRune('x'))
				if screen := p.screen(); !strings.HasPrefix(screen, "Hello again") || !strings.Contains(screen, "\n~ $ x") || canvasSlug(t, p.drawn) != FramesThemeSlug {
					t.Fatalf("in the new terminal, the screen is\n%s\nwant its greeting, and x at its prompt", screen)
				}
				p.press(offset(12), keyEnter())
				if screen := p.screen(); !strings.Contains(screen, "Checking zmx") {
					t.Fatalf("Portal run, the screen is\n%s\nwant its loading page", screen)
				}
				p.until(offset(15))
				if screen := p.screen(); !strings.Contains(screen, "1 running · 1 asleep") || !strings.Contains(screen, "◉ preview alpha") || !strings.Contains(screen, "what was saved") {
					t.Fatalf("restored, the screen is\n%s\nwant the next act's sessions, and the preview left open", screen)
				}
				p.press(offset(16), keyEnter())
				if screen := p.screen(); !strings.HasPrefix(screen, "replays") {
					t.Errorf("opened, the screen is\n%s\nwant what was saved", screen)
				}
				p.until(offset(17.5))
				if screen := p.screen(); !strings.HasPrefix(screen, "resumes 500ms") {
					t.Errorf("a second after it was opened, the screen is\n%s\nwant its resume command's", screen)
				}
			})
		})
	}
}

// Ctrl+C ends the play in the terminal opened after a restart too.
func TestCtrlCEndsThePlayInTheNewTerminal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := playScenario(t, scripted(t), harnessSize)
		p.press(offset(11), tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		if !p.quit {
			t.Error("Ctrl+C in the new terminal doesn't end the play")
		}
	})
}

// A terminal shows the foot of a screen taller than it, and cuts what is wider.
func TestATerminalShowsTheFootOfAScreenAndCutsWhatIsWider(t *testing.T) {
	got := terminalView("one\ntwo\nthree\nfour", tea.WindowSizeMsg{Width: 4, Height: 2}).Content
	if want := "thre\nfour"; got != want {
		t.Errorf("a terminal of 4 by 2 shows %q, want %q", got, want)
	}
}
