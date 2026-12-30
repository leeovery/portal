package prefs

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func seedPrefsFile(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "prefs.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write test prefs file: %v", err)
	}
	return path
}

func readRaw(t *testing.T, path string) []byte {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read prefs file: %v", err)
	}
	return data
}

func decodeWritten(t *testing.T, path string) map[string]any {
	t.Helper()

	data := readRaw(t, path)
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("written prefs file is not valid JSON (%q): %v", data, err)
	}
	return decoded
}

func assertWrittenValue(t *testing.T, decoded map[string]any, key, want string) {
	t.Helper()

	got, ok := decoded[key]
	if !ok {
		t.Errorf("written JSON has no %q key, want %q", key, want)
		return
	}
	if got != want {
		t.Errorf("written JSON %q = %v, want %q", key, got, want)
	}
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("failed to read dir: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".atomic-") {
			t.Errorf("leftover temp file: %s", e.Name())
		}
	}
}

func assertUntouched(t *testing.T, path string, before []byte) {
	t.Helper()

	if after := readRaw(t, path); !bytes.Equal(after, before) {
		t.Errorf("prefs file was rewritten: got %q, want %q byte-identical", after, before)
	}
	assertNoTempFiles(t, filepath.Dir(path))
}

type undecodableErrClass int

const (
	classSyntax undecodableErrClass = iota
	// A *json.UnmarshalTypeError with empty Field: the whole document is the
	// wrong JSON type, decoding to a wholly zero record.
	classTopLevelTypeMismatch
)

type undecodableCase struct {
	name     string
	content  string
	errClass undecodableErrClass
}

func (c undecodableCase) assertErr(t *testing.T, err error) {
	t.Helper()

	switch c.errClass {
	case classSyntax:
		if _, ok := errors.AsType[*json.SyntaxError](err); !ok {
			t.Errorf("error = %v (%T), want the decoder's *json.SyntaxError", err, err)
		}
	case classTopLevelTypeMismatch:
		var typeErr *json.UnmarshalTypeError
		if !errors.As(err, &typeErr) {
			t.Fatalf("error = %v (%T), want a *json.UnmarshalTypeError", err, err)
		}
		if typeErr.Field != "" {
			t.Errorf("UnmarshalTypeError.Field = %q, want empty — the top-level discriminator", typeErr.Field)
		}
	default:
		t.Fatalf("undecodableCase %q declares errClass %d with no assertion — extend assertErr", c.name, c.errClass)
	}
}

func undecodablePrefsCases() []undecodableCase {
	return []undecodableCase{
		{name: "a truncated object", content: `{`, errClass: classSyntax},
		{name: "a trailing comma", content: `{"session_list_mode":"by-state",}`, errClass: classSyntax},
		{name: "junk that is not JSON at all", content: `not json`, errClass: classSyntax},
		{name: "an unterminated object carrying real values", content: `{"session_list_mode":"by-state","theme":"nord"`, errClass: classSyntax},
		{name: "a zero-byte file", content: ``, errClass: classSyntax},
		{name: "a top-level array", content: `[1,2]`, errClass: classTopLevelTypeMismatch},
		{name: "a top-level bare string", content: `"x"`, errClass: classTopLevelTypeMismatch},
		{name: "a top-level bare number", content: `3`, errClass: classTopLevelTypeMismatch},
		{name: "a top-level bare boolean", content: `true`, errClass: classTopLevelTypeMismatch},
	}
}

type absentPathCase struct {
	name string
	rel  []string
}

func (c absentPathCase) path(dir string) string {
	return filepath.Join(append([]string{dir}, c.rel...)...)
}

func absentPathCases() []absentPathCase {
	return []absentPathCase{
		{name: "the file is absent", rel: []string{"prefs.json"}},
		{name: "the parent directory is absent too", rel: []string{"sub", "nested", "prefs.json"}},
	}
}

func TestSave_CreatesAbsentFile(t *testing.T) {
	for _, c := range absentPathCases() {
		t.Run(c.name, func(t *testing.T) {
			path := c.path(t.TempDir())
			store := NewStore(path)

			if err := store.Save(ModeByGroup); err != nil {
				t.Fatalf("unexpected Save error: %v", err)
			}

			assertWrittenValue(t, decodeWritten(t, path), "session_list_mode", "by-group")
			assertNoTempFiles(t, filepath.Dir(path))
		})
	}
}

func TestSave_AbortsOnUndecodable(t *testing.T) {
	for _, c := range undecodablePrefsCases() {
		t.Run(c.name, func(t *testing.T) {
			path := seedPrefsFile(t, c.content)
			before := readRaw(t, path)
			store := NewStore(path)

			err := store.Save(ModeByGroup)
			if err == nil {
				t.Fatalf("Save returned nil, want an abort error")
			}
			c.assertErr(t, err)

			assertUntouched(t, path, before)
		})
	}
}

func TestSave_AbortsOnReadError(t *testing.T) {
	path := seedPrefsFile(t, `{"session_list_mode":"by-state","theme":"nord"}`)
	before := readRaw(t, path)

	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatalf("failed to chmod prefs file unreadable: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })

	if _, err := os.ReadFile(path); err == nil {
		t.Skip("this user can read a 0000-mode file; the unreadable-file branch is unreachable here")
	}

	store := NewStore(path)
	err := store.Save(ModeByGroup)
	if err == nil {
		t.Fatalf("Save returned nil for an unreadable file, want an abort error")
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Errorf("error = %v, want the OS permission error returned verbatim", err)
	}

	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatalf("failed to restore prefs file mode: %v", err)
	}
	assertUntouched(t, path, before)
}

func TestSave_WrongTypedFieldDoesNotAbort(t *testing.T) {
	path := seedPrefsFile(t, `{"session_list_mode":5,"folds":7,"preview_open":"yes","made_up_key":[1]}`)
	store := NewStore(path)

	if err := store.Save(ModeByGroup); err != nil {
		t.Fatalf("unexpected Save error: %v", err)
	}

	if got, want := string(readRaw(t, path)), `{"session_list_mode":"by-group","folds":7,"preview_open":"yes","made_up_key":[1]}`; got != want {
		t.Errorf("prefs.json = %s, want %s", got, want)
	}
}

// What is saved beside a wrong-typed order has to be read back, since the save leaves
// the order as it is.
func TestAWrongTypedOrderCostsNothingBesideIt(t *testing.T) {
	store := NewStore(seedPrefsFile(t, `{"session_list_mode":5}`))
	if err := store.ChangeFolds(func(Folds) Folds { return Folds{Folded: []string{"harbour"}} }); err != nil {
		t.Fatalf("ChangeFolds: %v", err)
	}
	if err := store.SavePreviewOpen(true); err != nil {
		t.Fatalf("SavePreviewOpen: %v", err)
	}
	if got, err := store.LoadFolds(); err != nil || !slices.Equal(got.Folded, []string{"harbour"}) {
		t.Errorf("LoadFolds = %+v, %v, want harbour folded", got, err)
	}
	if open, err := store.LoadPreviewOpen(); err != nil || !open {
		t.Errorf("LoadPreviewOpen = %v, %v, want open", open, err)
	}
	if mode, err := store.Load(); err != nil || mode != ModeAll {
		t.Errorf("Load = %v, %v, want all", mode, err)
	}
}

func TestSave_UnrecognisedValueIsNotUnusable(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{name: "an unrecognised session_list_mode", content: `{"session_list_mode":"sideways"}`},
		{name: "a key the struct does not declare", content: `{"session_list_mode":"by-state","made_up_key":"whatever"}`},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := seedPrefsFile(t, c.content)
			store := NewStore(path)

			if err := store.Save(ModeByGroup); err != nil {
				t.Fatalf("unexpected Save error: %v", err)
			}

			assertWrittenValue(t, decodeWritten(t, path), "session_list_mode", "by-group")
		})
	}
}

// What another version of Portal keeps, and a setting left from when they were here, is
// nothing to this one, and no save of its own costs it.
func TestEverySaveKeepsWhatItDoesNotKnow(t *testing.T) {
	const others = `"made_up_key": { "nested": [1, 2.50] },
	"theme":"nord", "keys": {"kill":"alt+<&>"}`
	for name, save := range map[string]func(*Store) error{
		"the order":   func(s *Store) error { return s.Save(ModeMostRecent) },
		"the preview": func(s *Store) error { return s.SavePreviewOpen(true) },
		"what's folded": func(s *Store) error {
			return s.ChangeFolds(func(Folds) Folds { return Folds{States: []string{"asleep"}} })
		},
	} {
		t.Run(name, func(t *testing.T) {
			path := seedPrefsFile(t, "{\n\t"+others+"\n}\n")
			if err := save(NewStore(path)); err != nil {
				t.Fatalf("save: %v", err)
			}
			if got := string(readRaw(t, path)); !strings.HasPrefix(got, "{\n\t"+others+",") || len(decodeWritten(t, path)) != 4 {
				t.Errorf("prefs.json = %s, want one member after %s", got, others)
			}
		})
	}
}

// Deleting prefs.json costs nothing but where things were left, whenever it goes.
func TestADeletedPrefsFileIsEveryDefault(t *testing.T) {
	path := seedPrefsFile(t, `{"session_list_mode":"by-group","folds":{"folded":["harbour"]},"preview_open":true}`)
	store := NewStore(path)
	if mode, err := store.Load(); err != nil || mode != ModeByGroup {
		t.Fatalf("Load = %v, %v, want by group", mode, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	mode, modeErr := store.Load()
	folds, foldsErr := store.LoadFolds()
	open, openErr := store.LoadPreviewOpen()
	if err := errors.Join(modeErr, foldsErr, openErr); err != nil {
		t.Fatalf("loads of a deleted file: %v", err)
	}
	if mode != ModeAll || !folds.empty() || open {
		t.Errorf("a deleted file loads as %v, %+v, %v, want every default", mode, folds, open)
	}

	if err := store.SavePreviewOpen(false); err != nil {
		t.Fatalf("SavePreviewOpen(false): %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a save of a default made the file: %v", err)
	}
	if err := store.Save(ModeByState); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got, want := string(readRaw(t, path)), "{\n  \"session_list_mode\": \"by-state\"\n}\n"; got != want {
		t.Errorf("prefs.json = %q, want %q", got, want)
	}
}
