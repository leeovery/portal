package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func seedConfigFile(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write test config file: %v", err)
	}
	return path
}

func readRaw(t *testing.T, path string) []byte {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read config file: %v", err)
	}
	return data
}

func decodeWritten(t *testing.T, path string) map[string]any {
	t.Helper()

	data := readRaw(t, path)
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("written config file is not valid JSON (%q): %v", data, err)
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
		t.Errorf("config file was rewritten: got %q, want %q byte-identical", after, before)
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

func undecodableConfigCases() []undecodableCase {
	return []undecodableCase{
		{name: "a truncated object", content: `{`, errClass: classSyntax},
		{name: "a trailing comma", content: `{"resume_mode":"eager",}`, errClass: classSyntax},
		{name: "junk that is not JSON at all", content: `not json`, errClass: classSyntax},
		{name: "an unterminated object carrying real values", content: `{"resume_mode":"eager","theme":"nord"`, errClass: classSyntax},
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
		{name: "the file is absent", rel: []string{"config.json"}},
		{name: "the parent directory is absent too", rel: []string{"sub", "nested", "config.json"}},
	}
}
