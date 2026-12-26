package prefs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/prefs"
)

func TestPreviewOpenIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	const others = `{"session_list_mode":"by-group","theme":"nord","keys":{"detach":"ctrl+q"}}`
	if err := os.WriteFile(path, []byte(others), 0o600); err != nil {
		t.Fatal(err)
	}
	store := prefs.NewStore(path)

	for _, open := range []bool{true, false} {
		if err := store.SavePreviewOpen(open); err != nil {
			t.Fatalf("SavePreviewOpen(%v): %v", open, err)
		}
		if got, err := store.LoadPreviewOpen(); err != nil || got != open {
			t.Errorf("LoadPreviewOpen = %v, %v, want %v", got, err, open)
		}
		kept, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, other := range []string{`"by-group"`, `"nord"`, `"ctrl+q"`} {
			if !strings.Contains(string(kept), other) {
				t.Errorf("SavePreviewOpen(%v) lost %s:\n%s", open, other, kept)
			}
		}
	}
}

// The first picker after an upgrade finds no word of it, and one whose file was
// edited by hand may find anything.
func TestPreviewOpensClosedByDefault(t *testing.T) {
	for name, tt := range map[string]struct {
		file string
		want bool
	}{
		"kept open":             {`{"preview_open":true}`, true},
		"kept closed":           {`{"preview_open":false}`, false},
		"a file from before it": {`{"session_list_mode":"by-group"}`, false},
		"another type":          {`{"preview_open":"yes"}`, false},
		"null":                  {`{"preview_open":null}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "prefs.json")
			if err := os.WriteFile(path, []byte(tt.file), 0o600); err != nil {
				t.Fatal(err)
			}
			if got, err := prefs.NewStore(path).LoadPreviewOpen(); err != nil || got != tt.want {
				t.Errorf("LoadPreviewOpen of %s = %v, %v, want %v", tt.file, got, err, tt.want)
			}
		})
	}

	t.Run("no file", func(t *testing.T) {
		if got, err := prefs.NewStore(filepath.Join(t.TempDir(), "prefs.json")).LoadPreviewOpen(); err != nil || got {
			t.Errorf("LoadPreviewOpen = %v, %v, want closed", got, err)
		}
	})
}

// One key of another type never costs the rest of the file.
func TestAPreviewOpenOfAnotherTypeLeavesTheOrderRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	if err := os.WriteFile(path, []byte(`{"session_list_mode":"by-group","preview_open":[1]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if mode, err := prefs.NewStore(path).Load(); err != nil || mode != prefs.ModeByGroup {
		t.Errorf("Load = %v, %v, want by group", mode, err)
	}
}
