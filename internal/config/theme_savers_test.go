// White-box: "one atomic write per save" is not observable from the
// filesystem, so it is counted at the file's Write.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/fileutil"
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

func TestSaveTheme_ClearsBothSlots(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{
			name:    "a file holding the adaptive pair",
			content: `{"resume_mode":"eager","theme_light":"tokyo-night-day","theme_dark":"tokyo-night"}`,
		},
		{
			name:    "a hand-edited file holding a constant and both slots",
			content: `{"theme":"gruvbox","theme_light":"tokyo-night-day","theme_dark":"tokyo-night"}`,
		},
		{
			name:    "a file holding only one slot",
			content: `{"theme_dark":"tokyo-night"}`,
		},
		{
			name:    "a file holding a constant alone",
			content: `{"theme":"gruvbox"}`,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := seedConfigFile(t, c.content)
			store := NewStore(path)

			if err := store.SaveTheme("nord"); err != nil {
				t.Fatalf("unexpected SaveTheme error: %v", err)
			}

			decoded := decodeWritten(t, path)
			assertWrittenValue(t, decoded, "theme", "nord")
			assertKeysAbsent(t, decoded, "theme_light", "theme_dark")
		})
	}
}

func TestSaveThemeSlot_ClearsConstant(t *testing.T) {
	path := seedConfigFile(t, `{"theme":"gruvbox","theme_light":"tokyo-night-day"}`)
	store := NewStore(path)

	if err := store.SaveThemeSlot("nord", SlotDark); err != nil {
		t.Fatalf("unexpected SaveThemeSlot error: %v", err)
	}

	decoded := decodeWritten(t, path)
	assertWrittenValue(t, decoded, "theme_dark", "nord")
	assertWrittenValue(t, decoded, "theme_light", "tokyo-night-day")
	assertKeysAbsent(t, decoded, "theme")
}

func TestSaveThemeSlot_OtherSlotUnaffected(t *testing.T) {
	cases := []struct {
		name      string
		slot      ThemeSlot
		wantKey   string
		otherKey  string
		otherWant string
	}{
		{
			name:      "assigning dark leaves light exactly as it was",
			slot:      SlotDark,
			wantKey:   "theme_dark",
			otherKey:  "theme_light",
			otherWant: "tokyo-night-day",
		},
		{
			name:      "assigning light leaves dark exactly as it was",
			slot:      SlotLight,
			wantKey:   "theme_light",
			otherKey:  "theme_dark",
			otherWant: "tokyo-night",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := seedConfigFile(t, `{"theme_light":"tokyo-night-day","theme_dark":"tokyo-night"}`)
			store := NewStore(path)

			if err := store.SaveThemeSlot("nord", c.slot); err != nil {
				t.Fatalf("unexpected SaveThemeSlot error: %v", err)
			}

			decoded := decodeWritten(t, path)
			assertWrittenValue(t, decoded, c.wantKey, "nord")
			assertWrittenValue(t, decoded, c.otherKey, c.otherWant)
		})
	}
}

func TestSaveThemeSlot_LightThenDarkYieldsBoth(t *testing.T) {
	path := seedConfigFile(t, `{"resume_mode":"eager","theme":"gruvbox"}`)
	store := NewStore(path)

	if err := store.SaveThemeSlot("nord", SlotLight); err != nil {
		t.Fatalf("unexpected SaveThemeSlot(light) error: %v", err)
	}
	if err := store.SaveThemeSlot("nord", SlotDark); err != nil {
		t.Fatalf("unexpected SaveThemeSlot(dark) error: %v", err)
	}

	decoded := decodeWritten(t, path)
	assertWrittenValue(t, decoded, "theme_light", "nord")
	assertWrittenValue(t, decoded, "theme_dark", "nord")
	assertKeysAbsent(t, decoded, "theme")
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

// Covers both savers despite the name; a second write leaves no trace on the
// filesystem, so the count is taken at the seam.
func TestSaveTheme_SingleAtomicWrite(t *testing.T) {
	for _, c := range themeSaverCases() {
		t.Run(c.name, func(t *testing.T) {
			path := seedConfigFile(t, `{"resume_mode":"eager","theme":"gruvbox","theme_light":"tokyo-night-day","theme_dark":"tokyo-night"}`)
			store := NewStore(path)
			commits := recordWrites(store)

			if err := c.save(store, "nord"); err != nil {
				t.Fatalf("unexpected save error: %v", err)
			}

			made := commits()
			if len(made) != 1 {
				t.Fatalf("the file was written %d times, want exactly 1 — the commit and its clear must land together", len(made))
			}

			var committed map[string]any
			if err := json.Unmarshal(made[0], &committed); err != nil {
				t.Fatalf("the committed bytes are not valid JSON (%q): %v", made[0], err)
			}
			assertWrittenValue(t, committed, c.writtenKey, "nord")
			assertKeysAbsent(t, committed, c.clearedKeys...)
		})
	}
}

func TestThemeSavers_PreserveUnrelatedFields(t *testing.T) {
	const seeded = `{"resume_mode":"eager","theme_light":"tokyo-night-day"}`

	for _, c := range themeSaverCases() {
		t.Run(c.name, func(t *testing.T) {
			path := seedConfigFile(t, seeded)

			if err := c.save(NewStore(path), "nord"); err != nil {
				t.Fatalf("unexpected save error: %v", err)
			}

			decoded := decodeWritten(t, path)
			assertWrittenValue(t, decoded, "resume_mode", "eager")
		})
	}
}

// The rendered content differs from the bare resume_mode seed only in the given stale
// keys, so byte comparisons isolate the clear.
func seedWithStaleKeys(t *testing.T, keys []string) string {
	t.Helper()

	content := map[string]string{"resume_mode": "eager"}
	for _, key := range keys {
		content[key] = "gruvbox"
	}

	encoded, err := json.Marshal(content)
	if err != nil {
		t.Fatalf("failed to marshal test content: %v", err)
	}
	return string(encoded)
}

func TestThemeSavers_ClearedKeysAreAbsent(t *testing.T) {
	t.Run("a cleared key is omitted, never written as an empty string", func(t *testing.T) {
		for _, c := range themeSaverCases() {
			t.Run(c.name, func(t *testing.T) {
				path := seedConfigFile(t, `{"theme":"gruvbox","theme_light":"tokyo-night-day","theme_dark":"tokyo-night"}`)

				if err := c.save(NewStore(path), "nord"); err != nil {
					t.Fatalf("unexpected save error: %v", err)
				}

				assertKeysAbsent(t, decodeWritten(t, path), c.clearedKeys...)

			})
		}
	})

	t.Run("clearing an already-absent key is not an error and lands the same bytes", func(t *testing.T) {
		for _, c := range themeSaverCases() {
			t.Run(c.name, func(t *testing.T) {
				nothingToClear := seedConfigFile(t, `{"resume_mode":"eager"}`)
				somethingToClear := seedConfigFile(t, seedWithStaleKeys(t, c.clearedKeys))

				for _, path := range []string{nothingToClear, somethingToClear} {
					if err := c.save(NewStore(path), "nord"); err != nil {
						t.Fatalf("unexpected save error: %v", err)
					}
				}

				assertWrittenValue(t, decodeWritten(t, nothingToClear), c.writtenKey, "nord")

				got, want := readRaw(t, nothingToClear), readRaw(t, somethingToClear)
				if !bytes.Equal(got, want) {
					t.Errorf("clearing absent keys wrote %q, want %q — byte-identical to clearing present ones", got, want)
				}
			})
		}
	})
}

func TestThemeSavers_RepeatedCommitIsByteIdentical(t *testing.T) {
	for _, c := range themeSaverCases() {
		t.Run(c.name, func(t *testing.T) {
			path := seedConfigFile(t, `{"resume_mode":"eager","theme":"gruvbox","theme_light":"tokyo-night-day"}`)
			store := NewStore(path)

			var first []byte
			for i := range 3 {
				if err := c.save(store, "nord"); err != nil {
					t.Fatalf("unexpected save error on commit %d: %v", i+1, err)
				}

				data := readRaw(t, path)
				if i == 0 {
					first = data
					continue
				}
				if !bytes.Equal(data, first) {
					t.Fatalf("commit %d rewrote the file: got %q, want %q byte-identical", i+1, data, first)
				}
			}
		})
	}
}

func TestThemeSavers_InheritWritePathRules(t *testing.T) {
	t.Run("create-on-absent", func(t *testing.T) {
		for _, c := range themeSaverCases() {
			t.Run(c.name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "sub", "config.json")

				if err := c.save(NewStore(path), "nord"); err != nil {
					t.Fatalf("unexpected save error: %v", err)
				}

				assertWrittenValue(t, decodeWritten(t, path), c.writtenKey, "nord")
				assertNoTempFiles(t, filepath.Dir(path))
			})
		}
	})

	t.Run("abort-on-undecodable", func(t *testing.T) {
		for _, saver := range themeSaverCases() {
			t.Run(saver.name, func(t *testing.T) {
				for _, c := range undecodableConfigCases() {
					t.Run(c.name, func(t *testing.T) {
						path := seedConfigFile(t, c.content)
						before := readRaw(t, path)

						err := saver.save(NewStore(path), "nord")
						if err == nil {
							t.Fatalf("save returned nil, want an abort error")
						}
						c.assertErr(t, err)

						assertUntouched(t, path, before)
					})
				}
			})
		}
	})
}

func TestThemeSavers_RMWDoesNotLoseAnotherWritersField(t *testing.T) {
	for _, c := range themeSaverCases() {
		t.Run(c.name, func(t *testing.T) {
			path := seedConfigFile(t, `{"resume_mode":"eager"}`)

			instanceA := NewStore(path)
			if _, err := instanceA.LoadThemeKeys(); err != nil {
				t.Fatalf("unexpected load error: %v", err)
			}
			if err := os.WriteFile(path, []byte(`{"resume_mode":"lazy"}`), 0o644); err != nil {
				t.Fatalf("edit the file from outside: %v", err)
			}
			if err := c.save(instanceA, "nord"); err != nil {
				t.Fatalf("unexpected save error: %v", err)
			}

			decoded := decodeWritten(t, path)
			assertWrittenValue(t, decoded, c.writtenKey, "nord")
			assertWrittenValue(t, decoded, "resume_mode", "lazy")
		})
	}
}

// A person keeps this file in their dotfiles, so a theme saved is one line of its diff:
// everything else, members Portal doesn't know among it, is theirs byte for byte.
func TestThemeSavers_ChangeOneLineOfAHandFormattedFile(t *testing.T) {
	const above = "{\r\n\t\"$schema\" : \"mine\",\r\n\r\n\t\"keys\": { \"kill\":[],  \"detach\": \"alt+<\" },\r\n"
	const below = "\r\n\t\"agents\": [ {\"name\": \"scribe\", \"run\": \"scribe --theme \\\"theme\\\"\", \"mine\": 2.50} ],\r\n\t\"RESUME_MODE\": \"eager\"}"

	for _, c := range themeSaverCases() {
		for _, before := range append([]string{c.writtenKey}, c.clearedKeys[:1]...) {
			t.Run(c.name+" over "+before, func(t *testing.T) {
				path := seedConfigFile(t, above+"\t\""+before+"\" :  \"gruvbox\","+below)

				if err := c.save(NewStore(path), "nord"); err != nil {
					t.Fatalf("unexpected save error: %v", err)
				}

				if got, want := string(readRaw(t, path)), above+"\t\""+c.writtenKey+"\" :  \"nord\","+below; got != want {
					t.Errorf("config.json is\n%q, want\n%q", got, want)
				}
			})
		}
	}
}

// One of the three of a type no load takes would keep the others from being read.
func TestThemeSavers_ASavedThemeIsReadWhateverTheThreeHeld(t *testing.T) {
	for _, c := range themeSaverCases() {
		t.Run(c.name, func(t *testing.T) {
			store := NewStore(seedConfigFile(t, `{"theme":1,"theme_light":2,"theme_dark":[3],"resume_mode":"eager"}`))

			if err := c.save(store, "nord"); err != nil {
				t.Fatalf("unexpected save error: %v", err)
			}

			keys, err := store.LoadThemeKeys()
			want := map[string]ThemeKeys{"theme": {Theme: "nord"}, "theme_light": {Light: "nord"}, "theme_dark": {Dark: "nord"}}[c.writtenKey]
			if err != nil || keys != want {
				t.Errorf("LoadThemeKeys = %+v, %v, want %+v", keys, err, want)
			}
		})
	}
}

func TestSaveThemeSlot_InvalidSlotWritesNothing(t *testing.T) {
	cases := []struct {
		name    string
		slot    ThemeSlot
		wantErr string
	}{
		{name: "the zero value", slot: ThemeSlot(0), wantErr: "config: invalid theme slot 0"},
		{name: "one past the pair", slot: ThemeSlot(3), wantErr: "config: invalid theme slot 3"},
		{name: "a negative value", slot: ThemeSlot(-1), wantErr: "config: invalid theme slot -1"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Run("a present file is left byte-identical", func(t *testing.T) {
				path := seedConfigFile(t, `{"resume_mode":"eager","theme":"gruvbox"}`)
				before := readRaw(t, path)

				err := NewStore(path).SaveThemeSlot("nord", c.slot)
				if err == nil {
					t.Fatalf("SaveThemeSlot returned nil, want an error naming the invalid slot")
				}
				if err.Error() != c.wantErr {
					t.Errorf("error = %q, want %q", err, c.wantErr)
				}

				assertUntouched(t, path, before)
			})

			t.Run("an absent file is not created", func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "config.json")

				if err := NewStore(path).SaveThemeSlot("nord", c.slot); err == nil {
					t.Fatalf("SaveThemeSlot returned nil, want an error naming the invalid slot")
				}

				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("os.Stat error = %v, want the file still absent", err)
				}
				assertNoTempFiles(t, dir)
			})
		})
	}
}

func TestThemeSavers_NoSlugKnowledge(t *testing.T) {
	slugs := []struct {
		name string
		raw  string
	}{
		{name: "path traversal", raw: "../evil"},
		{name: "uppercase", raw: "Nord"},
		{name: "leading space", raw: "  nord"},
		{name: "embedded tab", raw: "no\trd"},
	}

	for _, c := range themeSaverCases() {
		for _, slug := range slugs {
			t.Run(c.name+" "+slug.name, func(t *testing.T) {
				path := seedConfigFile(t, `{"resume_mode":"eager"}`)

				if err := c.save(NewStore(path), slug.raw); err != nil {
					t.Fatalf("unexpected save error: %v", err)
				}

				assertWrittenValue(t, decodeWritten(t, path), c.writtenKey, slug.raw)
			})
		}
	}
}

type themeSaverCase struct {
	name        string
	writtenKey  string
	clearedKeys []string
	save        func(store *Store, slug string) error
}

func themeSaverCases() []themeSaverCase {
	return []themeSaverCase{
		{
			name:        "SaveTheme",
			writtenKey:  "theme",
			clearedKeys: []string{"theme_light", "theme_dark"},
			save:        func(store *Store, slug string) error { return store.SaveTheme(slug) },
		},
		{
			name:        "SaveThemeSlot light",
			writtenKey:  "theme_light",
			clearedKeys: []string{"theme"},
			save:        func(store *Store, slug string) error { return store.SaveThemeSlot(slug, SlotLight) },
		},
		{
			name:        "SaveThemeSlot dark",
			writtenKey:  "theme_dark",
			clearedKeys: []string{"theme"},
			save:        func(store *Store, slug string) error { return store.SaveThemeSlot(slug, SlotDark) },
		},
	}
}
