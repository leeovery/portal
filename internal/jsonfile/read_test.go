package jsonfile_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/jsonfile"
	"github.com/leeovery/portal/internal/themetest"
)

// held is what the tests' files are read into: a member a wrong type costs, and one
// that takes any.
type held struct {
	Theme string          `json:"theme"`
	Keys  json.RawMessage `json:"keys"`
}

func (h held) empty() bool { return h.Theme == "" && h.Keys == nil }

func fileOf(path string) jsonfile.File[held] { return jsonfile.File[held]{Owner: "config", Path: path} }

func seeded(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestBothReadsShareTheReadAndSplitOnTheDecode(t *testing.T) {
	t.Run("an absent file is nothing to both", func(t *testing.T) {
		file := fileOf(filepath.Join(t.TempDir(), "nested", "config.json"))
		tolerant, tolerantErr := file.ReadTolerant()
		strict, strictErr := file.ReadStrict()
		if err := errors.Join(tolerantErr, strictErr); err != nil || !tolerant.empty() || !strict.empty() {
			t.Errorf("absent: tolerant %+v, strict %+v, %v; want nothing and no error", tolerant, strict, err)
		}
	})

	t.Run("an unreadable file fails both, and a change, the same way", func(t *testing.T) {
		path := seeded(t, `{"theme":"nord"}`)
		if err := themetest.DenyRead(t, path); err == nil {
			t.Skip("the file stayed readable at mode 0000 (running as root?)")
		}
		tolerant, tolerantErr := fileOf(path).ReadTolerant()
		strict, strictErr := fileOf(path).ReadStrict()
		changeErr := fileOf(path).Change(func(held) []jsonfile.Member { return []jsonfile.Member{{Name: "theme", Value: "nord"}} })
		for _, err := range []error{tolerantErr, strictErr, changeErr} {
			if !errors.Is(err, os.ErrPermission) {
				t.Errorf("unreadable: tolerant %v, strict %v, change %v, want the permission error from each", tolerantErr, strictErr, changeErr)
				break
			}
		}
		if !tolerant.empty() || !strict.empty() {
			t.Errorf("unreadable: tolerant %+v, strict %+v, want nothing", tolerant, strict)
		}
	})

	t.Run("a member of the wrong type costs the tolerant read everything, and the strict one itself", func(t *testing.T) {
		path := seeded(t, `{"theme":5,"keys":{"kill":"alt+x"}}`)
		if got, err := fileOf(path).ReadTolerant(); err != nil || !got.empty() {
			t.Errorf("ReadTolerant = %+v, %v, want nothing", got, err)
		}
		if got, err := fileOf(path).ReadStrict(); err != nil || got.Theme != "" || string(got.Keys) != `{"kill":"alt+x"}` {
			t.Errorf("ReadStrict = %+v, %v, want the keys alone", got, err)
		}
	})
}

func TestAFileThatDoesNotDecode(t *testing.T) {
	for name, tt := range map[string]struct {
		content string
		want    error
	}{
		"nothing at all":         {``, jsonfile.ErrInvalidJSON},
		"cut short":              {`{"theme":"nord"`, jsonfile.ErrInvalidJSON},
		"a bare word":            {`{"keys":hush}`, jsonfile.ErrInvalidJSON},
		"a comma too many":       {`{"theme":"nord",}`, jsonfile.ErrInvalidJSON},
		"a byte order mark":      {"\ufeff{}", jsonfile.ErrInvalidJSON},
		"two objects":            {`{} {}`, jsonfile.ErrInvalidJSON},
		"a list":                 {`["hush"]`, jsonfile.ErrNotObject},
		"a string":               {`"hush"`, jsonfile.ErrNotObject},
		"a wrong type cut short": {`{"theme":5`, jsonfile.ErrInvalidJSON},
	} {
		t.Run(name, func(t *testing.T) {
			path := seeded(t, tt.content)
			file := fileOf(path)

			if got, err := file.ReadTolerant(); err != nil || !got.empty() {
				t.Errorf("ReadTolerant = %+v, %v, want nothing and no error", got, err)
			}
			_, readErr := file.ReadStrict()
			changeErr := file.Change(func(held) []jsonfile.Member { return []jsonfile.Member{{Name: "theme", Value: "nord"}} })
			unquoted := "config: " + path + " is " + tt.want.Error()
			for _, err := range []error{readErr, changeErr} {
				if !errors.Is(err, tt.want) || !strings.HasPrefix(err.Error(), unquoted+": ") {
					t.Errorf("error = %v, want %s, then the decoder's own words", err, unquoted)
				} else if got := jsonfile.Unquoted(err).Error(); got != unquoted {
					t.Errorf("Unquoted = %q, want %q", got, unquoted)
				}
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != tt.content {
				t.Errorf("the file is %q, %v after a change it refused, want %q", got, err, tt.content)
			}
		})
	}
}

func TestUnquotedLeavesAnyOtherErrorAsItIs(t *testing.T) {
	if got := jsonfile.Unquoted(os.ErrPermission); got != os.ErrPermission {
		t.Errorf("Unquoted = %v, want it as it was", got)
	}
	if got := jsonfile.Unquoted(nil); got != nil {
		t.Errorf("Unquoted(nil) = %v", got)
	}
}
