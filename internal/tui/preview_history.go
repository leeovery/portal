package tui

import (
	"context"
	"errors"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/backend"
)

// HistoryReader reads a session's screen and scrollback, as backend.Backend's
// History does.
type HistoryReader interface {
	History(ctx context.Context, name string, rows int) ([]byte, error)
}

// previewHistoryCeiling bounds the preview's read, so a wedged session holds
// the picker no longer than this before the preview says it isn't answering.
// zmx answers its whole 10,000-line history in tens of milliseconds.
const previewHistoryCeiling = time.Second

const (
	previewLoading            = "(reading history…)"
	previewNotAnswering       = "(session not answering)"
	previewHistoryUnavailable = "(history unavailable)"
	previewSessionGone        = "(session gone)"
	previewNothingSaved       = "(nothing saved to preview)"
)

// previewHistory is where the preview reads its body from.
type previewHistory struct {
	reader  HistoryReader
	ceiling time.Duration
}

func newPreviewHistory(reader HistoryReader) previewHistory {
	return previewHistory{reader: reader, ceiling: previewHistoryCeiling}
}

// previewBodyMsg carries a preview's body back from its read. Gen is the open
// it was read for, so a body that lands after the user has stepped on or left
// is dropped rather than drawn over the session now showing.
type previewBodyMsg struct {
	gen uint64
	previewedBody
}

// previewedBody is what a preview shows, and what kind of body it is.
type previewedBody struct {
	body string
	kind bodyKind
}

// bodyKind is what a read found.
type bodyKind int

const (
	// bodyRead is the session's screen and history, or what was saved for an
	// asleep session.
	bodyRead bodyKind = iota
	// bodyGone is the line saying the session is gone.
	bodyGone
	// bodyPassing is a line saying why there is no body, for a reason that
	// may pass: the session not answering in time, its history unreadable, or
	// nothing saved for it while it is asleep.
	bodyPassing
)

// PreviewRefreshEvery is how long an open preview shows a body before it
// reads its session again, so it shows the session live.
const PreviewRefreshEvery = time.Second

// previewTickMsg asks the open gen for its next read. Each is sent only once
// the read before it has landed, so no two reads of a preview are ever in
// flight at once.
type previewTickMsg struct {
	gen uint64
}

// previewTick asks for gen's next read every on, and for none when every is
// zero.
func previewTick(gen uint64, every time.Duration) tea.Cmd {
	if every <= 0 {
		return nil
	}
	return tea.Tick(every, func(time.Time) tea.Msg { return previewTickMsg{gen: gen} })
}

// read reads session's whole history, for as long as open lasts and never past
// the ceiling.
func (h previewHistory) read(open context.Context, session string) ([]byte, error) {
	ctx, cancel := context.WithTimeoutCause(open, h.ceiling,
		fmt.Errorf("preview read got no answer in %s: %w", h.ceiling, backend.ErrTimeout))
	defer cancel()
	return h.reader.History(ctx, session, 0)
}

// noHistory is the line saying why a read that failed with err gives no body.
func noHistory(err error) previewedBody {
	switch {
	case errors.Is(err, backend.ErrNoSuchSession):
		return previewedBody{body: previewSessionGone, kind: bodyGone}
	case errors.Is(err, backend.ErrTimeout):
		return previewedBody{body: previewNotAnswering, kind: bodyPassing}
	}
	return previewedBody{body: previewHistoryUnavailable, kind: bodyPassing}
}
