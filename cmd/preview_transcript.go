package cmd

import (
	"errors"
	"fmt"
	"os"

	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
	"github.com/leeovery/portal/internal/vtcapture"
)

var errNoTranscript = errors.New("nothing saved to preview")

// indexTranscripts reads what was saved for a session from the state directory
// dir, by the files its sessions.json entry names. Each is found as restore
// finds the transcript it hands the hydrate helper, so a file the entry names
// that isn't its session's is never read.
type indexTranscripts struct{ dir string }

// Transcript is the last screen saved of the full-screen program session was
// running, or else its saved scrollback. A blank file, as a version that saved
// a screen before its program drew on it left, counts as none.
func (t indexTranscripts) Transcript(session string) ([]byte, error) {
	idx, err := sessionindex.Read(t.dir)
	if err != nil {
		return nil, err
	}
	e, ok := idx.Lookup(session)
	if !ok {
		return nil, fmt.Errorf("%w: %q has no entry", errNoTranscript, session)
	}
	screen, screenErr := t.read(e, state.ScreenPath)
	if screenErr == nil {
		return screen, nil
	}
	transcript, err := t.read(e, state.ScrollbackPath)
	if err != nil {
		return nil, errors.Join(screenErr, err)
	}
	return transcript, nil
}

func (t indexTranscripts) read(e sessionindex.Entry, locate func(string, sessionindex.Entry) (string, error)) ([]byte, error) {
	path, err := locate(t.dir, e)
	if err != nil {
		return nil, err
	}
	vt, err := os.ReadFile(path)
	if err == nil && vtcapture.Blank(vt) {
		err = fmt.Errorf("%w: %s is blank", errNoTranscript, path)
	}
	return vt, err
}

// pickerTranscripts is the preview's read of what was saved for a waiting
// session. A state directory that can't be resolved leaves it unwired, and a
// waiting session has nothing to preview.
func pickerTranscripts() tui.TranscriptReader {
	dir, err := state.Dir()
	if err != nil {
		return nil
	}
	return indexTranscripts{dir: dir}
}
