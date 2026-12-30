// Package prefs is prefs.json: what Portal notes for its own ease, the list's order, its
// folds and the preview. Delete it, and Portal carries on with each at its default; what
// the user sets is config.json's. Deliberately a leaf — stdlib plus internal/fileutil and
// internal/jsonfile only — so internal/tui can import it without a cycle.
package prefs

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/leeovery/portal/internal/jsonfile"
)

// SessionListMode is the order the picker lists the sessions in.
type SessionListMode int

const (
	// ModeAll is every session in one list by name, and the order a first picker opens
	// in.
	ModeAll SessionListMode = iota
	ModeByState
	ModeByGroup
	ModeMostRecent
)

// Strings rather than ints keep prefs.json human-readable.
const (
	modeAllString        = "all"
	modeByStateString    = "by-state"
	modeByGroupString    = "by-group"
	modeMostRecentString = "most-recent"
)

// String returns the canonical on-disk string; an out-of-range mode maps to the
// default, all.
func (m SessionListMode) String() string {
	switch m {
	case ModeByState:
		return modeByStateString
	case ModeByGroup:
		return modeByGroupString
	case ModeMostRecent:
		return modeMostRecentString
	default:
		return modeAllString
	}
}

// parseMode reads any other string as the default.
func parseMode(s string) SessionListMode {
	switch s {
	case modeByStateString:
		return ModeByState
	case modeByGroupString:
		return ModeByGroup
	case modeMostRecentString:
		return ModeMostRecent
	default:
		return ModeAll
	}
}

// Folds is what the picker has folded away.
type Folds struct {
	// Folded are the groups, each by its name, and empty for the sessions in none.
	Folded []string `json:"folded,omitempty"`
	// States are the headings the list has by state.
	States []string `json:"states,omitempty"`
}

func (f Folds) empty() bool { return len(f.Folded)+len(f.States) == 0 }

func (f Folds) equal(o Folds) bool {
	return slices.Equal(f.Folded, o.Folded) && slices.Equal(f.States, o.States)
}

// foldsValue decodes any JSON value without error: a field-level error would
// zero the tolerant load's whole record.
type foldsValue Folds

func (v *foldsValue) UnmarshalJSON(data []byte) error {
	var f Folds
	if json.Unmarshal(data, &f) != nil {
		f = Folds{}
	}
	*v = foldsValue(f)
	return nil
}

// flag is a true or a false kept. It decodes any JSON value without error: a
// field-level error would zero the tolerant load's whole record.
type flag bool

func (f *flag) UnmarshalJSON(data []byte) error {
	*f = flag(bytes.Equal(bytes.TrimSpace(data), []byte("true")))
	return nil
}

// orderValue is an order's name kept. It decodes any JSON value without error: Portal
// leaves a member it isn't changing as it is, so an error here would keep what is saved
// beside it from ever being read.
type orderValue string

func (v *orderValue) UnmarshalJSON(data []byte) error {
	var s string
	_ = json.Unmarshal(data, &s)
	*v = orderValue(s)
	return nil
}

type prefsFile struct {
	SessionListMode orderValue `json:"session_list_mode"`
	Folds           foldsValue `json:"folds"`
	PreviewOpen     flag       `json:"preview_open"`
}

// Store is prefs.json at one path.
type Store struct {
	file jsonfile.File[prefsFile]
}

// NewStore is the store of the prefs.json at path. It reads nothing.
func NewStore(path string) *Store {
	return &Store{file: jsonfile.File[prefsFile]{Owner: "prefs", Path: path}}
}

// Load reads the persisted session list mode; every degenerate file yields
// ModeAll with no error, and only a non-ErrNotExist read error propagates.
func (s *Store) Load() (SessionListMode, error) {
	f, err := s.file.ReadTolerant()
	if err != nil {
		return ModeAll, err
	}
	return parseMode(string(f.SessionListMode)), nil
}

// LoadFolds reads what the picker has folded, under the same tolerant
// policy as Load.
func (s *Store) LoadFolds() (Folds, error) {
	f, err := s.file.ReadTolerant()
	return Folds(f.Folds), err
}

// ChangeFolds changes what the picker has folded, as the file has it now,
// so what another picker folded stays. Every other key is left untouched, as
// Save leaves it, and with nothing changed so is the file.
func (s *Store) ChangeFolds(change func(Folds) Folds) error {
	return s.file.Change(func(f prefsFile) []jsonfile.Member {
		kept := Folds(f.Folds)
		folds := change(kept)
		switch {
		case folds.equal(kept):
			return nil
		case folds.empty():
			return []jsonfile.Member{{Name: "folds"}}
		}
		return []jsonfile.Member{{Name: "folds", Value: folds}}
	})
}

// LoadPreviewOpen reads whether the preview was left open beside the list, under
// the same tolerant policy as Load.
func (s *Store) LoadPreviewOpen() (bool, error) {
	f, err := s.file.ReadTolerant()
	return bool(f.PreviewOpen), err
}

// SavePreviewOpen keeps whether the preview is open beside the list, by a member there
// only while it is. Every other key is left untouched, as Save leaves it.
func (s *Store) SavePreviewOpen(open bool) error {
	kept := jsonfile.Member{Name: "preview_open"}
	if open {
		kept.Value = true
	}
	return s.file.Change(func(prefsFile) []jsonfile.Member { return []jsonfile.Member{kept} })
}

// Save persists the sessions' order, leaving every other key untouched, one this version
// doesn't know among them; a malformed prefs.json aborts the write rather than being
// overwritten.
func (s *Store) Save(mode SessionListMode) error {
	return s.file.Change(func(prefsFile) []jsonfile.Member {
		return []jsonfile.Member{{Name: "session_list_mode", Value: mode.String()}}
	})
}
