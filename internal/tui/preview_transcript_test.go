package tui

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/leeovery/portal/internal/backendtest"
)

// fakeTranscripts holds what was saved for each session by name; a session it
// doesn't hold has nothing. It records every session read.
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

// asleepModel is the picker on alpha, asleep, over a backend that holds
// nothing.
func asleepModel(t *testing.T, transcripts TranscriptReader) Model {
	t.Helper()
	m := modelWithSeams(t, []Session{{Name: "alpha", Asleep: true}}, backendtest.New())
	m.transcripts = transcripts
	return m
}

func TestPreviewOfAnAsleepSessionShowsWhatWasSaved(t *testing.T) {
	var reads []string
	// A History capture's form: rows, then a closing state the preview never
	// draws.
	transcripts := fakeTranscripts{by: map[string]string{"alpha": "$ make\r\nbuilt\x1b[2;7H"}, reads: &reads}

	got := openPreviewOn(t, asleepModel(t, transcripts))

	if body := previewBody(got); !slices.Equal(body, []string{"$ make", "built"}) {
		t.Errorf("body = %q, want the transcript drawn as History is", body)
	}
	if !slices.Equal(reads, []string{"alpha"}) {
		t.Errorf("transcripts read %v, want alpha's once", reads)
	}
}

func TestPreviewOfARunningSessionShowsItsHistory(t *testing.T) {
	var reads []string
	sessions := []Session{{Name: "alpha"}}
	m := modelWithSeams(t, sessions, historyFor(t, "\x1b[?1049h\x1b[?25llive editor\x1b[1;1H\x1b[0m", sessions))
	m.transcripts = fakeTranscripts{by: map[string]string{"alpha": "saved"}, reads: &reads}

	if body := previewBody(openPreviewOn(t, m)); !slices.Equal(body, []string{"live editor"}) {
		t.Errorf("body = %q, want the program's live screen", body)
	}
	if len(reads) != 0 {
		t.Errorf("transcripts read %v, want none for a session running", reads)
	}
}

// What was saved is stale once a session runs: one listed asleep may have
// been opened elsewhere since.
func TestPreviewOfASessionOpenedSinceItWasListedAsleepShowsItsHistory(t *testing.T) {
	sessions := []Session{{Name: "alpha", Asleep: true}}
	m := modelWithSeams(t, sessions, historyFor(t, "running again", sessions))
	m.transcripts = fakeTranscripts{by: map[string]string{"alpha": "saved"}}

	if body := lastBodyRow(openPreviewOn(t, m)); body != "running again" {
		t.Errorf("body = %q, want the History of the session running now", body)
	}
}

// Its row says it runs, so nothing saved may pass for what is on its screen.
func TestPreviewOfASessionThatEndedSinceItsListingNeverShowsWhatWasSaved(t *testing.T) {
	m := modelWithSeams(t, []Session{{Name: "alpha"}}, backendtest.New())
	m.transcripts = fakeTranscripts{by: map[string]string{"alpha": "saved"}}

	if body := lastBodyRow(openPreviewOn(t, m)); body == "saved" {
		t.Errorf("body = %q, want the line saying its history can't be read", body)
	}
}

func TestPreviewOfAnAsleepSessionWithNothingSavedSaysSo(t *testing.T) {
	for name, transcripts := range map[string]fakeTranscripts{
		"nothing saved":      {},
		"an unreadable save": {err: errors.New("permission denied")},
		"an empty save":      {by: map[string]string{"alpha": ""}},
		"a blank save":       {by: map[string]string{"alpha": "\x1b[1;1H\x1b[0m\x1b]7;file://example-host/srv/demo\x1b\\"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := openPreviewOn(t, asleepModel(t, transcripts))

			if body := previewBody(got); !slices.Equal(body, []string{previewNothingSaved}) {
				t.Errorf("body = %q, want %q", body, previewNothingSaved)
			}
		})
	}
}

func TestPreviewReadFindingNothingSavedKeepsTheBodyShown(t *testing.T) {
	m := openPreviewOn(t, asleepModel(t, fakeTranscripts{by: map[string]string{"alpha": "saved"}}))
	m.transcripts = fakeTranscripts{err: errors.New("the index is being replaced")}

	if msg := m.watchPreview(0)(); msg != nil {
		t.Errorf("a read that failed had %#v to show, want nothing", msg)
	}

	if body := previewBody(m); !slices.Equal(body, []string{"saved"}) {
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

func TestPreviewOfAnAsleepSessionWhoseOpenEndsDuringTheReadDrawsNothing(t *testing.T) {
	open, end := context.WithCancel(context.Background())
	source := previewSource{history: newPreviewHistory(backendtest.New()), saved: endingTranscripts{end: end}}

	if msg := (previewWatch{source: source, session: "alpha"}).next(open, 0); msg != nil {
		t.Errorf("read whose open ended mid-read returned %#v, want no message", msg)
	}
}
