package prefs_test

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/themetest"
)

func loadAgents(t *testing.T, agents string) ([]prefs.Agent, []string) {
	t.Helper()
	got, leftOut, err := prefs.NewStore(writePrefsFile(t, `{"theme":"nord","agents":`+agents+`}`)).LoadAgents()
	if err != nil {
		t.Fatalf("LoadAgents of %s: %v", agents, err)
	}
	return got, leftOut
}

func TestLoadAgentsKeepsWhatIsListedInItsOrder(t *testing.T) {
	got, leftOut := loadAgents(t, `[{"name":"scribe","run":"scribe --name \"$(portal current)\""},{"run":" mason ","name":" Mason ","colour":"red"},{"name":"scribe","run":"s2"}]`)
	want := []prefs.Agent{{Name: "scribe", Run: `scribe --name "$(portal current)"`}, {Name: " Mason ", Run: " mason "}, {Name: "scribe", Run: "s2"}}
	if !slices.Equal(got, want) || leftOut != nil {
		t.Errorf("LoadAgents = %q, left out %q, want %q", got, leftOut, want)
	}
}

// Each entry stands or falls alone, and what is said of one left out quotes none of it.
func TestLoadAgentsLeavesOutWhatCannotBeUsed(t *testing.T) {
	const name, run = "entry 2 has no usable name, so it is left out", "entry 2 has no usable run, so it is left out"
	for entry, why := range map[string]string{
		`{"run":"hush"}`:                            name,
		`{"name":"","run":"hush"}`:                  name,
		`{"name":" \t","run":"hush"}`:               name,
		`{"name":"\u200b\u202e","run":"hush"}`:      name,
		`{"name":42,"run":"hush"}`:                  name,
		`{"name":["hush"],"run":"hush"}`:            name,
		`{"name":1e999,"run":"hush"}`:               name,
		`{"name":null,"run":"hush"}`:                name,
		"{\"name\":\"hu\xffsh\",\"run\":\"hush\"}":  name,
		`{"name":"\ud83dhush","run":"hush"}`:        name,
		`{"name":"\u200d","run":"hush"}`:            name,
		"{\"name\":\"hush\",\"run\":\"hush \xff\"}": run,
		`{"name":"hush","run":"hush \ud83d"}`:       run,
		`{"name":"hush","run":"\ude00\ud83d"}`:      run,
		`{"name":"hush","run":"\ud83d\u0041"}`:      run,
		`{"name":"hush","run":"\ud83d\\ude00"}`:     run,
		`null`:                                      name,
		`{"name":"hush"}`:                           run,
		`{"name":"hush","run":""}`:                  run,
		`{"name":"hush","run":" \n "}`:              run,
		`{"name":"hush","run":["hush"]}`:            run,
		`{"name":"hush","run":{"hush":1}}`:          run,
		`"hush"`:                                    "entry 2 is not an object, so it is left out",
		`["hush"]`:                                  "entry 2 is not an object, so it is left out",
		`7`:                                         "entry 2 is not an object, so it is left out",
	} {
		got, leftOut := loadAgents(t, `[{"name":"a","run":"a"},`+entry+`,{"name":"b","run":"b"}]`)
		if want := []prefs.Agent{{Name: "a", Run: "a"}, {Name: "b", Run: "b"}}; !slices.Equal(got, want) || !slices.Equal(leftOut, []string{why}) {
			t.Errorf("with %s LoadAgents = %q, left out %q, want %q and %q", entry, got, leftOut, want, why)
		}
	}
}

// What is written whole is read as it is written, however it is escaped, a name of one
// icon among it.
func TestLoadAgentsReadsWhatIsWrittenWhole(t *testing.T) {
	for written, want := range map[string]string{
		"\uf415":            "\uf415",
		`\uF415`:            "\uf415",
		`\ud83d\uDE00 grin`: "\U0001F600 grin",
		`a\\ud83d`:          `a\ud83d`,
		`\ufffd`:            "\ufffd",
		"\ufffd":            "\ufffd",
		`say \"\u0041\"`:    `say "A"`,
	} {
		got, leftOut := loadAgents(t, `[{"name":"`+written+`","run":"`+written+`"}]`)
		if !slices.Equal(got, []prefs.Agent{{Name: want, Run: want}}) || leftOut != nil {
			t.Errorf("%q: LoadAgents = %q, left out %q, want %q", written, got, leftOut, want)
		}
	}
}

func TestLoadAgentsOfNoList(t *testing.T) {
	for _, value := range []string{`{"name":"hush","run":"hush"}`, `"hush"`, `4`, `true`} {
		if got, leftOut := loadAgents(t, value); got != nil || !slices.Equal(leftOut, []string{"the setting is not a list, so there are none"}) {
			t.Errorf("agents %s: LoadAgents = %q, left out %q, want none, and why", value, got, leftOut)
		}
	}
	for _, value := range []string{`[]`, `null`} {
		if got, leftOut := loadAgents(t, value); len(got) != 0 || leftOut != nil {
			t.Errorf("agents %s: LoadAgents = %q, left out %q, want none and nothing said", value, got, leftOut)
		}
	}
	if got, leftOut, err := prefs.NewStore(writePrefsFile(t, `{"theme":"nord"}`)).LoadAgents(); got != nil || leftOut != nil || err != nil {
		t.Errorf("with no agents set LoadAgents = %q, %q, %v", got, leftOut, err)
	}
}

func TestLoadAgentsOfAFileThatCannotBeRead(t *testing.T) {
	for content, want := range map[string]error{
		`{"agents":[{"name":"a","run":"hush`:   prefs.ErrInvalidJSON,
		`{"agents":[{"name":"a","run":hush}]}`: prefs.ErrInvalidJSON,
		`["hush"]`:                             prefs.ErrNotObject,
		`4711`:                                 prefs.ErrNotObject,
	} {
		got, leftOut, err := prefs.NewStore(writePrefsFile(t, content)).LoadAgents()
		if !errors.Is(err, want) || got != nil || leftOut != nil {
			t.Errorf("%s: LoadAgents = %q, %q, %v, want an error wrapping %q", content, got, leftOut, err, want)
		} else if said := err.Error(); !strings.HasSuffix(said, "prefs.json is "+want.Error()) {
			t.Errorf("%s: the error says %q, want which it is and no more", content, said)
		}
	}
	path := writePrefsFile(t, `{"agents":[]}`)
	if err := themetest.DenyRead(t, path); err == nil {
		t.Skip("prefs.json stayed readable at mode 0000 (running as root?)")
	}
	if _, _, err := prefs.NewStore(path).LoadAgents(); err == nil {
		t.Error("LoadAgents of an unreadable file gave no error")
	}
}

// No value of agents costs another setting, on the reads or the writes, and each is
// kept through every write of another as it was written.
func TestNoAgentsValueCostsAnotherSettingNorIsLostToOne(t *testing.T) {
	values := []string{
		`[{"run":"a <&> b","name":"second","colour":2.50},{"name":"first"},7,null]`,
		`{"not":"a list"}`, `"text"`, `12.0`, `true`, `[]`,
	}
	writes := map[string]func(*prefs.Store) error{
		"the order":    func(s *prefs.Store) error { return s.Save(prefs.ModeByState) },
		"the theme":    func(s *prefs.Store) error { return s.SaveTheme("nord-wave") },
		"a theme slot": func(s *prefs.Store) error { return s.SaveThemeSlot("nord", prefs.SlotDark) },
		"the preview":  func(s *prefs.Store) error { return s.SavePreviewOpen(true) },
		"what's folded": func(s *prefs.Store) error {
			return s.ChangeFolds(func(prefs.Folds) prefs.Folds { return prefs.Folds{Folded: []string{"harbour"}} })
		},
	}
	for _, value := range values {
		content := `{"session_list_mode":"by-group","theme":"nord","keys":{"kill":"alt+x"},"agents":` + value + `}`
		store := prefs.NewStore(writePrefsFile(t, content))
		if mode, err := store.Load(); mode != prefs.ModeByGroup || err != nil {
			t.Errorf("agents %s: Load = %v, %v, want by group", value, mode, err)
		}
		if theme, err := store.LoadThemeKeys(); theme.Theme != "nord" || err != nil {
			t.Errorf("agents %s: LoadThemeKeys = %+v, %v, want nord", value, theme, err)
		}
		if keys, err := store.LoadKeys(); string(keys) != `{"kill":"alt+x"}` || err != nil {
			t.Errorf("agents %s: LoadKeys = %s, %v", value, keys, err)
		}
		for name, write := range writes {
			path := writePrefsFile(t, content)
			if err := write(prefs.NewStore(path)); err != nil {
				t.Errorf("agents %s: a write of %s: %v", value, name, err)
			}
			if got := rawValue(t, path, "agents"); got != value {
				t.Errorf("after a write of %s agents is %s, want %s", name, got, value)
			}
		}
	}
}

func TestAWrongTypedSettingCostsNoAgents(t *testing.T) {
	got, _, err := prefs.NewStore(writePrefsFile(t, `{"theme":42,"agents":[{"name":"a","run":"a"}]}`)).LoadAgents()
	if want := []prefs.Agent{{Name: "a", Run: "a"}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("LoadAgents = %q, %v, want %q", got, err, want)
	}
}

// rawValue is what the prefs.json at path has under key, but for its whitespace.
func rawValue(t *testing.T, path, key string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f map[string]json.RawMessage
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("prefs.json is not valid JSON: %v\n%s", err, data)
	}
	return compacted(t, f[key])
}
