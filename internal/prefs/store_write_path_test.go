package prefs

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/jsonfile"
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

// What a change does to the file is jsonfile's, whose own tests hold it: here, that a
// save goes through it.
func TestSave_LeavesAFileThatDoesNotDecodeAlone(t *testing.T) {
	const content = `{"session_list_mode":"by-state"`
	path := seedPrefsFile(t, content)
	if err := NewStore(path).Save(ModeByGroup); !errors.Is(err, jsonfile.ErrInvalidJSON) {
		t.Errorf("Save = %v, want an error wrapping %q", err, jsonfile.ErrInvalidJSON)
	}
	if got := string(readRaw(t, path)); got != content {
		t.Errorf("prefs.json = %s, want it as it was", got)
	}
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
