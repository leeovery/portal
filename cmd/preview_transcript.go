package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
	"github.com/leeovery/portal/internal/vtcapture"
)

var errNoTranscript = errors.New("nothing saved to preview")

// indexTranscripts reads what was saved for a session from the state directory
// dir, by the files its sessions.json entry names, or a killed one's. Each is
// found as restore finds the transcript it hands the hydrate helper, so a file
// the entry names that isn't its session's is never read.
type indexTranscripts struct{ dir string }

// Transcript is the last screen saved of the full-screen program session was
// running, or else its saved scrollback. A blank file, as a version that saved
// a screen before its program drew on it left, counts as none.
func (t indexTranscripts) Transcript(session string) ([]byte, error) {
	e, ok, err := t.saved(session)
	if err != nil {
		return nil, err
	}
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

// Stamp tells one save of session from the next by the path, time and size of
// each file Transcript would look in.
func (t indexTranscripts) Stamp(session string) (string, error) {
	e, _, err := t.saved(session)
	if err != nil {
		return "", err
	}
	var stamp strings.Builder
	for _, locate := range []func(string, sessionindex.Entry) (string, error){state.ScreenPath, state.ScrollbackPath} {
		path, err := locate(t.dir, e)
		if err != nil {
			continue
		}
		if info, err := os.Stat(path); err == nil {
			fmt.Fprintf(&stamp, "%s %d %d\n", path, info.Size(), info.ModTime().UnixNano())
		}
	}
	if stamp.Len() == 0 {
		return "", fmt.Errorf("%w: %q has no file", errNoTranscript, session)
	}
	return stamp.String(), nil
}

// saved is what is saved of session, asleep or killed, and whether anything is.
func (t indexTranscripts) saved(session string) (sessionindex.Entry, bool, error) {
	idx, err := sessionindex.Read(t.dir)
	if err != nil {
		return sessionindex.Entry{}, false, err
	}
	if e, ok := idx.Lookup(session); ok {
		return e, true, nil
	}
	k, ok := idx.LookupKilled(session)
	return k.Entry, ok, nil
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

// pickerTranscripts is the preview's read of what was saved for an asleep
// session, or a killed one. A state directory that can't be resolved leaves it unwired, as it
// leaves no session listed asleep.
func pickerTranscripts() tui.TranscriptReader {
	dir, err := state.Dir()
	if err != nil {
		return nil
	}
	return indexTranscripts{dir: dir}
}
