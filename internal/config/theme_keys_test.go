package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadThemeKeys_DecodesAllThree(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    ThemeKeys
	}{
		{
			name:    "a constant theme alone",
			content: `{"theme":"nord"}`,
			want:    ThemeKeys{Theme: "nord"},
		},
		{
			name:    "the adaptive slots alone",
			content: `{"theme_light":"tokyo-night-day","theme_dark":"tokyo-night"}`,
			want:    ThemeKeys{Light: "tokyo-night-day", Dark: "tokyo-night"},
		},
		{
			name:    "all three beside another setting",
			content: `{"resume_mode":"eager","theme":"nord","theme_light":"tokyo-night-day","theme_dark":"tokyo-night"}`,
			want:    ThemeKeys{Theme: "nord", Light: "tokyo-night-day", Dark: "tokyo-night"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := NewStore(seedConfigFile(t, c.content))

			got, err := store.LoadThemeKeys()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != c.want {
				t.Errorf("theme keys = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestLoadThemeKeys_TolerantDecode(t *testing.T) {
	cases := []struct {
		name    string
		missing bool
		content string
	}{
		{name: "a missing file", missing: true},
		{name: "an empty file", content: ""},
		{name: "corrupt unparseable JSON", content: "{invalid json!!!"},
		{name: "valid JSON carrying none of the three keys", content: `{"resume_mode":"eager"}`},
		{name: "an empty object", content: `{}`},
		{name: "the keys present but empty-string", content: `{"theme":"","theme_light":"","theme_dark":""}`},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "nonexistent", "config.json")
			if !c.missing {
				path = seedConfigFile(t, c.content)
			}
			store := NewStore(path)

			got, err := store.LoadThemeKeys()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != (ThemeKeys{}) {
				t.Errorf("theme keys = %+v, want a zero ThemeKeys", got)
			}
		})
	}
}

func TestLoadThemeKeys_PropagatesReadError(t *testing.T) {
	// A directory at the config path makes os.ReadFile fail with EISDIR.
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatalf("failed to create dir at config path: %v", err)
	}
	store := NewStore(path)

	got, err := store.LoadThemeKeys()
	if err == nil {
		t.Fatalf("expected a read error, got nil")
	}
	if got != (ThemeKeys{}) {
		t.Errorf("theme keys = %+v, want a zero ThemeKeys alongside the error", got)
	}
}

func TestLoadThemeKeys_NoValidationOrNormalisation(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{name: "uppercase", raw: "Nord"},
		{name: "path traversal", raw: "../evil"},
		{name: "leading and trailing space", raw: "  nord "},
		{name: "embedded tab", raw: "no\trd"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			content, err := json.Marshal(map[string]string{
				"theme":       c.raw,
				"theme_light": c.raw,
				"theme_dark":  c.raw,
			})
			if err != nil {
				t.Fatalf("failed to marshal test content: %v", err)
			}
			store := NewStore(seedConfigFile(t, string(content)))

			got, err := store.LoadThemeKeys()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			want := ThemeKeys{Theme: c.raw, Light: c.raw, Dark: c.raw}
			if got != want {
				t.Errorf("theme keys = %+v, want %+v verbatim", got, want)
			}
		})
	}
}
