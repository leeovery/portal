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
	"golang.org/x/sys/unix"
)

// idleWakes is the most wakes an idle hour may count: an idle picker counts
// none, and leaves this few for the runtime's own goroutines.
const idleWakes = 5

// lightReply is a light terminal's answer to the background question.
const lightReply = "\x1b]11;rgb:e1e1/e2e2/e7e7\a"

func TestAnIdlePickerWakesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		quit := startPicker(t, func() string { return lightReply })
		time.Sleep(time.Minute)

		if woke := wakesInAnHour(t); woke > idleWakes {
			t.Errorf("an idle hour counted %d wakes, want no more than %d: something ticks while nothing changes", woke, idleWakes)
		}
		quit()
	})
}

// The count is the runtime's own sample, so without this a runtime that counted
// nothing would pass the picker above whatever it did.
func TestTheWakeCountSeesATimerOfOneASecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		go func() {
			for {
				select {
				case <-ticker.C:
				case <-t.Context().Done():
					return
				}
			}
		}()

		if woke := wakesInAnHour(t); woke <= idleWakes {
			t.Errorf("an hour of a one-second timer counted %d wakes, want more than the %d an idle picker is allowed", woke, idleWakes)
		}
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
	picker.applySessions(sessions)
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

// terminalTraffic is what the terminal acts on: the alternate screen being
// left, or anything a terminal would answer. In order: a colour or clipboard
// query, the kitty keyboard's, device attributes, a status or cursor report, a
// mode's setting, the terminal's version, a size report and a termcap query.
var terminalTraffic = regexp.MustCompile(`\x1b\[\?1049l` +
	`|\x1b\]\d+;(?:[^\x07\x1b]*;)?\?(?:\x07|\x1b\\)` +
	`|\x1b\[\?u` +
	`|\x1b\[[>=]?\d*c` +
	`|\x1b\[\??\d+n` +
	`|\x1b\[\??\d+\$p` +
	`|\x1b\[>\d*q` +
	`|\x1b\[1[45689]t` +
	`|\x1bP\+q[^\x1b]*\x1b\\`)

// terminalAnswers are the queries a picker may ask as it opens. Any other, the
// device attributes that end a drain of the input among them, fails the test.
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
// due. A query sent once Enter is pressed fails the test: its answer would be
// typed into the session, or waited for by something reading the user's keys.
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
		var entered bool
		buf := make([]byte, 64<<10)
		for {
			n, err := user.Read(buf)
			if err != nil {
				return
			}
			unread += string(buf[:n])
			drawn := strings.Contains(unread, row)
			for at := terminalTraffic.FindStringIndex(unread); at != nil; at = terminalTraffic.FindStringIndex(unread) {
				seen := unread[at[0]:at[1]]
				unread = unread[at[1]:]
				if seen == ansi.ResetModeAltScreenSaveCursor {
					_, _ = io.WriteString(user, keys+owed)
					due <- keys + owed
					continue
				}
				answer, known := terminalAnswers[seen]
				switch {
				case entered:
					t.Errorf("the picker asked the terminal %q after Enter", seen)
				case !known:
					t.Errorf("the picker asked the terminal %q as it opened, which terminalAnswers doesn't hold", seen)
				}
				owed += answer
			}
			if drawn && !entered {
				entered = true
				_, _ = io.WriteString(user, "\r")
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
	fd := int(tty.Fd())
	typed := make([]byte, n)
	read := 0
	for read < n {
		var readable unix.FdSet
		readable.Set(fd)
		ready, err := unix.Select(fd+1, &readable, nil, nil, &unix.Timeval{Sec: 2})
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			t.Fatalf("wait for what was typed: %v", err)
		}
		if ready == 0 {
			break
		}
		got, err := unix.Read(fd, typed[read:])
		if err != nil {
			t.Fatalf("read what was typed: %v", err)
		}
		read += got
	}
	return string(typed[:read])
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

// wakesInAnHour is the wakes counted over an hour of the bubble's clock.
func wakesInAnHour(t *testing.T) uint64 {
	t.Helper()
	before := goroutineWakes(t)
	time.Sleep(time.Hour)
	return goroutineWakes(t) - before
}

// goroutineWakes counts the times a goroutine of this process was made ready
// and then run, as every tick of a timer does. The runtime samples about one in
// eight, so it counts fewer than there are.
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
