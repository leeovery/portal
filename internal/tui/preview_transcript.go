package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/vtcapture"
)

// TranscriptReader reads what was saved for a session waiting on its resume
// panel, a History capture in form: the last screen of the full-screen program
// it was running, or else its transcript. An error means it has none or it
// can't be read.
type TranscriptReader interface {
	Transcript(session string) ([]byte, error)
}

// WithTranscripts is where the preview reads what was saved for a waiting
// session. Without it, a waiting session has nothing to preview.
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
	source := previewSource{history: m.history, pending: m.pendingReader, transcripts: m.transcripts}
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

// previewSource is where a preview's body comes from. A nil pending can't say
// whether a session waits, and a nil transcripts has nothing saved for one.
type previewSource struct {
	history     previewHistory
	pending     PendingResumeReader
	transcripts TranscriptReader
}

// body is the preview body for session: its whole history, drawn, what was
// saved for it while it waits on its resume panel, or a line saying why there
// is neither. A preview never shows the panel, which is Portal's own chrome,
// whatever was saved and whatever fails.
//
// The panel is drawn only while the session's resume-pending flag is raised,
// and only on the alternate screen. So whether the session waits is read as it
// stands now, never taken from the listing's snapshot, and read again once its
// history has been: a history the flag was raised by then may be the panel. A
// flag that can't be read leaves it untold, and a history of the alternate
// screen isn't shown.
func (s previewSource) body(open context.Context, session string) previewedBody {
	before := s.waiting(session)
	if before == waiting {
		return s.saved(session)
	}
	vt, err := s.history.read(open, session)
	after := s.waiting(session)
	switch {
	case after == waiting:
		return s.saved(session)
	case err != nil:
		return noHistory(err)
	case (before == waitUntold || after == waitUntold) && vtcapture.AlternateScreen(vt):
		return previewedBody{body: previewHistoryUnavailable, kind: bodyPassing}
	}
	return previewedBody{body: renderHistory(vt), kind: bodyRead}
}

// saved is what was saved for session, drawn, or the line saying nothing was.
func (s previewSource) saved(session string) previewedBody {
	if s.transcripts != nil {
		if vt, err := s.transcripts.Transcript(session); err == nil && !vtcapture.Blank(vt) {
			return previewedBody{body: renderHistory(vt), kind: bodyRead}
		}
	}
	return previewedBody{body: previewNothingSaved, kind: bodyPassing}
}

// waitState is whether a session waits on its resume panel.
type waitState int

const (
	// waitUntold is a session whose flag can't be read.
	waitUntold waitState = iota
	notWaiting
	waiting
)

func (s previewSource) waiting(session string) waitState {
	if s.pending == nil {
		return waitUntold
	}
	raised, err := s.pending.ListPendingResumeSessions()
	if err != nil {
		return waitUntold
	}
	if _, ok := raised[session]; ok {
		return waiting
	}
	return notWaiting
}
