package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/leeovery/portal/internal/backend"
)

// HistoryReader reads a session's screen and scrollback, as backend.Backend's
// History does.
type HistoryReader interface {
	History(ctx context.Context, name string, rows int) ([]byte, error)
}

// previewHistoryCeiling bounds the preview's read, so a wedged session holds it
// no longer than this before the preview says it isn't answering. zmx answers
// its whole 10,000-line history in tens of milliseconds.
const previewHistoryCeiling = time.Second

const (
	previewLoading            = "(reading history…)"
	previewNotAnswering       = "(session not answering)"
	previewHistoryUnavailable = "(history unavailable)"
	previewSessionGone        = "(session gone)"
	previewNothingSaved       = "(nothing saved to preview)"
	previewNoSession          = "(no session here)"
)

// previewHistory is where the preview reads its body from.
type previewHistory struct {
	reader  HistoryReader
	ceiling time.Duration
}

func newPreviewHistory(reader HistoryReader) previewHistory {
	return previewHistory{reader: reader, ceiling: previewHistoryCeiling}
}

// previewedBody is what a preview shows: a session's own screen, or the line
// saying why there is none.
type previewedBody struct {
	text string
	kind bodyKind
	// vt is what text was drawn from, nothing for a line of Portal's own, and
	// rows how much scrollback was asked for with it, 0 for all there is.
	vt   []byte
	rows int
	// saved is whether it is of what was saved for an asleep session, and stamp names
	// that save.
	saved bool
	stamp string
}

// bodyKind is what a read found.
type bodyKind int

const (
	// bodyRead is the session's screen and history, or what was saved for an
	// asleep session.
	bodyRead bodyKind = iota
	// bodyGone is the line saying the session is gone, or that there is none.
	bodyGone
	// bodyPassing is a line saying why there is no body, for a reason that
	// may pass: it being read still, the session not answering in time, its
	// history unreadable, or nothing saved for it while it is asleep.
	bodyPassing
)

// news reports whether b is anything to show in place of was. A session's own
// screen outlasts a read that fails for a moment, and what it saved only a read of
// that: any other says the session runs.
func (b previewedBody) news(was previewedBody) bool {
	if b.kind == bodyPassing && was.kind == bodyRead && (b.saved || !was.saved) {
		return false
	}
	return b.kind != was.kind || b.text != was.text || b.rows != was.rows || b.saved != was.saved
}

// read reads session's screen with up to rows lines of its history, all of it
// for 0, for as long as open lasts and never past the ceiling.
func (h previewHistory) read(open context.Context, session string, rows int) ([]byte, error) {
	ctx, cancel := context.WithTimeoutCause(open, h.ceiling,
		fmt.Errorf("preview read got no answer in %s: %w", h.ceiling, backend.ErrTimeout))
	defer cancel()
	return h.reader.History(ctx, session, rows)
}

// drawnFrom is vt drawn, or was as it stands where it was drawn from the same:
// a screen nothing has changed on, as most are most of the time, is drawn once.
func drawnFrom(vt []byte, rows int, was previewedBody) previewedBody {
	if was.kind == bodyRead && was.rows == rows && bytes.Equal(vt, was.vt) {
		was.saved, was.stamp = false, ""
		return was
	}
	return previewedBody{text: renderHistory(vt), kind: bodyRead, vt: vt, rows: rows}
}

// noHistory is the line saying why a read that failed with err gives no body.
func noHistory(err error) previewedBody {
	switch {
	case errors.Is(err, backend.ErrNoSuchSession):
		return previewedBody{text: previewSessionGone, kind: bodyGone}
	case errors.Is(err, backend.ErrTimeout):
		return previewedBody{text: previewNotAnswering, kind: bodyPassing}
	}
	return previewedBody{text: previewHistoryUnavailable, kind: bodyPassing}
}
