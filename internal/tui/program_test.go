package tui

import (
	"io"
	"runtime/metrics"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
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
