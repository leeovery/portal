package prefs_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/leeovery/portal/internal/prefs"
)

func writtenPrefs(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "prefs.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFoldsRoundTripBesideEveryOtherKey(t *testing.T) {
	path := writtenPrefs(t, `{"session_list_mode":"by-group","theme":"nord"}`)
	store := prefs.NewStore(path)
	want := prefs.Folds{Folded: []string{"harbour"}, States: []string{"asleep", "finished"}}

	if err := store.ChangeFolds(func(prefs.Folds) prefs.Folds { return want }); err != nil {
		t.Fatalf("ChangeFolds: %v", err)
	}

	if got, err := store.LoadFolds(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("LoadFolds = %+v, %v, want %+v", got, err, want)
	}
	if mode, err := store.Load(); err != nil || mode != prefs.ModeByGroup {
		t.Errorf("Load after ChangeFolds = %v, %v, want by group", mode, err)
	}
	if keys, err := store.LoadThemeKeys(); err != nil || keys.Theme != "nord" {
		t.Errorf("LoadThemeKeys after ChangeFolds = %+v, %v, want nord", keys, err)
	}
}

func TestSavingNothingFoldedKeepsNoKey(t *testing.T) {
	path := writtenPrefs(t, `{"folds":{"folded":["harbour"]}}`)
	if err := prefs.NewStore(path).ChangeFolds(func(prefs.Folds) prefs.Folds { return prefs.Folds{} }); err != nil {
		t.Fatalf("ChangeFolds: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "folds") {
		t.Errorf("prefs.json = %s, want no folds key", data)
	}
}

// What an older Portal kept of asleep sessions goes with the next write of anything,
// the groups it had folded staying so.
func TestWhatWasKeptOfAsleepSessionsIsDropped(t *testing.T) {
	for content, want := range map[string]string{
		`{"folds":{"folded":["harbour"],"asleep_open":["orchard"]}}`: `"harbour"`,
		`{"folds":{"asleep_open":["orchard"]}}`:                      "",
	} {
		path := writtenPrefs(t, content)
		store := prefs.NewStore(path)
		if err := store.Save(prefs.ModeByGroup); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if kept := string(data); strings.Contains(kept, "asleep") || strings.Contains(kept, "orchard") ||
			strings.Contains(kept, "folds") != (want != "") || !strings.Contains(kept, want) {
			t.Errorf("%s is kept as %s, want nothing of asleep sessions, and harbour folded where it was", content, kept)
		}
	}
}

func TestAChangeThatChangesNoFoldWritesNothing(t *testing.T) {
	same := func(f prefs.Folds) prefs.Folds { return f }
	const content = `{ "folds": {"folded":["harbour"]} }`
	path := writtenPrefs(t, content)
	if err := prefs.NewStore(path).ChangeFolds(same); err != nil {
		t.Fatalf("ChangeFolds: %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != content {
		t.Errorf("prefs.json = %s, want it as it was", data)
	}

	none := filepath.Join(t.TempDir(), "prefs.json")
	if err := prefs.NewStore(none).ChangeFolds(same); err != nil {
		t.Fatalf("ChangeFolds with no file: %v", err)
	}
	if _, err := os.Stat(none); !os.IsNotExist(err) {
		t.Errorf("prefs.json was made, Stat: %v", err)
	}
}

func TestChangesMadeAtOnceAreAllKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	var under sync.WaitGroup
	var want []string
	for i := range 40 {
		group := fmt.Sprintf("group %02d", i)
		want = append(want, group)
		under.Go(func() {
			err := prefs.NewStore(path).ChangeFolds(func(f prefs.Folds) prefs.Folds {
				f.Folded = append(slices.Clone(f.Folded), group)
				return f
			})
			if err != nil {
				t.Errorf("ChangeFolds: %v", err)
			}
		})
	}
	under.Wait()
	got, err := prefs.NewStore(path).LoadFolds()
	slices.Sort(got.Folded)
	if err != nil || !slices.Equal(got.Folded, want) {
		t.Errorf("kept %q, %v; want all %d", got.Folded, err, len(want))
	}
}

func TestFoldsSurviveTheOtherSavers(t *testing.T) {
	path := writtenPrefs(t, `{"folds":{"folded":["harbour"]}}`)
	store := prefs.NewStore(path)
	if err := store.Save(prefs.ModeMostRecent); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got, err := store.LoadFolds(); err != nil || !reflect.DeepEqual(got.Folded, []string{"harbour"}) {
		t.Errorf("LoadFolds after Save = %+v, %v, want harbour folded", got, err)
	}
}

func TestFoldsOfAnotherShapeReadAsNone(t *testing.T) {
	for _, value := range []string{`7`, `["harbour"]`, `{"folded":"harbour"}`, `null`} {
		t.Run(value, func(t *testing.T) {
			store := prefs.NewStore(writtenPrefs(t, `{"session_list_mode":"by-group","folds":`+value+`}`))
			if got, err := store.LoadFolds(); err != nil || !reflect.DeepEqual(got, prefs.Folds{}) {
				t.Errorf("LoadFolds = %+v, %v, want none", got, err)
			}
			if mode, _ := store.Load(); mode != prefs.ModeByGroup {
				t.Errorf("Load beside it = %v, want by group", mode)
			}
		})
	}
}
