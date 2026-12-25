package tui

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"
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

// previewRead is the command that reads and draws session's preview body off
// the update loop, where a 10,000-line history or a wedged session would hold
// every key. It returns no message once open ends, as the next open or the
// preview's close ends it.
func (m Model) previewRead(open context.Context, session string, gen uint64) tea.Cmd {
	source := previewSource{history: m.history}
	if m.rowOf(session).Asleep {
		source.saved = m.transcripts
	}
	return func() tea.Msg {
		if open.Err() != nil {
			return nil
		}
		body := source.body(open, session)
		if open.Err() != nil {
			return nil
		}
		return previewBodyMsg{gen: gen, previewedBody: body}
	}
}

// previewSource is where a preview's body comes from. saved is nil for a
// session that was listed running.
type previewSource struct {
	history previewHistory
	saved   TranscriptReader
}

// body is the preview body for session: its whole history, drawn, what was
// saved for it while it is asleep, or a line saying why there is neither. An
// asleep one is asked for its history first, since it may have been opened
// since it was listed.
func (s previewSource) body(open context.Context, session string) previewedBody {
	vt, err := s.history.read(open, session)
	switch {
	case err == nil:
		return previewedBody{body: renderHistory(vt), kind: bodyRead}
	case s.saved != nil && errors.Is(err, backend.ErrNoSuchSession):
		return s.savedBody(session)
	}
	return noHistory(err)
}

// savedBody is what was saved for session, drawn, or the line saying nothing
// was.
func (s previewSource) savedBody(session string) previewedBody {
	vt, err := s.saved.Transcript(session)
	if err != nil || vtcapture.Blank(vt) {
		return previewedBody{body: previewNothingSaved, kind: bodyPassing}
	}
	return previewedBody{body: renderHistory(vt), kind: bodyRead}
}
