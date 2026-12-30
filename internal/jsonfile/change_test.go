package jsonfile_test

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

type folds struct {
	Folded []string `json:"folded"`
}

func asked(members ...jsonfile.Member) func(held) []jsonfile.Member {
	return func(held) []jsonfile.Member { return members }
}

func TestChangeTouchesOnlyWhatItNames(t *testing.T) {
	nord := jsonfile.Member{Name: "theme", Value: "nord"}
	noTheme, noDark := jsonfile.Member{Name: "theme"}, jsonfile.Member{Name: "theme_dark"}
	harbour := jsonfile.Member{Name: "folds", Value: folds{[]string{"harbour"}}}

	for _, tt := range []struct {
		name     string
		content  string
		members  []jsonfile.Member
		expected string
	}{
		{"a value where it stands", "{\n  \"theme\" :  \"horizon\" ,\n\n  \"keys\": {\"kill\":[ 1,2.50 ]}\n}\n", []jsonfile.Member{nord}, "{\n  \"theme\" :  \"nord\" ,\n\n  \"keys\": {\"kill\":[ 1,2.50 ]}\n}\n"},
		{"a value already there, written another way", `{"theme": "n\u006frd"}`, []jsonfile.Member{nord}, `{"theme": "n\u006frd"}`},
		{"a value holding what the scan stops at", `{"theme":"a\"},{\\","keys":["]}",{"theme":"in"}]}`, []jsonfile.Member{nord}, `{"theme":"nord","keys":["]}",{"theme":"in"}]}`},
		{"characters HTML escapes", `{"theme":"horizon"}`, []jsonfile.Member{{Name: "theme", Value: "<&>"}}, `{"theme":"<&>"}`},
		{"a name in another case", `{"Theme":"horizon"}`, []jsonfile.Member{nord}, `{"Theme":"nord"}`},
		{"a name written in escapes", `{"\u0074heme":"horizon"}`, []jsonfile.Member{nord}, `{"\u0074heme":"nord"}`},
		{"a name only folding matches", `{"` + "\u212aeys" + `":1,"x":2}`, []jsonfile.Member{{Name: "keys"}}, `{"x":2}`},
		{"a member there twice, left once", "{\n  \"theme\": 5,\n  \"keys\": {},\n  \"THEME\": \"horizon\"\n}", []jsonfile.Member{nord}, "{\n  \"keys\": {},\n  \"THEME\": \"nord\"\n}"},
		{"a member there twice, taken out", `{"theme":"a","keys":{},"theme":"b"}`, []jsonfile.Member{noTheme}, `{"keys":{}}`},

		{"an added member under tabs", "{\n\t\"keys\": {}\n}\n", []jsonfile.Member{nord}, "{\n\t\"keys\": {},\n\t\"theme\": \"nord\"\n}\n"},
		{"an added member under four spaces", "{\n    \"keys\": {}\n}\n", []jsonfile.Member{nord}, "{\n    \"keys\": {},\n    \"theme\": \"nord\"\n}\n"},
		{"an added member after a blank line", "{\n  \"a\": 1,\n\n  \"b\": 2\n}\n", []jsonfile.Member{nord}, "{\n  \"a\": 1,\n\n  \"b\": 2,\n  \"theme\": \"nord\"\n}\n"},
		{"an added member with no spaces", `{"a":1,"b":2}`, []jsonfile.Member{nord}, `{"a":1,"b":2,"theme":"nord"}`},
		{"an added member on one line", `{"a": 1}`, []jsonfile.Member{nord}, `{"a": 1, "theme": "nord"}`},
		{"an added member on one spaced line", "{ \"a\": 1 }\n", []jsonfile.Member{nord}, "{ \"a\": 1, \"theme\": \"nord\" }\n"},
		{"an added member with carriage returns", "{\r\n  \"a\": 1\r\n}\r\n", []jsonfile.Member{nord}, "{\r\n  \"a\": 1,\r\n  \"theme\": \"nord\"\r\n}\r\n"},
		{"an added member and no final newline", "{\n  \"a\": 1\n}", []jsonfile.Member{nord}, "{\n  \"a\": 1,\n  \"theme\": \"nord\"\n}"},
		{"an added member in an empty object", "{}", []jsonfile.Member{nord}, "{\n  \"theme\": \"nord\"\n}"},
		{"an added member in an empty object over lines", "{\r\n}\r\n", []jsonfile.Member{nord}, "{\r\n  \"theme\": \"nord\"\r\n}\r\n"},

		{"an object laid out as its file is", "{\n\t\"a\": 1\n}\n", []jsonfile.Member{harbour}, "{\n\t\"a\": 1,\n\t\"folds\": {\n\t\t\"folded\": [\n\t\t\t\"harbour\"\n\t\t]\n\t}\n}\n"},
		{"an object with carriage returns", "{\r\n  \"folds\": 1\r\n}", []jsonfile.Member{harbour}, "{\r\n  \"folds\": {\r\n    \"folded\": [\r\n      \"harbour\"\r\n    ]\r\n  }\r\n}"},
		{"an object on one line", `{"folds":1}`, []jsonfile.Member{harbour}, `{"folds":{"folded":["harbour"]}}`},

		{"the first taken out", "{\n  \"theme\": \"a\",\n  \"keys\": {}\n}\n", []jsonfile.Member{noTheme}, "{\n  \"keys\": {}\n}\n"},
		{"one between taken out", "{\n  \"a\": 1,\n  \"theme\": \"a\",\n  \"b\": 2\n}\n", []jsonfile.Member{noTheme}, "{\n  \"a\": 1,\n  \"b\": 2\n}\n"},
		{"the last taken out", "{\n  \"keys\": {},\n  \"theme\": \"a\"\n}\n", []jsonfile.Member{noTheme}, "{\n  \"keys\": {}\n}\n"},
		{"one of two on a line taken out", "{\n  \"a\": 1, \"theme\": \"a\",\n  \"keys\": {}\n}\n", []jsonfile.Member{noTheme}, "{\n  \"a\": 1,\n  \"keys\": {}\n}\n"},
		{"one of two on a line taken out before a blank one", "{\n  \"a\": 1, \"theme\": \"a\",\n\n  \"keys\": {}\n}\n", []jsonfile.Member{noTheme}, "{\n  \"a\": 1,\n\n  \"keys\": {}\n}\n"},
		{"the first taken out from the brace's line", "{ \"theme\": \"a\",\n  \"keys\": {}\n}\n", []jsonfile.Member{noTheme}, "{\n  \"keys\": {}\n}\n"},
		{"the first of two on a line taken out", "{\n  \"theme\": \"a\", \"b\": 2,\n  \"keys\": {}\n}\n", []jsonfile.Member{noTheme}, "{\n  \"b\": 2,\n  \"keys\": {}\n}\n"},
		{"the first taken out before a blank line", "{\n  \"theme\": \"a\",\n\n  \"keys\": {}\n}\n", []jsonfile.Member{noTheme}, "{\n  \"keys\": {}\n}\n"},
		{"the only one taken out", "{\n  \"theme\": \"a\"\n}\n", []jsonfile.Member{noTheme}, "{}\n"},
		{"one that isn't there taken out", "{ \"keys\" : {} }", []jsonfile.Member{noTheme}, "{ \"keys\" : {} }"},

		{"one of a pair on a line replaced, the other taken out", "{\n  \"theme_light\": \"a\", \"theme_dark\": \"b\",\n\n  \"keys\": {}\n}\n", []jsonfile.Member{nord, {Name: "theme_light"}, noDark}, "{\n  \"theme\": \"nord\",\n\n  \"keys\": {}\n}\n"},
		{"null, as an empty object", " null", []jsonfile.Member{nord}, "{\n  \"theme\": \"nord\"\n}\n"},
		{"one that takes another's place", "{\n  \"theme_dark\": \"a\",\n  \"keys\": {}\n}\n", []jsonfile.Member{nord, noDark}, "{\n  \"theme\": \"nord\",\n  \"keys\": {}\n}\n"},
		{"one that takes the last's place", "{\n  \"keys\": {},\n  \"theme_dark\": \"a\"\n}\n", []jsonfile.Member{noDark, nord}, "{\n  \"keys\": {},\n  \"theme\": \"nord\"\n}\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := seeded(t, tt.content)
			for range 2 {
				if err := fileOf(path).Change(asked(tt.members...)); err != nil {
					t.Fatalf("Change: %v", err)
				}
				got, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != tt.expected {
					t.Fatalf("%q became\n%q, want\n%q", tt.content, got, tt.expected)
				}
			}
		})
	}
}

func TestChangeMakesAnAbsentFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	if err := fileOf(path).Change(asked(jsonfile.Member{Name: "theme"})); err != nil {
		t.Fatalf("Change: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a change of nothing made the file: %v", err)
	}
	if err := fileOf(path).Change(asked(jsonfile.Member{Name: "theme", Value: "nord"})); err != nil {
		t.Fatalf("Change: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "{\n  \"theme\": \"nord\"\n}\n" {
		t.Errorf("the file is %q, %v", got, err)
	}
}

func TestChangeWritesOnceAndOnlyWhatDiffers(t *testing.T) {
	writes := 0
	file := fileOf(seeded(t, `{"theme":"nord","keys":{}}`))
	file.Write = func(string, []byte) error { writes++; return nil }

	if err := file.Change(asked(jsonfile.Member{Name: "theme", Value: "nord"})); err != nil || writes != 0 {
		t.Errorf("a change of nothing: %d writes, %v, want none", writes, err)
	}
	if err := file.Change(asked(jsonfile.Member{Name: "theme", Value: "horizon"}, jsonfile.Member{Name: "keys"})); err != nil || writes != 1 {
		t.Errorf("a change of two members: %d writes, %v, want one", writes, err)
	}
}

func TestChangeOfWhatCannotBeEncodedWritesNothing(t *testing.T) {
	path := seeded(t, `{}`)
	err := fileOf(path).Change(asked(jsonfile.Member{Name: "theme", Value: make(chan int)}))
	if _, ok := errors.AsType[*json.UnsupportedTypeError](err); !ok {
		t.Errorf("Change = %v, want the encoder's error", err)
	}
	if got, _ := os.ReadFile(path); string(got) != `{}` {
		t.Errorf("the file is %q, want it as it was", got)
	}
}

// Whatever a file holds, a change gives it what was asked and costs it nothing else: every
// other member is there in its order, and it, the space and comma ahead of it, and what
// follows the last member are byte for byte as they were. What may change is the theme's
// own members, with what is ahead of each, what is ahead of a member that becomes the
// first, and what is inside an object with no members before or after.
func FuzzChange(f *testing.F) {
	for _, content := range []string{
		`{}`, "{\r\n}\r\n", `{"theme":"a","theme_dark":"b"}`, "{\n\t\"keys\" : [1, {\"theme\": \"\\\"}\"}],\n\n\t\"THEME\": null\n}\n",
		`{"theme":5,"x":-1.5e3,"theme":"a" , "\u0074heme":{}}`, `{"a":true,"a":false}`, "\ufeff{}", `null`, `[]`, "{\"a\":1, \"theme\":2,\n\n\"b\":3 ,\"theme_dark\":4\n,\"c\":5 }", `{"theme_dark":[[]],"` + "\u212a" + `":""}`,
	} {
		f.Add(content, "nord")
		f.Add(content, "")
	}
	f.Fuzz(func(t *testing.T, content, slug string) {
		path := seeded(t, content)
		theme := jsonfile.Member{Name: "theme"}
		if slug != "" {
			theme.Value = slug
		}

		err := fileOf(path).Change(asked(theme, jsonfile.Member{Name: "theme_dark"}))

		got, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		var object map[string]json.RawMessage
		if json.Unmarshal([]byte(content), &object) != nil {
			if err == nil || string(got) != content {
				t.Fatalf("Change of %q = %v, leaving %q, want it refused and untouched", content, err, got)
			}
			return
		}
		if err != nil {
			t.Fatalf("Change of %q: %v", content, err)
		}
		if object == nil {
			// null, which a change takes for an empty object.
			if slug == "" {
				return
			}
			content = "{}\n"
		}

		var after struct {
			Theme     json.RawMessage `json:"theme"`
			ThemeDark json.RawMessage `json:"theme_dark"`
		}
		if err := json.Unmarshal(got, &after); err != nil {
			t.Fatalf("%q became %q, which does not decode: %v", content, got, err)
		}
		var want json.RawMessage
		if slug != "" {
			want, _ = json.Marshal(slug)
		}
		if !alike(after.Theme, want) || after.ThemeDark != nil {
			t.Errorf("%q became %q, its theme %s and theme_dark %s, want %s and none", content, got, after.Theme, after.ThemeDark, want)
		}
		before, tail := membersOf(t, content)
		now, tailNow := membersOf(t, string(got))
		if len(before) > 0 && len(now) > 0 && tailNow != tail {
			t.Errorf("%q became %q, ending %q, want %q", content, got, tailNow, tail)
		}
		others, othersNow := notTheme(before), notTheme(now)
		if len(othersNow) != len(others) {
			t.Fatalf("%q became %q, its other members %+v, want %+v", content, got, othersNow, others)
		}
		for i, was := range others {
			is := othersNow[i]
			if is.text != was.text || (is.ahead != was.ahead && (!is.first || was.first)) {
				t.Errorf("%q became %q, a member there %+v, want %+v", content, got, is, was)
			}
		}
	})
}

func alike(a, b json.RawMessage) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	var x, y string
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && x == y
}

// written is one member as it is written, from its key to the end of its value, and what
// lies between it and the member ahead of it, or the start of the file.
type written struct {
	name, ahead, text string
	first             bool
}

// membersOf is each member of object, and what follows the last, read by the decoder's
// own tokens and not by the code under test.
func membersOf(t *testing.T, object string) (found []written, tail string) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(object))
	if _, err := dec.Token(); err != nil {
		t.Fatalf("read %q: %v", object, err)
	}
	end := 0
	for dec.More() {
		name, err := dec.Token()
		if err != nil {
			t.Fatalf("read %q: %v", object, err)
		}
		afterKey := int(dec.InputOffset())
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			t.Fatalf("read %q: %v", object, err)
		}
		key := end + strings.IndexByte(object[end:], '"')
		colon := len(object[afterKey:]) - len(strings.TrimLeft(object[afterKey:], " \t\r\n:"))
		ahead := object[end:key]
		end = afterKey + colon + len(value)
		found = append(found, written{name: name.(string), ahead: ahead, text: object[key:end], first: len(found) == 0})
	}
	return found, object[end:]
}

func notTheme(members []written) []written {
	return slices.DeleteFunc(slices.Clone(members), func(m written) bool {
		return strings.EqualFold(m.name, "theme") || strings.EqualFold(m.name, "theme_dark")
	})
}
