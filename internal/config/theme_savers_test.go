// White-box: "one atomic write per save" is not observable from the
// filesystem, so it is counted at the file's Write.
package config

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/jsonfile"
)

// Asserted structurally: a "theme" substring would also match "theme_light".
func assertKeysAbsent(t *testing.T, decoded map[string]any, keys ...string) {
	t.Helper()

	for _, key := range keys {
		if value, ok := decoded[key]; ok {
			t.Errorf("written JSON carries %q = %#v, want the key absent", key, value)
		}
	}
}

// A change is written over what the file holds then, in one write, what it empties being
// left out and every other setting as it was.
func TestChangeThemes(t *testing.T) {
	const held = `{"resume_mode":"eager","theme":"gruvbox","theme_light":"solar","theme_dark":"nord"}`
	for name, tt := range map[string]struct {
		held string
		to   func(ThemeKeys) ThemeKeys
		want ThemeKeys
	}{
		"one fixed over the pair":  {held, func(k ThemeKeys) ThemeKeys { k.Theme = "horizon"; return k }, ThemeKeys{"horizon", "solar", "nord"}},
		"one taken out":            {held, func(k ThemeKeys) ThemeKeys { k.Theme = ""; k.Dark = "horizon"; return k }, ThemeKeys{"", "solar", "horizon"}},
		"over nothing":             {`{"resume_mode":"eager"}`, func(ThemeKeys) ThemeKeys { return ThemeKeys{Light: "solar", Dark: "nord"} }, ThemeKeys{"", "solar", "nord"}},
		"over one of another type": {`{"resume_mode":"eager","theme":42,"theme_dark":"nord"}`, func(k ThemeKeys) ThemeKeys { k.Light = "solar"; return k }, ThemeKeys{"", "solar", "nord"}},
	} {
		t.Run(name, func(t *testing.T) {
			path := seedConfigFile(t, tt.held)
			store := NewStore(path)
			written := recordWrites(store)
			got, err := store.ChangeThemes(tt.to)
			if err != nil || got != tt.want {
				t.Errorf("ChangeThemes = %+v, %v, want %+v", got, err, tt.want)
			}
			if len(written()) != 1 {
				t.Errorf("the file was written %d times, want once", len(written()))
			}
			decoded := decodeWritten(t, path)
			assertWrittenValue(t, decoded, "resume_mode", "eager")
			for key, want := range map[string]string{"theme": tt.want.Theme, "theme_light": tt.want.Light, "theme_dark": tt.want.Dark} {
				if want == "" {
					assertKeysAbsent(t, decoded, key)
				} else {
					assertWrittenValue(t, decoded, key, want)
				}
			}
		})
	}
}

// recordWrites is what store writes from now on, each written all the same.
func recordWrites(store *Store) func() [][]byte {
	var commits [][]byte
	store.file.Write = func(path string, data []byte) error {
		commits = append(commits, bytes.Clone(data))
		return fileutil.AtomicWrite(path, data)
	}
	return func() [][]byte { return commits }
}

// What a change does to the file is jsonfile's, whose own tests hold it: here, that a
// save goes through it, and that a file so left is told of.
func TestChangeThemes_LeavesAFileThatDoesNotDecodeAlone(t *testing.T) {
	const content = `{"theme":"gruvbox"`
	path := seedConfigFile(t, content)
	store := NewStore(path)
	if _, err := store.ChangeThemes(func(k ThemeKeys) ThemeKeys { return k }); !errors.Is(err, jsonfile.ErrInvalidJSON) {
		t.Errorf("ChangeThemes = %v, want an error wrapping %q", err, jsonfile.ErrInvalidJSON)
	}
	if got := string(readRaw(t, path)); got != content {
		t.Errorf("config.json = %s, want it as it was", got)
	}
	if err := store.Readable(); !errors.Is(err, jsonfile.ErrInvalidJSON) {
		t.Errorf("Readable = %v, want an error wrapping %q", err, jsonfile.ErrInvalidJSON)
	}
}

func TestReadable(t *testing.T) {
	for name, path := range map[string]string{
		"no file":    filepath.Join(t.TempDir(), "config.json"),
		"settings":   seedConfigFile(t, `{"theme":"nord"}`),
		"wrong type": seedConfigFile(t, `{"theme":42}`),
	} {
		if err := NewStore(path).Readable(); err != nil {
			t.Errorf("%s: Readable = %v, want nil", name, err)
		}
	}
}

func TestChangeThemes_KeepsWhatAnotherPortalSaved(t *testing.T) {
	path := seedConfigFile(t, `{"theme_dark":"nord"}`)
	one, other := NewStore(path), NewStore(path)
	if _, err := one.LoadThemeKeys(); err != nil {
		t.Fatal(err)
	}
	if _, err := other.ChangeThemes(func(k ThemeKeys) ThemeKeys { k.Light = "solar"; return k }); err != nil {
		t.Fatal(err)
	}
	got, err := one.ChangeThemes(func(k ThemeKeys) ThemeKeys { k.Dark = "horizon"; return k })
	if want := (ThemeKeys{Light: "solar", Dark: "horizon"}); err != nil || got != want {
		t.Errorf("ChangeThemes = %+v, %v, want %+v", got, err, want)
	}
}

func fixTheme(s *Store, slug string) error {
	_, err := s.ChangeThemes(func(k ThemeKeys) ThemeKeys { k.Theme = slug; return k })
	return err
}

func pickDark(s *Store, slug string) error {
	_, err := s.ChangeThemes(func(k ThemeKeys) ThemeKeys { k.Dark = slug; return k })
	return err
}
