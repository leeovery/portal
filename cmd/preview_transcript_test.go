package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

var transcriptCreated = time.Date(2026, 11, 7, 9, 30, 0, 0, time.UTC)

// transcriptFile is the scrollback file an entry of name records for the
// creation the tests use.
func transcriptFile(t *testing.T, name string) string {
	t.Helper()
	file, err := state.SessionScrollbackFile(name, transcriptCreated, 4242)
	if err != nil {
		t.Fatalf("scrollback file for %s: %v", name, err)
	}
	return file
}

// writeTranscript writes content to file, relative to the state dir dir.
func writeTranscript(t *testing.T, dir, file, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("make scrollback dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
}

func TestIndexTranscripts_ReadsTheScrollbackFileTheEntryNames(t *testing.T) {
	file := transcriptFile(t, "api-x7Kd9a")
	dir := seedIndex(t, sessionindex.Entry{Name: "api-x7Kd9a", CreatedAt: transcriptCreated, PID: 4242, ScrollbackFile: file})
	writeTranscript(t, dir, file, "$ make\r\nbuilt\r\n")

	got, err := indexTranscripts{dir: dir}.Transcript("api-x7Kd9a")
	if err != nil {
		t.Fatalf("Transcript: %v", err)
	}
	if string(got) != "$ make\r\nbuilt\r\n" {
		t.Errorf("Transcript = %q, want the file the entry names", got)
	}
}

// blankSave is a save of a screen nothing was drawn on, as older versions
// left.
const blankSave = "\x1b[1;1H\x1b[0m\x1b]7;file://example-host/srv/api\x1b\\"

func TestIndexTranscripts_PicksWhatToPreview(t *testing.T) {
	const name = "api-x7Kd9a"
	const transcript, screen = "$ make\r\nbuilt\r\n", "\x1b[?1049hthe editor's last screen"
	foreign, err := state.SessionScreenFile("web-Qm2pLs", transcriptCreated, 4242)
	if err != nil {
		t.Fatal(err)
	}
	own, err := state.SessionScreenFile(name, transcriptCreated, 4242)
	if err != nil {
		t.Fatal(err)
	}
	// saved holds what each file holds; a file it doesn't hold isn't there.
	for desc, tc := range map[string]struct {
		screenFile string
		saved      map[string]string
		want       string
	}{
		"the screen, alone, over the transcript":       {own, map[string]string{transcriptFile(t, name): transcript, own: screen}, screen},
		"the transcript, naming no screen":             {"", map[string]string{transcriptFile(t, name): transcript, own: screen}, transcript},
		"the transcript, the screen not there":         {own, map[string]string{transcriptFile(t, name): transcript}, transcript},
		"the transcript, the screen blank":             {own, map[string]string{transcriptFile(t, name): transcript, own: blankSave}, transcript},
		"the transcript, the screen another session's": {foreign, map[string]string{transcriptFile(t, name): transcript, foreign: screen}, transcript},
		"the screen, the transcript not there":         {own, map[string]string{own: screen}, screen},
		"nothing, neither there":                       {own, nil, ""},
		"nothing, both blank":                          {own, map[string]string{transcriptFile(t, name): blankSave, own: blankSave}, ""},
	} {
		t.Run(desc, func(t *testing.T) {
			dir := seedIndex(t, sessionindex.Entry{Name: name, CreatedAt: transcriptCreated, PID: 4242, ScrollbackFile: transcriptFile(t, name), ScreenFile: tc.screenFile})
			for file, content := range tc.saved {
				writeTranscript(t, dir, file, content)
			}

			got, err := indexTranscripts{dir: dir}.Transcript(name)

			if string(got) != tc.want || (err != nil) != (tc.want == "") {
				t.Errorf("Transcript = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestIndexTranscripts_HasNoneToRead(t *testing.T) {
	file := transcriptFile(t, "api-x7Kd9a")
	foreign := transcriptFile(t, "web-Qm2pLs")
	cases := []struct {
		name    string
		entries []sessionindex.Entry
	}{
		{"for a session with no entry", nil},
		{"for an entry naming no file", []sessionindex.Entry{{Name: "api-x7Kd9a", CreatedAt: transcriptCreated, PID: 4242}}},
		{"for a file that isn't there", []sessionindex.Entry{{Name: "api-x7Kd9a", CreatedAt: transcriptCreated, PID: 4242, ScrollbackFile: file}}},
		// Another session's transcript, there to be read, is never read as this one's.
		{"for a file that is another session's", []sessionindex.Entry{{Name: "api-x7Kd9a", CreatedAt: transcriptCreated, PID: 4242, ScrollbackFile: foreign}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := seedIndex(t, tc.entries...)
			writeTranscript(t, dir, foreign, "another session's")

			if got, err := (indexTranscripts{dir: dir}).Transcript("api-x7Kd9a"); err == nil {
				t.Errorf("Transcript = %q, want an error", got)
			}
		})
	}
}

func TestIndexTranscripts_FailsOnAnUnreadableIndex(t *testing.T) {
	dir := seedSessionsJSON(t, "{not json")

	if _, err := (indexTranscripts{dir: dir}).Transcript("api-x7Kd9a"); err == nil {
		t.Error("Transcript of an unreadable sessions.json returned no error")
	}
}

func TestPickerTranscripts_ReadsTheStateDir(t *testing.T) {
	dir := isolateStateDir(t)

	got, ok := pickerTranscripts().(indexTranscripts)
	if !ok || got.dir != dir {
		t.Errorf("pickerTranscripts() = %#v, want the state dir %s", got, dir)
	}
}

// previewedBody is the picker over b, its state reads wired as runPicker wires
// them, once its first listing lands and Space has previewed the session it
// lists.
func previewedBody(t *testing.T, b *backendtest.Fake) string {
	t.Helper()
	deps := testPickerDeps()
	deps.Lister = pickerLister{ctx: t.Context(), b: b}
	deps.History = b
	deps.Transcripts = pickerTranscripts()
	m := update(t, buildTUIModel(deps, pickerLanding{}, nil), tea.WindowSizeMsg{Width: 80, Height: 24})
	for _, msg := range drainCmd(t, m.Init()) {
		m = update(t, m, msg)
	}
	updated, read := m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m, ok := updated.(tui.Model)
	if !ok {
		t.Fatalf("Update returned %T, want tui.Model", updated)
	}
	for _, msg := range drainCmd(t, read) {
		m = update(t, m, msg)
	}
	return ansi.Strip(m.View().Content)
}

func TestPicker_PreviewsAnAsleepSessionsTranscript(t *testing.T) {
	const name = "api-x7Kd9a"
	running := backendtest.New(backend.Session{Name: name, Created: transcriptCreated, PID: 4242})
	running.SetHistory(name, []byte("the running screen"))
	for _, tc := range []struct {
		desc    string
		b       *backendtest.Fake
		want    string
		notWant string
	}{
		{"while it is asleep", backendtest.New(), "saved transcript row", "the running screen"},
		{"and its History while it runs", running, "the running screen", "saved transcript row"},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			file := transcriptFile(t, name)
			dir := seedIndex(t, sessionindex.Entry{Name: name, CreatedAt: transcriptCreated, PID: 4242, ScrollbackFile: file, Owed: true})
			writeTranscript(t, dir, file, "saved transcript row\r\n")

			view := previewedBody(t, tc.b)

			if !strings.Contains(view, tc.want) || strings.Contains(view, tc.notWant) {
				t.Errorf("preview wants %q and not %q, shows:\n%s", tc.want, tc.notWant, view)
			}
		})
	}
}

// What was saved of a killed session is all there is of it.
func TestIndexTranscripts_ReadsAKilledSessions(t *testing.T) {
	const name = "api-x7Kd9a"
	file := transcriptFile(t, name)
	dir := seedIndex(t, sessionindex.Entry{Name: name, CreatedAt: transcriptCreated, PID: 4242, ScrollbackFile: file})
	writeTranscript(t, dir, file, "$ make")
	saved := indexTranscripts{dir: dir}
	asleep, err := saved.Stamp(name)
	if err != nil {
		t.Fatal(err)
	}

	killEntry(t, name)

	if got, err := saved.Transcript(name); err != nil || string(got) != "$ make" {
		t.Errorf("Transcript = %q, %v; want what was saved", got, err)
	}
	if got, err := saved.Stamp(name); err != nil || got != asleep {
		t.Errorf("Stamp = %q, %v; want %q, the save being the same", got, err, asleep)
	}
}

// A save is told from the one before it without either being read.
func TestIndexTranscripts_StampNamesASave(t *testing.T) {
	const name = "api-x7Kd9a"
	file := transcriptFile(t, name)
	screen, err := state.SessionScreenFile(name, transcriptCreated, 4242)
	if err != nil {
		t.Fatal(err)
	}
	dir := seedIndex(t, sessionindex.Entry{Name: name, CreatedAt: transcriptCreated, PID: 4242, ScrollbackFile: file, ScreenFile: screen})
	saved := indexTranscripts{dir: dir}
	if stamp, err := saved.Stamp(name); err == nil {
		t.Errorf("Stamp with nothing saved = %q, want an error", stamp)
	}

	seen := map[string]string{}
	stamped := func(save string) {
		t.Helper()
		stamp, err := saved.Stamp(name)
		if err != nil {
			t.Fatalf("%s: Stamp: %v", save, err)
		}
		if again, err := saved.Stamp(name); err != nil || again != stamp {
			t.Errorf("%s: Stamp = %q, then %q, %v", save, stamp, again, err)
		}
		if before, taken := seen[stamp]; taken {
			t.Errorf("%s has the stamp of %s", save, before)
		}
		seen[stamp] = save
	}
	writeTranscript(t, dir, file, "$ make")
	stamped("a transcript")
	writeTranscript(t, dir, file, "$ make all")
	stamped("a longer one")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(file)), later, later); err != nil {
		t.Fatal(err)
	}
	stamped("one as long, saved later")
	writeTranscript(t, dir, screen, "the editor")
	stamped("one with a screen beside it")
}
