package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/tui"
)

type fakeModePersister struct {
	calls int
	last  prefs.SessionListMode
}

func (f *fakeModePersister) Save(mode prefs.SessionListMode) error {
	f.calls++
	f.last = mode
	return nil
}

var keyS = tea.KeyPressMsg{Code: 's', Text: "s"}

// orderShown is the order m's header has in use, read without colour, where its
// brackets tell it.
func orderShown(t *testing.T, deps tui.Deps, keys ...tea.KeyPressMsg) string {
	t.Helper()
	deps.NoColor = true
	var m tea.Model = buildTUIModel(deps, pickerLanding{}, nil)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	for _, key := range keys {
		m, _ = m.Update(key)
	}
	_, after, _ := strings.Cut(ansi.Strip(m.View().Content), "[")
	order, _, _ := strings.Cut(after, "]")
	return order
}

func TestBuildTUIModel_InjectsInitialMode(t *testing.T) {
	for mode, want := range map[prefs.SessionListMode]string{
		prefs.ModeAll: "all", prefs.ModeByState: "by state", prefs.ModeByGroup: "by group", prefs.ModeMostRecent: "most recent",
	} {
		deps := testPickerDeps()
		deps.InitialMode = mode
		if got := orderShown(t, deps); got != want {
			t.Errorf("opened %q the header has %q in use, want %q", mode, got, want)
		}
	}
}

func TestBuildTUIModel_InjectsPersister(t *testing.T) {
	persister := &fakeModePersister{}
	deps := testPickerDeps()
	deps.ModePersister = persister
	if got := orderShown(t, deps, keyS); got != "by state" || persister.calls != 1 || persister.last != prefs.ModeByState {
		t.Errorf("s shows %q and kept %q in %d writes, want by state kept once", got, persister.last, persister.calls)
	}

	deps.ModePersister = nil
	if got := orderShown(t, deps, keyS); got != "by state" {
		t.Errorf("with nowhere to keep it, s shows %q, want by state", got)
	}
}

// An empty content string leaves the file absent, simulating a first-ever
// launch.
func setPrefsFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "prefs.json")
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write prefs file: %v", err)
		}
	}
	t.Setenv("PORTAL_PREFS_FILE", path)
	return path
}

// loadInitialModeForTest is the prefs read runPicker makes as it builds the
// picker: any failure is the default order.
func loadInitialModeForTest(t *testing.T) prefs.SessionListMode {
	t.Helper()
	load, err := loadPrefsStore()
	if err != nil || load.Store == nil {
		return prefs.ModeAll
	}
	mode, _ := load.Store.Load()
	return mode
}

func TestOpenTUI_InitialModeFromPrefs(t *testing.T) {
	for name, tt := range map[string]struct {
		file string
		want prefs.SessionListMode
	}{
		"no prefs file":                   {"", prefs.ModeAll},
		"an order kept":                   {`{"session_list_mode":"most-recent"}`, prefs.ModeMostRecent},
		"an order Portal no longer has":   {`{"session_list_mode":"by-project"}`, prefs.ModeAll},
		"a file that doesn't read as one": {"{ this is not json", prefs.ModeAll},
	} {
		t.Run(name, func(t *testing.T) {
			setPrefsFile(t, tt.file)
			if got := loadInitialModeForTest(t); got != tt.want {
				t.Errorf("the picker opens %q, want %q", got, tt.want)
			}
		})
	}

	t.Run("an order stepped to is the one opened next", func(t *testing.T) {
		setPrefsFile(t, "")
		load, err := loadPrefsStore()
		if err != nil {
			t.Fatalf("loadPrefsStore: %v", err)
		}
		deps := testPickerDeps()
		deps.InitialMode, deps.ModePersister = loadInitialModeForTest(t), load.Store
		orderShown(t, deps, keyS)
		if got := loadInitialModeForTest(t); got != prefs.ModeByState {
			t.Errorf("the picker opens %q next, want by state", got)
		}
	})
}
