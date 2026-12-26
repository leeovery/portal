package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/vtcapture"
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

// Stamp is what the save holds, so another is another save.
func (f fakeTranscripts) Stamp(session string) (string, error) {
	f.reads = nil
	vt, err := f.Transcript(session)
	return string(vt), err
}

// liveTranscripts is fakeTranscripts read by an open preview's watch while the
// test saves again.
type liveTranscripts struct {
	mu    sync.Mutex
	saved string
	reads int
}

func (l *liveTranscripts) Transcript(string) ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reads++
	return []byte(l.saved), nil
}

func (l *liveTranscripts) Stamp(string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.saved, nil
}

func (l *liveTranscripts) save(vt string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.saved = vt
}

func (l *liveTranscripts) readCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.reads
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

func (e endingTranscripts) Stamp(string) (string, error) { return "a save", nil }

func TestPreviewOfAnAsleepSessionWhoseOpenEndsDuringTheReadDrawsNothing(t *testing.T) {
	open, end := context.WithCancel(context.Background())
	source := previewSource{history: newPreviewHistory(backendtest.New()), saved: endingTranscripts{end: end}}

	if msg := (previewWatch{source: source, session: "alpha"}).next(open, 0); msg != nil {
		t.Errorf("read whose open ended mid-read returned %#v, want no message", msg)
	}
}

// The end of a save is drawn as it is at the foot of the whole.
func TestTheTailOfASaveIsDrawnAsInTheWhole(t *testing.T) {
	whole, err := os.ReadFile(filepath.Join("..", "backend", "zmx", "testdata", "history.vt"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(renderHistory(whole), "\n")
	for rows := 1; rows <= len(lines); rows++ {
		tail := strings.Split(renderHistory(vtcapture.Tail(whole, rows)), "\n")
		if want := lines[len(lines)-len(tail):]; len(tail) > rows || !slices.Equal(tail, want) {
			t.Errorf("the last %d rows draw %q, want %q", rows, tail, want)
		}
	}
}

// What was saved for a session is read once, however long its preview stays
// open, until another save.
func TestPreview_AnAsleepSessionsSaveIsReadOnce(t *testing.T) {
	live(t, 120, []Session{{Name: "alpha", Asleep: true}}, func(p *livePicker) {
		p.history.Remove("alpha")
		saves := &liveTranscripts{saved: numbered(1, 2000)}
		p.transcripts = saves

		p.press(keySpaceMsg())
		p.wait(10 * PreviewRefreshEvery)
		if reads := saves.readCount(); reads != 1 {
			t.Errorf("left open, its save was read %d times, want once", reads)
		}
		if len(p.preview.lines) != previewTail {
			t.Errorf("at its foot it holds %d lines, want the last %d", len(p.preview.lines), previewTail)
		}

		p.press(keyHome)
		p.wait(10 * PreviewRefreshEvery)
		if reads := saves.readCount(); reads != 2 || len(p.preview.lines) != 2000 || previewBody(p.Model)[0] != "line 1" {
			t.Errorf("scrolled to its top, %d reads, %d lines from %q; want one more read, of all 2000", reads, len(p.preview.lines), previewBody(p.Model)[0])
		}

		p.press(keyEnd)
		p.wait(PreviewRefreshEvery)
		saves.save("another save")
		p.wait(PreviewRefreshEvery)
		p.shows("another save")
	})
}

// A save that looks no different is read once too.
func TestPreview_ASaveThatDrawsTheSameIsReadOnce(t *testing.T) {
	live(t, 120, []Session{{Name: "alpha", Asleep: true}}, func(p *livePicker) {
		p.history.Remove("alpha")
		saves := &liveTranscripts{saved: "$ make"}
		p.transcripts = saves
		p.press(keySpaceMsg())
		saves.save("$ make\x1b[1;7H")
		p.wait(10 * PreviewRefreshEvery)
		if reads := saves.readCount(); reads != 2 {
			t.Errorf("two saves were read %d times, want once each", reads)
		}
	})
}

// A save says nothing of a session that runs again: woken elsewhere, it is its own
// screen that shows, or why there is none.
func TestPreview_ASaveIsNotShownUnderASessionThatRuns(t *testing.T) {
	for name, tt := range map[string]struct {
		fails error
		says  string
	}{
		"not answering":       {backend.ErrTimeout, previewNotAnswering},
		"its history refused": {errors.New("refused"), previewHistoryUnavailable},
	} {
		asleep := []Session{{Name: "alpha", Asleep: true}}
		saved := func(p *livePicker) {
			p.t.Helper()
			p.history.Remove("alpha")
			p.transcripts = fakeTranscripts{by: map[string]string{"alpha": "saved"}}
			p.press(keySpaceMsg())
			p.shows("saved")
			p.history.Add(backend.Session{Name: "alpha"})
			p.history.Fail(backendtest.OpHistory, tt.fails)
		}
		t.Run(name+", before it is listed running", func(t *testing.T) {
			live(t, 120, asleep, func(p *livePicker) {
				saved(p)
				p.wait(PreviewRefreshEvery)
				p.shows(tt.says)
			})
		})
		t.Run(name+", once it is listed running", func(t *testing.T) {
			live(t, 120, asleep, func(p *livePicker) {
				saved(p)
				p.send(SessionsMsg{Sessions: []Session{{Name: "alpha"}}})
				if body := lastBodyRow(p.Model); body == "saved" {
					t.Error("listed running, what it saved is shown still")
				}
				p.wait(time.Millisecond)
				p.shows(tt.says)
			})
		})
	}
	t.Run("listed not answering", func(t *testing.T) {
		live(t, 120, []Session{{Name: "alpha", Asleep: true}}, func(p *livePicker) {
			p.history.Remove("alpha")
			p.transcripts = fakeTranscripts{by: map[string]string{"alpha": "saved"}}
			p.press(keySpaceMsg())
			p.send(SessionsMsg{Sessions: []Session{{Name: "alpha", NotAnswering: true}}})
			p.shows(previewNotAnswering)
		})
	})
	t.Run("its own screen, the same as the save, outlasts a read that fails", func(t *testing.T) {
		live(t, 120, []Session{{Name: "alpha", Asleep: true}}, func(p *livePicker) {
			p.history.Remove("alpha")
			p.transcripts = fakeTranscripts{by: map[string]string{"alpha": "the same"}}
			p.press(keySpaceMsg())
			p.history.Add(backend.Session{Name: "alpha"})
			p.history.SetHistory("alpha", []byte("the same"))
			p.wait(PreviewRefreshEvery)
			p.history.Fail(backendtest.OpHistory, backend.ErrTimeout)
			p.wait(PreviewRefreshEvery)
			p.shows("the same")
			p.send(SessionsMsg{Sessions: []Session{{Name: "alpha"}}})
			p.shows("the same")
		})
	})
}
