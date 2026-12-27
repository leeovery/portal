// Package prefs persists UI preferences to prefs.json. Deliberately a leaf —
// stdlib plus internal/fileutil and internal/resumemode only — so internal/tui
// can import it without a cycle.
package prefs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"sync"

	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/resumemode"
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
	// modeByTagString is what a prefs.json from before groups took tags' place
	// calls by-group.
	modeByTagString = "by-tag"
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

// parseMode reads any other string as the default, among them flat, as an older
// Portal calls it, and the retired by-project.
func parseMode(s string) SessionListMode {
	switch s {
	case modeByStateString:
		return ModeByState
	case modeByGroupString, modeByTagString:
		return ModeByGroup
	case modeMostRecentString:
		return ModeMostRecent
	default:
		return ModeAll
	}
}

// Folds is what the picker has folded away. What an older Portal kept of a group's
// asleep sessions beside it is dropped at the next change.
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

func (v foldsValue) IsZero() bool { return Folds(v).empty() }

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

func (f flag) MarshalJSON() ([]byte, error) {
	return strconv.AppendBool(nil, bool(f)), nil
}

// Decodes any JSON value without error: a field-level error would zero the
// tolerant load's whole record. A non-string value carries no mode and is not
// preserved through the next write.
type resumeModeValue string

func (v *resumeModeValue) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		*v = ""
		return nil
	}
	*v = resumeModeValue(s)
	return nil
}

type prefsFile struct {
	SessionListMode string     `json:"session_list_mode,omitempty"`
	Folds           foldsValue `json:"folds,omitzero"`
	// PreviewOpen is kept only while the preview is open beside the list.
	PreviewOpen flag `json:"preview_open,omitempty"`
	// Preserved verbatim, never parsed. Do not delete the field: an undeclared
	// key is dropped on re-encode, erasing a downgraded binary's pin.
	Appearance string `json:"appearance,omitempty"`
	Theme      string `json:"theme,omitempty"`
	ThemeLight string `json:"theme_light,omitempty"`
	ThemeDark  string `json:"theme_dark,omitempty"`
	// Must stay declared for the same re-encode reason as Appearance.
	ThemeMigrated flag `json:"theme_migrated,omitempty"`
	// Must stay declared for the same re-encode reason as Appearance.
	ResumeMode resumeModeValue `json:"resume_mode,omitempty"`
	// Kept raw, never decoded here, so a value the attach runner can't parse
	// survives every other write: its entries, their order and every value as
	// written. Only its whitespace is re-indented.
	Keys json.RawMessage `json:"keys,omitempty"`
}

// A strict read of a prefs.json that does not decode wraps one of these
// beside the decoder's own error.
var (
	// ErrInvalidJSON is a prefs.json that is not JSON at all.
	ErrInvalidJSON = errors.New("not valid JSON")
	// ErrNotObject is a prefs.json that is JSON, but not an object.
	ErrNotObject = errors.New("not a JSON object")
)

// ThemeKeys carries the raw theme slugs from prefs.json verbatim — validation,
// defaulting and the theme-wins tiebreak belong to the resolver.
type ThemeKeys struct {
	Theme string
	Light string
	Dark  string
}

type MigrationState struct {
	Appearance string
	Migrated   bool
}

// ThemeSlot names one half of the adaptive pair; the zero value is deliberately
// invalid so a forgotten argument cannot silently write the light slot.
type ThemeSlot int

const (
	SlotLight ThemeSlot = iota + 1
	SlotDark
)

type Store struct {
	path string
}

func NewStore(path string) *Store {
	return &Store{path: path}
}

func (s *Store) readBytes() (data []byte, present bool, err error) {
	data, err = os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}

	return data, true, nil
}

// Tolerant load-path decode. Never route a writer through it: corrupt content
// collapses to a zero record with no error, which a merge would then commit.
func (s *Store) readFile() (prefsFile, bool, error) {
	data, present, err := s.readBytes()
	if err != nil {
		return prefsFile{}, false, err
	}
	if !present {
		return prefsFile{}, false, nil
	}

	var f prefsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return prefsFile{}, false, nil
	}

	return f, true, nil
}

// Strict write-path decode: malformed content aborts rather than merges. The
// Field != "" carve-out separates a wrong-typed declared field (rest of the
// record still populated) from a top-level mismatch (wholly zero record).
func (s *Store) readFileStrict() (prefsFile, bool, error) {
	data, present, err := s.readBytes()
	if err != nil {
		return prefsFile{}, false, err
	}
	if !present {
		return prefsFile{}, false, nil
	}

	var f prefsFile
	if err := json.Unmarshal(data, &f); err != nil {
		var typeErr *json.UnmarshalTypeError
		if !errors.As(err, &typeErr) {
			// Named, not bare: this aborts a commit, and the raw decode error
			// tells the user nothing about which file to open.
			return prefsFile{}, false, fmt.Errorf("prefs: %s is %w: %w", s.path, ErrInvalidJSON, err)
		}
		if typeErr.Field != "" {
			return f, true, nil
		}
		return prefsFile{}, false, fmt.Errorf("prefs: %s is %w: %w", s.path, ErrNotObject, err)
	}

	return f, true, nil
}

// changing holds each change in this process to its own turn, from its read to its
// write: the picker makes some off its update loop.
var changing sync.Mutex

// The strict re-read happens at write time, not load: a stale snapshot would
// silently revert another instance's commit.
func (s *Store) mutate(fn func(f *prefsFile, existed bool) bool) error {
	changing.Lock()
	defer changing.Unlock()
	f, existed, err := s.readFileStrict()
	if err != nil {
		return err
	}
	if !fn(&f, existed) {
		return nil
	}
	return s.write(f)
}

// Load reads the persisted session list mode; every degenerate file yields
// ModeAll with no error, and only a non-ErrNotExist read error propagates.
func (s *Store) Load() (SessionListMode, error) {
	f, _, err := s.readFile()
	if err != nil {
		return ModeAll, err
	}
	return parseMode(f.SessionListMode), nil
}

// LoadResumeMode reads the install-wide resume mode under the same tolerant
// policy as Load: every value it cannot recognise yields resumemode.Default,
// and a non-ErrNotExist read error propagates alongside that default rather
// than leaving the mode undecided.
func (s *Store) LoadResumeMode() (resumemode.Mode, error) {
	f, _, err := s.readFile()
	if err != nil {
		return resumemode.Default, err
	}
	if mode, ok := resumemode.Parse(string(f.ResumeMode)); ok {
		return mode, nil
	}
	return resumemode.Default, nil
}

// LoadKeys reads the attach runner's keys object verbatim; nil when prefs.json
// sets none. Unlike the other loads it reads strictly, so its caller can say
// why the keys keep their defaults: a prefs.json that does not decode is an
// error wrapping ErrInvalidJSON or ErrNotObject. It writes nothing, so it is
// safe on doctor's read-only path.
func (s *Store) LoadKeys() (json.RawMessage, error) {
	f, _, err := s.readFileStrict()
	if err != nil {
		return nil, err
	}
	return f.Keys, nil
}

// LoadThemeKeys reads the raw theme slugs verbatim, under the same tolerant
// policy as Load.
func (s *Store) LoadThemeKeys() (ThemeKeys, error) {
	f, _, err := s.readFile()
	if err != nil {
		return ThemeKeys{}, err
	}
	return ThemeKeys{Theme: f.Theme, Light: f.ThemeLight, Dark: f.ThemeDark}, nil
}

// LoadThemeState reads the theme keys and the migration state from one file
// read, so the two cannot describe different moments: between two separate
// reads another instance's translation can land, yielding empty keys beside a
// set marker and a launch rendering the shipped pair instead of the pin just
// written.
func (s *Store) LoadThemeState() (ThemeKeys, MigrationState, error) {
	f, _, err := s.readFile()
	if err != nil {
		return ThemeKeys{}, MigrationState{}, err
	}
	return ThemeKeys{Theme: f.Theme, Light: f.ThemeLight, Dark: f.ThemeDark},
		MigrationState{Appearance: f.Appearance, Migrated: bool(f.ThemeMigrated)},
		nil
}

// LoadFolds reads what the picker has folded, under the same tolerant
// policy as Load.
func (s *Store) LoadFolds() (Folds, error) {
	f, _, err := s.readFile()
	return Folds(f.Folds), err
}

// ChangeFolds changes what the picker has folded, as the file has it now,
// so what another picker folded stays. Every other key is left untouched, as
// Save leaves it, and with nothing changed so is the file.
func (s *Store) ChangeFolds(change func(Folds) Folds) error {
	return s.mutate(func(f *prefsFile, _ bool) bool {
		kept := Folds(f.Folds)
		folds := change(kept)
		if folds.equal(kept) {
			return false
		}
		f.Folds = foldsValue(folds)
		return true
	})
}

// LoadPreviewOpen reads whether the preview was left open beside the list, under
// the same tolerant policy as Load.
func (s *Store) LoadPreviewOpen() (bool, error) {
	f, _, err := s.readFile()
	return bool(f.PreviewOpen), err
}

// SavePreviewOpen keeps whether the preview is open beside the list. Every other
// key is left untouched, as Save leaves it.
func (s *Store) SavePreviewOpen(open bool) error {
	return s.mutate(func(f *prefsFile, _ bool) bool {
		f.PreviewOpen = flag(open)
		return true
	})
}

// Save persists the sessions' order, leaving every other key untouched; a
// malformed prefs.json aborts the write rather than overwriting it.
func (s *Store) Save(mode SessionListMode) error {
	return s.mutate(func(f *prefsFile, _ bool) bool {
		f.SessionListMode = mode.String()
		return true
	})
}

// SaveTheme persists slug verbatim as the constant theme, clearing the adaptive
// slots in the same atomic write.
func (s *Store) SaveTheme(slug string) error {
	return s.mutate(func(f *prefsFile, _ bool) bool {
		f.Theme = slug
		f.ThemeLight = ""
		f.ThemeDark = ""
		return true
	})
}

// SaveThemeSlot writes slug into one adaptive slot and clears the constant in
// the same write, leaving the other slot untouched; an invalid slot writes
// nothing.
func (s *Store) SaveThemeSlot(slug string, slot ThemeSlot) error {
	if slot != SlotLight && slot != SlotDark {
		return fmt.Errorf("prefs: invalid theme slot %d", slot)
	}

	return s.mutate(func(f *prefsFile, _ bool) bool {
		switch slot {
		case SlotLight:
			f.ThemeLight = slug
		case SlotDark:
			f.ThemeDark = slug
		}
		f.Theme = ""
		return true
	})
}

// SaveTranslation records the translated theme key and the migration marker in
// one write, not two: a failure between separate writes would persist the key
// with the marker unset, and the next launch would then record the marker alone.
// One write means either both land or neither does. An absent prefs.json is a
// silent no-op.
func (s *Store) SaveTranslation(slug string) (persisted bool, err error) {
	err = s.mutate(func(f *prefsFile, existed bool) bool {
		if !existed {
			return false
		}
		if bool(f.ThemeMigrated) {
			return false
		}

		f.ThemeMigrated = true

		if slug == "" || f.Theme != "" || f.ThemeLight != "" || f.ThemeDark != "" {
			return true
		}

		f.Theme = slug
		// Already empty by construction; kept to state the mutual exclusion.
		f.ThemeLight = ""
		f.ThemeDark = ""
		persisted = true
		return true
	})
	if err != nil {
		// A failed write persisted nothing, even if the mutator set persisted.
		return false, err
	}

	return persisted, nil
}

// Substitutable so the write can be intercepted without a filesystem;
// production never reassigns it. prefs logs nothing, so a directory sync that
// fails after the rename goes unreported, the write landed all the same.
var atomicWrite = func(path string, data []byte) error { return fileutil.AtomicWrite(path, data) }

// HTML escaping stays off so a raw value keeps its bytes: it would rewrite a
// "<" or "&" inside one as a \u escape.
func (s *Store) write(f prefsFile) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(f); err != nil {
		return fmt.Errorf("failed to marshal prefs: %w", err)
	}

	return atomicWrite(s.path, buf.Bytes())
}
