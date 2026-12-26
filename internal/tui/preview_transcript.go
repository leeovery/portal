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

// savedBody is what was saved for session, drawn, or the line saying nothing
// was.
func (s previewSource) savedBody(session string, rows int, was previewedBody) previewedBody {
	vt, err := s.saved.Transcript(session)
	if err != nil || vtcapture.Blank(vt) {
		return previewedBody{text: previewNothingSaved, kind: bodyPassing}
	}
	return drawnFrom(vt, rows, was)
}
