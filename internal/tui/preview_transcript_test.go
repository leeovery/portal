package tui

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// fakeTranscripts holds each session's saved transcript by name; a session it
// doesn't hold has none. It records every session read.
type fakeTranscripts struct {
	by    map[string]string
	err   error
	reads *[]string
}

func (f fakeTranscripts) Transcript(session string) ([]byte, error) {
	if f.reads != nil {
		*f.reads = append(*f.reads, session)
	}
	if f.err != nil {
		return nil, f.err
	}
	vt, ok := f.by[session]
	if !ok {
		return nil, errors.New("no saved transcript")
	}
	return []byte(vt), nil
}

// waitingModel is the picker on alpha, whose History is the panel's screen,
// with the given sessions' resume-pending flags raised as the preview reads
// them, and its listing's snapshot agreeing.
func waitingModel(t *testing.T, transcripts TranscriptReader, waiting ...string) Model {
	t.Helper()
	sessions := []Session{{Name: "alpha"}}
	m := modelWithSeams(t, sessions, historyFor(t, "resume panel", sessions))
	m.transcripts = transcripts
	m.pendingReader = &pendingReaderStub{steps: [][]string{waiting}}
	m.pendingSessions = map[string]struct{}{}
	for _, name := range waiting {
		m.pendingSessions[name] = struct{}{}
	}
	return m
}

func TestPreviewOfAWaitingSessionShowsTheTranscriptItWasRestoredFrom(t *testing.T) {
	var reads []string
	// A History capture's form: rows, then a closing state the preview never
	// draws.
	transcripts := fakeTranscripts{by: map[string]string{"alpha": "$ make\r\nbuilt\x1b[2;7H"}, reads: &reads}
	m := waitingModel(t, transcripts, "alpha")

	got := openPreviewOn(t, m)

	if body := previewBody(got.preview); !slices.Equal(body, []string{"$ make", "built"}) {
		t.Errorf("body = %q, want the transcript drawn as History is", body)
	}
	if !slices.Equal(reads, []string{"alpha"}) {
		t.Errorf("transcripts read %v, want alpha's once", reads)
	}
}

func TestPreviewOfAWaitingSessionDialsNoHistoryWhenItsTranscriptReads(t *testing.T) {
	sessions := []Session{{Name: "alpha"}}
	history := historyFor(t, "resume panel", sessions)
	m := modelWithSeams(t, sessions, history)
	m.transcripts = fakeTranscripts{by: map[string]string{"alpha": "saved"}}
	m.pendingReader = &pendingReaderStub{steps: [][]string{{"alpha"}}}

	openPreviewOn(t, m)

	if calls := historyCalls(history); len(calls) != 0 {
		t.Errorf("History read %v, want none for a waiting session with a transcript", calls)
	}
}

func TestPreviewOfASessionNotWaitingShowsItsHistory(t *testing.T) {
	var reads []string
	transcripts := fakeTranscripts{by: map[string]string{"alpha": "saved"}, reads: &reads}
	m := waitingModel(t, transcripts, "bravo")

	got := openPreviewOn(t, m)

	if body := lastBodyRow(got.preview); body != "resume panel" {
		t.Errorf("body = %q, want the History of a session not waiting", body)
	}
	if len(reads) != 0 {
		t.Errorf("transcripts read %v, want none for a session not waiting", reads)
	}
}

// The listing's snapshot says alpha waits, but its panel has been answered
// since: the session is live and has moved on, so its transcript is stale.
func TestPreviewOfASessionWhosePanelClosedSinceTheListingShowsItsHistory(t *testing.T) {
	var reads []string
	m := waitingModel(t, fakeTranscripts{by: map[string]string{"alpha": "saved"}, reads: &reads}, "alpha")
	m.pendingReader = &pendingReaderStub{steps: [][]string{{}}}

	got := openPreviewOn(t, m)

	if body := lastBodyRow(got.preview); body != "resume panel" {
		t.Errorf("body = %q, want the History of a session no longer waiting", body)
	}
	if len(reads) != 0 {
		t.Errorf("transcripts read %v, want none once the flag is down", reads)
	}
}

// The listing missed alpha's panel, raised since: it waits now, so its
// History holds only the panel.
func TestPreviewOfASessionWaitingSinceTheListingShowsItsTranscript(t *testing.T) {
	m := waitingModel(t, fakeTranscripts{by: map[string]string{"alpha": "saved"}})
	m.pendingReader = &pendingReaderStub{steps: [][]string{{"alpha"}}}

	got := openPreviewOn(t, m)

	if body := lastBodyRow(got.preview); body != "saved" {
		t.Errorf("body = %q, want the transcript of a session waiting now", body)
	}
}

// panelScreen is the History of a session drawing its resume panel, as zmx
// gives it: the alternate screen, led by its mode.
const panelScreen = "\x1b[?1049h\x1b[?25lresume panel\x1b[1;1H\x1b[0m"

// onPanel is waitingModel with alpha's History the panel's screen as zmx gives
// it.
func onPanel(t *testing.T, transcripts TranscriptReader, pending PendingResumeReader) Model {
	t.Helper()
	sessions := []Session{{Name: "alpha"}}
	m := modelWithSeams(t, sessions, historyFor(t, panelScreen, sessions))
	m.transcripts, m.pendingReader = transcripts, pending
	return m
}

func TestPreviewOfAWaitingSessionWithNothingSavedSaysSo(t *testing.T) {
	for name, transcripts := range map[string]TranscriptReader{
		"nothing saved":        fakeTranscripts{},
		"an unreadable save":   fakeTranscripts{err: errors.New("permission denied")},
		"an empty save":        fakeTranscripts{by: map[string]string{"alpha": ""}},
		"a blank save":         fakeTranscripts{by: map[string]string{"alpha": "\x1b[1;1H\x1b[0m\x1b]7;file://example-host/srv/demo\x1b\\"}},
		"no transcript reader": nil,
	} {
		t.Run(name, func(t *testing.T) {
			m := onPanel(t, transcripts, &pendingReaderStub{steps: [][]string{{"alpha"}}})

			if body := previewBody(openPreviewOn(t, m).preview); !slices.Equal(body, []string{previewNothingSaved}) {
				t.Errorf("body = %q, want %q", body, previewNothingSaved)
			}
		})
	}
}

// The panel is raised and drawn between the read of the flag and the read of
// the History, which is the panel.
func TestPreviewOfASessionThatStartsWaitingDuringTheReadDropsItsHistory(t *testing.T) {
	raisedSince := func() *pendingReaderStub { return &pendingReaderStub{steps: [][]string{{}, {"alpha"}}} }

	t.Run("showing what was saved for it", func(t *testing.T) {
		m := onPanel(t, fakeTranscripts{by: map[string]string{"alpha": "saved"}}, raisedSince())

		if body := previewBody(openPreviewOn(t, m).preview); !slices.Equal(body, []string{"saved"}) {
			t.Errorf("body = %q, want what was saved", body)
		}
	})
	t.Run("or saying nothing was", func(t *testing.T) {
		m := onPanel(t, fakeTranscripts{}, raisedSince())

		if body := previewBody(openPreviewOn(t, m).preview); !slices.Equal(body, []string{previewNothingSaved}) {
			t.Errorf("body = %q, want %q", body, previewNothingSaved)
		}
	})
}

// failingPending fails the reads of the flags numbered in fails, from 1, and
// finds none raised in the others.
type failingPending struct {
	fails []int
	calls int
}

func (f *failingPending) ListPendingResumeSessions() (map[string]struct{}, error) {
	f.calls++
	if slices.Contains(f.fails, f.calls) {
		return nil, errors.New("permission denied")
	}
	return nil, nil
}

func TestPreviewOfASessionThatMayBeWaiting(t *testing.T) {
	for name, pending := range map[string]func() PendingResumeReader{
		"flags that can't be read":            func() PendingResumeReader { return &failingPending{fails: []int{1, 2}} },
		"flags unreadable before the history": func() PendingResumeReader { return &failingPending{fails: []int{1}} },
		"flags unreadable after the history":  func() PendingResumeReader { return &failingPending{fails: []int{2}} },
		"no flag reader":                      func() PendingResumeReader { return nil },
	} {
		t.Run(name+": it shows no alternate screen, which may be the panel", func(t *testing.T) {
			m := onPanel(t, fakeTranscripts{by: map[string]string{"alpha": "saved"}}, pending())

			if body := previewBody(openPreviewOn(t, m).preview); !slices.Equal(body, []string{previewHistoryUnavailable}) {
				t.Errorf("body = %q, want %q", body, previewHistoryUnavailable)
			}
		})
		t.Run(name+": it shows a main screen, where the panel is never drawn", func(t *testing.T) {
			sessions := []Session{{Name: "alpha"}}
			m := modelWithSeams(t, sessions, historyFor(t, "\x1b[?2004h$ make", sessions))
			m.pendingReader = pending()

			if body := previewBody(openPreviewOn(t, m).preview); !slices.Equal(body, []string{"$ make"}) {
				t.Errorf("body = %q, want the History", body)
			}
		})
	}
}

func TestPreviewOfASessionNotWaitingShowsItsFullScreenProgram(t *testing.T) {
	sessions := []Session{{Name: "alpha"}}
	m := modelWithSeams(t, sessions, historyFor(t, "\x1b[?1049h\x1b[?25llive editor\x1b[1;1H\x1b[0m", sessions))
	m.transcripts = fakeTranscripts{by: map[string]string{"alpha": "saved"}}
	m.pendingReader = &pendingReaderStub{steps: [][]string{{}}}

	if body := previewBody(openPreviewOn(t, m).preview); !slices.Equal(body, []string{"live editor"}) {
		t.Errorf("body = %q, want the program's live screen", body)
	}
}

func TestPreviewReadFindingNothingSavedKeepsTheBodyShown(t *testing.T) {
	m := onPanel(t, fakeTranscripts{by: map[string]string{"alpha": "saved"}}, &pendingReaderStub{steps: [][]string{{"alpha"}}})
	m = openPreviewOn(t, m)
	m.transcripts = fakeTranscripts{err: errors.New("the index is being replaced")}

	m = landRead(t, m, m.previewRead(t.Context(), "alpha", m.previewGen))

	if body := previewBody(m.preview); !slices.Equal(body, []string{"saved"}) {
		t.Errorf("body = %q, want the body shown before the read that failed", body)
	}
}

// endingTranscripts answers with a transcript, but ends the open it is read
// for first, as the next open does while a read is under way.
type endingTranscripts struct {
	end context.CancelFunc
}

func (e endingTranscripts) Transcript(string) ([]byte, error) {
	e.end()
	return []byte("drawn only if the read was still wanted"), nil
}

func TestPreviewOfAWaitingSessionWhoseOpenEndsDuringTheReadDrawsNothing(t *testing.T) {
	open, end := context.WithCancel(context.Background())
	m := waitingModel(t, endingTranscripts{end: end}, "alpha")

	if msg := m.previewRead(open, "alpha", 1)(); msg != nil {
		t.Errorf("read whose open ended mid-read returned %#v, want no message", msg)
	}
}
