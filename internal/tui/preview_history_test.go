package tui

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
)

// bodyOf is the body h gives session, whose flags are unread, for a preview that
// never closes.
func bodyOf(t *testing.T, h previewHistory, session string) string {
	t.Helper()
	return previewSource{history: h}.body(t.Context(), session, 0, previewedBody{}).text
}

// stallingHistory answers nothing until its context ends, then fails with the
// context's cause, as a wedged session does under the Backend contract.
type stallingHistory struct {
	deadline, entered time.Time
}

func (s *stallingHistory) History(ctx context.Context, _ string, _ int) ([]byte, error) {
	s.entered = time.Now()
	s.deadline, _ = ctx.Deadline()
	<-ctx.Done()
	return nil, context.Cause(ctx)
}

func TestPreviewHistoryBody_SaysWhyThereIsNone(t *testing.T) {
	for name, tc := range map[string]struct {
		stage func(*backendtest.Fake)
		want  string
	}{
		"not answering":   {func(f *backendtest.Fake) { f.StopAnswering("work") }, previewNotAnswering},
		"unavailable":     {func(f *backendtest.Fake) { f.Fail(backendtest.OpHistory, backend.ErrHistoryUnavailable) }, previewHistoryUnavailable},
		"any other error": {func(f *backendtest.Fake) { f.Fail(backendtest.OpHistory, errors.New("connection reset")) }, previewHistoryUnavailable},
		"gone":            {func(f *backendtest.Fake) { f.Remove("work") }, previewSessionGone},
	} {
		t.Run(name, func(t *testing.T) {
			fake := historyFake(t, "unread", "work")
			tc.stage(fake)

			if got := bodyOf(t, newPreviewHistory(fake), "work"); got != tc.want {
				t.Errorf("body = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPreviewHistoryBody_AWedgedSessionHoldsTheReadOnlyToTheCeiling(t *testing.T) {
	const ceiling = 20 * time.Millisecond
	stall := &stallingHistory{}
	start := time.Now()

	body := bodyOf(t, previewHistory{reader: stall, ceiling: ceiling}, "work")

	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("the read took %s against a %s ceiling", elapsed, ceiling)
	}
	if stall.deadline.IsZero() || stall.deadline.Sub(stall.entered) > ceiling {
		t.Errorf("History's context deadline = %v, want one within %s of the call", stall.deadline, ceiling)
	}
	if body != previewNotAnswering {
		t.Errorf("body = %q, want %q once the ceiling passes", body, previewNotAnswering)
	}
}

func TestWithHistory_BoundsEveryReadByTheCeiling(t *testing.T) {
	m := New(nil, WithHistory(historyFake(t, "x", "work")))

	if m.history.ceiling != previewHistoryCeiling {
		t.Errorf("history ceiling = %s, want %s", m.history.ceiling, previewHistoryCeiling)
	}
}

// endingHistory answers with history, but ends the open it is read for first,
// as the next open does while a read is under way.
type endingHistory struct {
	end context.CancelFunc
}

func (h endingHistory) History(context.Context, string, int) ([]byte, error) {
	h.end()
	return []byte("drawn only if the read was still wanted"), nil
}

func TestPreviewWatch_OfAPreviewTurnedAwaySaysNothing(t *testing.T) {
	t.Run("before it reads, dialling nothing", func(t *testing.T) {
		fake := historyFake(t, "x", "work")
		open, end := context.WithCancel(context.Background())
		end()

		msg := previewWatch{source: previewSource{history: newPreviewHistory(fake)}, session: "work"}.next(open, 0)

		if n := len(fake.CallsTo(backendtest.OpHistory)); msg != nil || n != 0 {
			t.Errorf("it said %#v after %d reads, want nothing and none", msg, n)
		}
	})

	t.Run("while it reads", func(t *testing.T) {
		open, end := context.WithCancel(context.Background())
		source := previewSource{history: newPreviewHistory(endingHistory{end: end})}

		if msg := (previewWatch{source: source, session: "work"}).next(open, 0); msg != nil {
			t.Errorf("it said %#v, want nothing", msg)
		}
	})
}

// zmx's own serialisation: a step over blank cells, a background erased, then the
// cursor's place and the state after it, which draw nothing.
func TestPreviewDrawsAHistoryAsTheTerminalWould(t *testing.T) {
	m := showing(t, 120, 30, "a\x1b[3Cb\r\n\x1b[44mx\x1b[2X\x1b[2C\x1b[0m\x1b[2;4H\x1b[0m")

	if got, want := previewBody(m), []string{"a   b", "x"}; !slices.Equal(got, want) {
		t.Errorf("the body reads %q, want %q", got, want)
	}
}

// A history drawn once is not drawn again until something in it changes.
func TestPreviewDrawsAnUnchangedHistoryOnce(t *testing.T) {
	fake := historyFake(t, "steady", "work")
	source := previewSource{history: newPreviewHistory(fake)}
	first := source.body(t.Context(), "work", previewTail, previewedBody{})
	marked := first
	marked.text = "drawn once"

	if again := source.body(t.Context(), "work", previewTail, marked); again.text != marked.text {
		t.Error("the same answer was drawn again")
	}
	fake.SetHistory("work", []byte("moved on"))
	if next := source.body(t.Context(), "work", previewTail, marked); next.text != "moved on" {
		t.Errorf("a new answer drew %q, want it", next.text)
	}
}
