package tui

import (
	"io"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/harnesstest"
)

const (
	ownBackground = "#102030"
	ownReply      = "\x1b]11;rgb:1010/2020/3030\a"
	onceGone      = "the shell"
	turnedReply   = "\x1b]11;rgb:fafa/fbfb/fcfc\a"
)

// answering is a terminal that answers each query of answers at once, and no other.
type answering struct {
	answers map[string]string
	// heard is each background a picker on it has been told of.
	heard chan struct{}
	tty   *os.File
	user  *os.File
	mu    sync.Mutex
	out   strings.Builder
}

func answeringTerminal(t *testing.T, answers map[string]string) *answering {
	t.Helper()
	user, tty := openTerminal(t)
	a := &answering{answers: maps.Clone(answers), heard: make(chan struct{}, 10), tty: tty, user: user}
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		var unread string
		buf := make([]byte, 64<<10)
		for {
			n, err := user.Read(buf)
			if err != nil {
				return
			}
			a.mu.Lock()
			a.out.Write(buf[:n])
			a.mu.Unlock()
			unread += string(buf[:n])
			for at := terminalTraffic.FindStringIndex(unread); at != nil; at = terminalTraffic.FindStringIndex(unread) {
				a.mu.Lock()
				answer := a.answers[unread[at[0]:at[1]]]
				a.mu.Unlock()
				_, _ = io.WriteString(user, answer)
				unread = unread[at[1]:]
			}
		}
	}()
	t.Cleanup(func() {
		_ = user.Close()
		_ = tty.Close()
		<-closed
	})
	return a
}

func (a *answering) written() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.out.String()
}

// turns has it answer query with answer from now, and say so as it does.
func (a *answering) turns(query, answer string) {
	a.mu.Lock()
	if a.answers == nil {
		a.answers = map[string]string{}
	}
	a.answers[query] = answer
	a.mu.Unlock()
	_, _ = io.WriteString(a.user, ansi.LightDarkReport(false))
}

func (a *answering) await(t *testing.T, text string) {
	t.Helper()
	if !harnesstest.PollUntil(t, 10*time.Second, time.Millisecond, func() bool { return strings.Contains(a.written(), text) }) {
		t.Fatalf("the terminal was never written %q, only %q", text, a.written())
	}
}

// terminalOwed is what is written that outlasts a picker unless it is taken back.
var terminalOwed = regexp.MustCompile(`\x1b\[\?2031[hl]|\x1b\]11;#[0-9a-fA-F]{6}(?:\x07|\x1b\\)|\x1b\]111(?:\x07|\x1b\\)|\x1b\[\?1049l|` + onceGone)

// breakable is a picker that can be told to panic, as its update or a command may.
type breakable struct{ tea.Model }

type breaks struct{ inCommand bool }

func (b breakable) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if how, ok := msg.(breaks); ok {
		if !how.inCommand {
			panic("the update breaks")
		}
		return b, func() tea.Msg { panic("a command breaks") }
	}
	next, cmd := b.Model.Update(msg)
	return breakable{next}, cmd
}

// Whatever ends a picker, its terminal is told to stop telling of its turns before
// anything else has it, and its background is its own again.
func TestEveryWayOutGivesTheTerminalBack(t *testing.T) {
	canvas := ansi.SetBackgroundColor(strings.ToLower(testDarkThemeCanvas))
	setBack := ansi.SetBackgroundColor(ownBackground)
	tells := map[string]string{
		ansi.RequestBackgroundColor: ownReply,
		ansi.RequestLightDarkReport: ansi.LightDarkReport(true),
	}
	const left, reset = ansi.ResetModeAltScreenSaveCursor, ansi.ResetBackgroundColor
	const follow, unfollow = ansi.SetModeLightDark, ansi.ResetModeLightDark
	terminals := map[string]struct {
		answers map[string]string
		// back is what follows the picker's own screen going.
		back []string
	}{
		"one that tells of its turns": {tells, []string{left, reset, unfollow, reset, onceGone}},
		"one that doesn't":            {map[string]string{ansi.RequestBackgroundColor: ownReply}, []string{left, reset, unfollow, reset, setBack, onceGone}},
		"one that answers nothing":    {nil, []string{left, reset, unfollow, reset, onceGone}},
	}
	typed := func(keys string) func(*tea.Program, *answering) {
		return func(_ *tea.Program, a *answering) { _, _ = io.WriteString(a.user, keys) }
	}
	sent := func(msgs ...tea.Msg) func(*tea.Program, *answering) {
		return func(p *tea.Program, _ *answering) {
			for _, msg := range msgs {
				p.Send(msg)
			}
		}
	}
	ways := map[string]struct {
		leave func(*tea.Program, *answering)
		// broken is a panic, after which there may be no model to go by.
		broken bool
	}{
		"q":                       {leave: typed("q")},
		"a pick":                  {leave: typed("\r")},
		"ctrl+c":                  {leave: typed("\x03")},
		"a fatal, and then q":     {leave: sent(BootstrapFatalMsg{Message: "zmx is missing"}, keyRune('q'))},
		"its window closing":      {leave: sent(tea.QuitMsg{})},
		"a signal to interrupt":   {leave: sent(tea.InterruptMsg{})},
		"being killed":            {leave: func(p *tea.Program, _ *answering) { p.Kill() }},
		"a panic in its update":   {leave: sent(breaks{}), broken: true},
		"a panic in what it asks": {leave: sent(breaks{inCommand: true}), broken: true},
	}
	for kind, terminal := range terminals {
		for how, way := range ways {
			t.Run(kind+"/"+how, func(t *testing.T) {
				if way.broken {
					quietly(t)
				}
				a := answeringTerminal(t, terminal.answers)
				p, final := onTerminal(t, a, Deps{Lister: stubLister{sessions: []Session{{Name: "alpha"}}}, Theme: testBuiltinPair(t)}, len(terminal.answers))
				a.await(t, "alpha")

				way.leave(p, a)

				m, _ := (<-final).(breakable)
				picker, _ := m.Model.(Model)
				RestoreTerminal(a.tty, picker)
				_, _ = io.WriteString(a.tty, onceGone)
				a.await(t, onceGone)
				got := terminalOwed.FindAllString(a.written(), -1)
				want := slices.Concat([]string{follow, canvas}, terminal.back)
				if way.broken && picker.OriginalBackground() == "" {
					want = []string{follow, canvas, left, reset, unfollow, reset, onceGone}
				}
				if len(got) > 1 && got[0] == canvas { // The first paint waits for the terminal only so long.
					got[0], got[1] = got[1], got[0]
				}
				if !slices.Equal(got, want) {
					t.Errorf("the terminal was written\n%q\nwant\n%q", got, want)
				}
			})
		}
	}
}

// onTerminal runs a picker of deps on a, and returns once it has taken in answers replies
// to what it asked.
func onTerminal(t *testing.T, a *answering, deps Deps, answers int) (*tea.Program, <-chan tea.Model) {
	t.Helper()
	heard, taken := map[string]bool{}, make(chan struct{})
	p := NewProgram(breakable{Build(deps)}, tea.WithInput(a.tty), tea.WithOutput(a.tty),
		tea.WithEnvironment([]string{"TERM=xterm-256color"}), tea.WithoutSignalHandler(),
		tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
			switch reply := msg.(type) {
			case tea.BackgroundColorMsg:
				heard["background"] = true
				a.heard <- struct{}{}
			case uv.DarkColorSchemeEvent, uv.LightColorSchemeEvent:
				heard["turns"] = true
			case tea.ModeReportMsg:
				heard[ansi.RequestMode(reply.Mode)] = true
			}
			if len(heard) == answers && taken != nil {
				close(taken)
				taken = nil
			}
			return msg
		}))
	all := taken
	final := make(chan tea.Model, 1)
	go func() {
		m, _ := p.Run()
		final <- m
	}()
	select {
	case <-all:
	case <-time.After(10 * time.Second):
		t.Fatalf("the picker took in fewer than %d answers", answers)
	}
	p.Send(struct{}{}) // Taken only once the last answer has been.
	return p, final
}

// quietly has what Bubble Tea says of a panic go nowhere.
func quietly(t *testing.T) {
	t.Helper()
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = null
	t.Cleanup(func() {
		os.Stderr = stderr
		_ = null.Close()
	})
}

// The question is one write, so that nothing is drawn on the terminal's own background.
func TestThePickerFollowsItsTerminal(t *testing.T) {
	dark, light := strings.ToLower(testDarkThemeCanvas), strings.ToLower(testLightThemeCanvas)
	question := func(canvas string) string {
		return "\x1b]111\a" + "\x1b]11;?\a" + "\x1b]11;" + canvas + "\a"
	}
	open := func(t *testing.T) (*answering, func() string) {
		t.Helper()
		a := answeringTerminal(t, map[string]string{ansi.RequestBackgroundColor: ownReply, ansi.RequestLightDarkReport: ansi.LightDarkReport(true)})
		p, final := onTerminal(t, a, Deps{Lister: stubLister{sessions: []Session{{Name: "alpha"}}}, Theme: testBuiltinPair(t)}, 2)
		a.await(t, "alpha")
		return a, func() string {
			p.Send(struct{}{})
			p.Quit()
			RestoreTerminal(a.tty, (<-final).(breakable).Model.(Model))
			_, _ = io.WriteString(a.tty, onceGone)
			a.await(t, onceGone)
			return a.written()
		}
	}
	gone := ansi.ResetModeLightDark + ansi.ResetBackgroundColor + onceGone

	t.Run("a report with a light background turns it", func(t *testing.T) {
		a, leave := open(t)
		a.turns(ansi.RequestBackgroundColor, turnedReply)
		a.await(t, question(testDarkThemeCanvas))
		a.await(t, "\x1b]11;"+light+"\a")

		out := leave()
		if strings.Contains(out, ansi.SetBackgroundColor(ownBackground)) || !strings.HasSuffix(out, gone) {
			t.Errorf("it left the terminal with %q, want the background it opened on not set back", out[max(0, len(out)-120):])
		}
	})
	t.Run("one with a background still dark leaves it", func(t *testing.T) {
		a, leave := open(t)
		a.turns(ansi.RequestBackgroundColor, ownReply)
		a.await(t, question(testDarkThemeCanvas))
		for range 2 { // The first, and the report's.
			<-a.heard
		}

		if out := leave(); strings.Contains(out, light) || !strings.Contains(out, dark) {
			t.Error("it turned")
		}
	})
}

func TestWithoutColourTheTerminalIsAskedNothingOfItsTurns(t *testing.T) {
	a := answeringTerminal(t, map[string]string{ansi.RequestModeSynchronizedOutput: "\x1b[?2026;2$y"})
	p, final := onTerminal(t, a, Deps{Lister: stubLister{sessions: []Session{{Name: "alpha"}}}, NoColor: true}, 1)
	a.await(t, "alpha")
	p.Quit()

	RestoreTerminal(a.tty, (<-final).(breakable).Model.(Model))
	_, _ = io.WriteString(a.tty, onceGone)
	a.await(t, onceGone)

	if out := a.written(); strings.Contains(out, "2031") || strings.Contains(out, ansi.RequestLightDarkReport) || strings.Contains(out, "\x1b]111") {
		t.Errorf("it wrote %q", terminalOwed.FindAllString(out, -1))
	}
}
