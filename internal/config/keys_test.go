package config_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/jsonfile"
	"github.com/leeovery/portal/internal/themetest"
)

func TestLoadKeys(t *testing.T) {
	t.Run("it returns the keys object verbatim", func(t *testing.T) {
		store := config.NewStore(writeConfigFile(t, `{"keys":{"detach":42, "zz":[1]}}`))
		got, err := store.LoadKeys()
		if err != nil {
			t.Fatalf("LoadKeys error = %v; want nil", err)
		}
		if want := `{"detach":42, "zz":[1]}`; string(got) != want {
			t.Errorf("LoadKeys = %s; want %s", got, want)
		}
	})

	t.Run("it returns nothing when config.json sets no keys", func(t *testing.T) {
		got, err := config.NewStore(writeConfigFile(t, `{"theme":"nord"}`)).LoadKeys()
		if err != nil || got != nil {
			t.Errorf("LoadKeys = (%s, %v); want (nil, nil)", got, err)
		}
	})

	t.Run("it returns nothing for an absent file", func(t *testing.T) {
		got, err := config.NewStore(t.TempDir() + "/config.json").LoadKeys()
		if err != nil || got != nil {
			t.Errorf("LoadKeys = (%s, %v); want (nil, nil)", got, err)
		}
	})

	t.Run("it still reads the keys beside a wrong-typed field", func(t *testing.T) {
		got, err := config.NewStore(writeConfigFile(t, `{"theme":42,"keys":{"kill":"alt+x"}}`)).LoadKeys()
		if err != nil || string(got) != `{"kill":"alt+x"}` {
			t.Errorf("LoadKeys = (%s, %v); want the keys object and no error", got, err)
		}
	})

	t.Run("it reports a config.json that does not decode, saying how", func(t *testing.T) {
		for _, tc := range []struct {
			content string
			want    error
		}{
			{`{"keys":{"detach":"alt+x"}`, jsonfile.ErrInvalidJSON},
			{`{"keys":{"detach":"alt+x"},"agents":[{"name":"a","run":hush}]}`, jsonfile.ErrInvalidJSON},
			{`not json`, jsonfile.ErrInvalidJSON},
			{`[]`, jsonfile.ErrNotObject},
			{`5`, jsonfile.ErrNotObject},
			{`"x"`, jsonfile.ErrNotObject},
		} {
			got, err := config.NewStore(writeConfigFile(t, tc.content)).LoadKeys()
			if !errors.Is(err, tc.want) || got != nil {
				t.Errorf("%s: LoadKeys = (%s, %v); want (nil, an error wrapping %q)", tc.content, got, err, tc.want)
			} else if said := err.Error(); !strings.HasSuffix(said, "config.json is "+tc.want.Error()) {
				t.Errorf("%s: the error says %q, want which it is and no more", tc.content, said)
			}
		}
	})

	t.Run("it returns a read error, which is neither", func(t *testing.T) {
		path := writeConfigFile(t, `{"keys":{}}`)
		if err := themetest.DenyRead(t, path); err == nil {
			t.Skip("config.json stayed readable at mode 0000 (running as root?)")
		}
		_, err := config.NewStore(path).LoadKeys()
		if err == nil || errors.Is(err, jsonfile.ErrInvalidJSON) || errors.Is(err, jsonfile.ErrNotObject) {
			t.Errorf("LoadKeys error = %v; want the read error", err)
		}
	})
}

// keysValue returns the keys value in a config.json, compacted: what the file
// says, whatever its whitespace.
func keysValue(t *testing.T, data []byte) string {
	t.Helper()
	var f map[string]json.RawMessage
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("config file is not valid JSON (%q): %v", data, err)
	}
	return compacted(t, f["keys"])
}

func compacted(t *testing.T, value json.RawMessage) string {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, value); err != nil {
		t.Fatalf("compact %q: %v", value, err)
	}
	return buf.String()
}

func TestKeysSurviveOtherWrites(t *testing.T) {
	t.Run("an invalid value and an unknown entry keep their meaning through a theme write", func(t *testing.T) {
		// Written by hand: compacted, entries unsorted, a number with a
		// trailing zero, and the characters an HTML-escaping encoder rewrites.
		const content = `{"theme":"dracula","keys":{"kill":"alt+<&>","unknown":{"nested":[1, 2.50]},"detach":42}}`
		path := writeConfigFile(t, content)
		if err := config.NewStore(path).SaveTheme("nord"); err != nil {
			t.Fatalf("SaveTheme error = %v", err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config file: %v", err)
		}
		if got, want := keysValue(t, got), keysValue(t, []byte(content)); got != want {
			t.Errorf("keys after a theme write = %s; want %s", got, want)
		}
		assertConfigValue(t, decodeConfigFile(t, path), "theme", "nord")
	})

	t.Run("no keys object is written when there was none", func(t *testing.T) {
		path := writeConfigFile(t, `{"theme":"dracula"}`)
		if err := config.NewStore(path).SaveTheme("nord"); err != nil {
			t.Fatalf("SaveTheme error = %v", err)
		}
		if _, ok := decodeConfigFile(t, path)["keys"]; ok {
			t.Error("a theme write added a keys object")
		}
	})
}
