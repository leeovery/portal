package tui

import (
	"context"
	"errors"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/vtcapture"
)

// TranscriptReader reads what was saved for an asleep session, a History
// capture in form: the last screen of the full-screen program it was running,
// or else its transcript. An error means it has none or it can't be read.
type TranscriptReader interface {
	Transcript(session string) ([]byte, error)
	// Stamp names the save Transcript would read, without reading it: another
	// once anything else has been saved.
	Stamp(session string) (string, error)
}

// WithTranscripts is where the preview reads what was saved for an asleep
// session. Without it, an asleep session has nothing to preview.
func WithTranscripts(r TranscriptReader) Option {
	return func(m *Model) {
		m.transcripts = r
	}
}

// previewSource is where a preview's body comes from. saved is nil for a
// session that was listed running.
type previewSource struct {
	history previewHistory
	saved   TranscriptReader
}

// body is the preview body for session: its screen with up to rows lines of its
// history, drawn, what was saved for it while it is asleep, or a line saying why
// there is neither. An asleep one is asked for its history first, since it may
// have been opened since it was listed. was is the body shown already, which is
// the answer where nothing has changed since.
func (s previewSource) body(open context.Context, session string, rows int, was previewedBody) previewedBody {
	vt, err := s.history.read(open, session, rows)
	switch {
	case err == nil:
		return drawnFrom(vt, rows, was)
	case s.saved != nil && errors.Is(err, backend.ErrNoSuchSession):
		return s.savedBody(session, rows, was)
	}
	return noHistory(err)
}

// savedBody is the last rows lines of what was saved for session, drawn, or the
// line saying nothing was. A save is read once, since it hardly ever changes
// while its session sleeps: was stands for as long as its stamp does, which is
// taken before the read, so a save made meanwhile is read the next time.
func (s previewSource) savedBody(session string, rows int, was previewedBody) previewedBody {
	stamp, err := s.saved.Stamp(session)
	if err == nil && stamp == was.stamp && rows == was.rows {
		return was
	}
	var vt []byte
	if err == nil {
		vt, err = s.saved.Transcript(session)
	}
	body := previewedBody{text: previewNothingSaved, kind: bodyPassing, rows: rows}
	if err == nil && !vtcapture.Blank(vt) {
		body = drawnFrom(vtcapture.Tail(vt, rows), rows, was)
	}
	body.saved, body.stamp = true, stamp
	return body
}
