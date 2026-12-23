package tui

import (
	"errors"
	"io"
	"os"
	"regexp"
	"runtime/metrics"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"
	"github.com/leeovery/portal/internal/theme"
)

func TestAnIdlePickerWakesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		quit := startPicker(t, func() string { return lightReply })
		time.Sleep(time.Minute)

		before := goroutineWakes(t)
		time.Sleep(time.Hour)
		woke := goroutineWakes(t) - before

		if perHour := uint64(time.Hour / time.Second); woke >= perHour {
			t.Errorf("an hour idle woke goroutines %d times, want fewer than one a second (%d): something ticks while nothing changes", woke, perHour)
		}
		quit()
	})
}

func TestALightTerminalIsReadFortyMillisecondsAfterItIsAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		quit := startPicker(t, func() string {
			time.Sleep(40 * time.Millisecond)
			return lightReply
		})
		time.Sleep(time.Second)

		assertPaintedCanvas(t, quit(), theme.MemberLight)
	})
}

func TestKeysTypedAsAPickQuitsReachTheSession(t *testing.T) {
	const typed = "git status\r"
	sessions := []Session{{Name: "alpha"}, {Name: "bravo"}}
	picker := Build(Deps{Lister: stubLister{sessions: sessions}, Theme: testBuiltinPair(t)})
	picker.applySessions(sessions, nil)
	tty, sent := typeAheadTerminal(t, "alpha", typed)

	final, err := NewProgram(picker, tea.WithInput(tty), tea.WithOutput(tty),
		tea.WithEnvironment([]string{"TERM=xterm-256color"}), tea.WithoutSignalHandler()).Run()
	if err != nil {
		t.Fatalf("the picker ended with %v", err)
	}
	if picked := final.(Model).Selected(); picked != "alpha" {
		t.Fatalf("the pick was %q, want alpha", picked)
	}

	want := <-sent
	if got := readTyped(t, tty, len(want)); got != want {
		t.Errorf("the session was typed %q, want %q: every key, then the replies still in flight as the picker quit", got, want)
	}
}

// terminalTraffic is what a slow terminal acts on: a query, whose answer it
// owes, or the alternate screen being left.
var terminalTraffic = regexp.MustCompile(`\x1b\]11;\?\x07|\x1b\[\?u|\x1b\[c|\x1b\[\?(?:2026|2027)\$p|\x1b\[\?1049l`)

var terminalAnswers = map[string]string{
	ansi.RequestBackgroundColor:        lightReply,
	ansi.RequestKittyKeyboard:          "\x1b[?0u",
	ansi.RequestModeSynchronizedOutput: "\x1b[?2026;0$y",
	ansi.RequestModeUnicodeCore:        "\x1b[?2027;0$y",
}

// typeAheadTerminal is a terminal so far away that no answer of its reaches the
// picker while it's open, and its user, who presses Enter once row is drawn. As
// the picker leaves the screen, the user types keys, and the answers owed
// arrive behind them: sent gives the whole, what the terminal's next reader is
// due. A query sent after that fails the test, since its answer would be typed
// into the session.
func typeAheadTerminal(t *testing.T, row, keys string) (tty *os.File, sent <-chan string) {
	t.Helper()
	user, tty, err := pty.Open()
	if err != nil {
		t.Fatalf("open a terminal: %v", err)
	}
	if err := pty.Setsize(user, &pty.Winsize{Cols: 90, Rows: 24}); err != nil {
		t.Fatalf("size the terminal: %v", err)
	}
	if _, err := term.MakeRaw(tty.Fd()); err != nil {
		t.Fatalf("make the terminal raw: %v", err)
	}

	due := make(chan string, 1)
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		var unread, owed string
		var entered, left bool
		buf := make([]byte, 64<<10)
		for {
			n, err := user.Read(buf)
			if err != nil {
				return
			}
			unread += string(buf[:n])
			if !entered && strings.Contains(unread, row) {
				entered = true
				_, _ = io.WriteString(user, "\r")
			}
			for at := terminalTraffic.FindStringIndex(unread); at != nil; at = terminalTraffic.FindStringIndex(unread) {
				seen := unread[at[0]:at[1]]
				unread = unread[at[1]:]
				switch {
				case left:
					t.Errorf("the picker asked the terminal %q after leaving the screen", seen)
				case seen == ansi.ResetModeAltScreenSaveCursor:
					left = true
					_, _ = io.WriteString(user, keys+owed)
					due <- keys + owed
				default:
					owed += terminalAnswers[seen]
				}
			}
		}
	}()
	t.Cleanup(func() {
		// The user's side first: closing the other waits for its output to be read.
		_ = user.Close()
		_ = tty.Close()
		<-closed
	})
	return tty, due
}

// readTyped is the next n bytes typed at tty, or those that come within two
// seconds.
func readTyped(t *testing.T, tty *os.File, n int) string {
	t.Helper()
	bounded := &selectBoundedReader{fd: int(tty.Fd()), deadline: time.Now().Add(2 * time.Second)}
	got, err := io.ReadAll(io.LimitReader(bounded, int64(n)))
	if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read what was typed: %v", err)
	}
	return string(got)
}

// startPicker runs a picker in an adaptive theme on a terminal that answers the
// light/dark question with reply, called as the question reaches it. The
// returned quit ends the picker and gives its final model.
func startPicker(t *testing.T, reply func() string) (quit func() Model) {
	t.Helper()
	keyboard, typed := io.Pipe()
	screen := &askedScreen{asked: func() {
		// The write fails only once the picker has quit.
		go func() { _, _ = io.WriteString(typed, reply()) }()
	}}
	p := NewProgram(detectModel(t, testBuiltinPair(t)),
		tea.WithInput(keyboard), tea.WithOutput(screen),
		tea.WithWindowSize(90, 24), tea.WithoutSignalHandler())

	ended := make(chan tea.Model, 1)
	go func() {
		m, err := p.Run()
		if err != nil {
			t.Errorf("the picker ended with %v", err)
		}
		ended <- m
	}()
	return func() Model {
		p.Quit()
		// Bubble Tea can't cancel a read of a pipe, only of a terminal.
		_ = typed.Close()
		return (<-ended).(Model)
	}
}

// askedScreen is a terminal's output, noticing the light/dark question.
type askedScreen struct{ asked func() }

func (s *askedScreen) Write(p []byte) (int, error) {
	if strings.Contains(string(p), ansi.RequestBackgroundColor) {
		s.asked()
	}
	return len(p), nil
}

// goroutineWakes counts the times a goroutine of this process was made ready
// and then run, as every tick of a timer does. The runtime samples them, so it
// is an estimate.
func goroutineWakes(t *testing.T) uint64 {
	t.Helper()
	sample := []metrics.Sample{{Name: "/sched/latencies:seconds"}}
	metrics.Read(sample)
	if sample[0].Value.Kind() != metrics.KindFloat64Histogram {
		t.Fatalf("this Go keeps no count of goroutine wakes under %q", sample[0].Name)
	}
	var wakes uint64
	for _, n := range sample[0].Value.Float64Histogram().Counts {
		wakes += n
	}
	return wakes
}
