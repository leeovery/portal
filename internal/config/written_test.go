package config

import (
	"encoding/json"
	"os"
	"path/filepath"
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
