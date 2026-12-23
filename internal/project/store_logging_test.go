package project_test

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/project"
)

// readOnlyDirPath returns a path under a 0500 directory, so a write to it fails
// at the temp-create phase.
func readOnlyDirPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	roDir := filepath.Join(dir, "ro")
	if err := os.Mkdir(roDir, 0o500); err != nil {
		t.Fatalf("failed to create read-only dir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(roDir, 0o700) })
	return filepath.Join(roDir, "projects.json")
}

func TestUpsertLogging(t *testing.T) {
	t.Run("emits INFO op=set with value=name and via=internal for a new project", func(t *testing.T) {
		dir := t.TempDir()
		store := project.NewStore(filepath.Join(dir, "projects.json"))
		sink := logtest.Install(t)

		if _, err := store.Upsert("/code/portal", "portal", "internal"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		rec := sink.Records().Only(t, "log record")
		logtest.AssertRecord(t, rec, logtest.RecordWant{
			Level:     slog.LevelInfo,
			Msg:       "set",
			Component: "projects",
			Op:        "set",
			Via:       "internal",
		})
		if got := rec.AttrString(t, "project"); got != "portal" {
			t.Errorf("project = %q, want %q", got, "portal")
		}
		if got := rec.AttrString(t, "path"); got != "/code/portal" {
			t.Errorf("path = %q, want %q", got, "/code/portal")
		}
		if got := rec.AttrString(t, "value"); got != "portal" {
			t.Errorf("value = %q, want %q", got, "portal")
		}
	})

	t.Run("emits INFO op=modify when Upsert targets an existing path", func(t *testing.T) {
		dir := t.TempDir()
		store := project.NewStore(filepath.Join(dir, "projects.json"))

		if _, err := store.Upsert("/code/portal", "portal", "internal"); err != nil {
			t.Fatalf("unexpected error on first upsert: %v", err)
		}

		sink := logtest.Install(t)
		if _, err := store.Upsert("/code/portal", "other", "cli"); err != nil {
			t.Fatalf("unexpected error on second upsert: %v", err)
		}

		rec := sink.Records().Only(t, "log record")
		logtest.AssertRecord(t, rec, logtest.RecordWant{
			Level:     slog.LevelInfo,
			Msg:       "modify",
			Component: "projects",
			Op:        "modify",
			Via:       "cli",
		})
		if got := rec.AttrString(t, "project"); got != "portal" {
			t.Errorf("project = %q, want %q", got, "portal")
		}
		if got := rec.AttrString(t, "path"); got != "/code/portal" {
			t.Errorf("path = %q, want %q", got, "/code/portal")
		}
		if got := rec.AttrString(t, "value"); got != "portal" {
			t.Errorf("value = %q, want %q", got, "portal")
		}
	})

	t.Run("emits WARN with write-failed-* error_class when AtomicWrite fails on Upsert", func(t *testing.T) {
		path := readOnlyDirPath(t)
		store := project.NewStore(path)
		sink := logtest.Install(t)

		_, err := store.Upsert("/code/portal", "portal", "internal")
		if err == nil {
			t.Fatal("expected error from Upsert on read-only dir, got nil")
		}
		if !errors.Is(err, fileutil.ErrWriteTempCreate) {
			t.Errorf("returned error not classified as temp-create: %v", err)
		}

		rec := sink.Records().Only(t, "log record")
		logtest.AssertRecord(t, rec, logtest.RecordWant{
			Level:     slog.LevelWarn,
			Msg:       "set",
			Component: "projects",
			Op:        "set",
			Via:       "internal",
		})
		if got := rec.AttrString(t, "project"); got != "portal" {
			t.Errorf("project = %q, want %q", got, "portal")
		}
		if got := rec.AttrString(t, "path"); got != "/code/portal" {
			t.Errorf("path = %q, want %q", got, "/code/portal")
		}
		logtest.AssertWriteFailure(t, rec, "write-failed-temp-create", fileutil.ErrWriteTempCreate)
	})
}

func TestRenameLogging(t *testing.T) {
	t.Run("emits INFO op=modify via=cli for a Rename of a found path", func(t *testing.T) {
		dir := t.TempDir()
		store := project.NewStore(filepath.Join(dir, "projects.json"))

		if _, err := store.Upsert("/code/portal", "portal", "internal"); err != nil {
			t.Fatalf("unexpected error on upsert: %v", err)
		}

		sink := logtest.Install(t)
		if err := store.Rename("/code/portal", "portal-new", "cli"); err != nil {
			t.Fatalf("unexpected error on rename: %v", err)
		}

		rec := sink.Records().Only(t, "log record")
		logtest.AssertRecord(t, rec, logtest.RecordWant{
			Level:     slog.LevelInfo,
			Msg:       "modify",
			Component: "projects",
			Op:        "modify",
			Via:       "cli",
		})
		if got := rec.AttrString(t, "project"); got != "portal-new" {
			t.Errorf("project = %q, want %q", got, "portal-new")
		}
		if got := rec.AttrString(t, "path"); got != "/code/portal" {
			t.Errorf("path = %q, want %q", got, "/code/portal")
		}
		if got := rec.AttrString(t, "value"); got != "portal-new" {
			t.Errorf("value = %q, want %q", got, "portal-new")
		}
	})

	t.Run("emits nothing and does not Save when Rename targets an absent path", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "projects.json")
		store := project.NewStore(filePath)

		if _, err := store.Upsert("/code/portal", "portal", "internal"); err != nil {
			t.Fatalf("unexpected error on upsert: %v", err)
		}

		infoBefore, err := os.Stat(filePath)
		if err != nil {
			t.Fatalf("failed to stat file: %v", err)
		}

		sink := logtest.Install(t)
		if err := store.Rename("/code/absent", "anything", "cli"); err != nil {
			t.Fatalf("unexpected error on rename of absent path: %v", err)
		}

		if recs := sink.Records(); len(recs) != 0 {
			t.Errorf("absent-path Rename emitted %d records, want 0: %+v", len(recs), recs)
		}

		infoAfter, err := os.Stat(filePath)
		if err != nil {
			t.Fatalf("failed to stat file: %v", err)
		}
		if !infoBefore.ModTime().Equal(infoAfter.ModTime()) {
			t.Error("file was modified on an absent-path Rename (Save should be skipped)")
		}
	})

	t.Run("emits WARN with write-failed-* error_class when AtomicWrite fails on Rename", func(t *testing.T) {
		// The seed write must succeed before the directory is locked.
		dir := t.TempDir()
		seeded := filepath.Join(dir, "projects.json")
		if err := os.WriteFile(seeded, []byte(`{"projects":[{"path":"/code/portal","name":"portal","last_used":"2026-01-01T00:00:00Z"}]}`), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatalf("chmod parent dir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

		store := project.NewStore(seeded)
		sink := logtest.Install(t)

		err := store.Rename("/code/portal", "portal-new", "cli")
		if err == nil {
			t.Fatal("expected error from Rename on read-only dir, got nil")
		}
		if !errors.Is(err, fileutil.ErrWriteTempCreate) {
			t.Errorf("returned error not classified as temp-create: %v", err)
		}

		rec := sink.Records().Only(t, "log record")
		logtest.AssertRecord(t, rec, logtest.RecordWant{
			Level:     slog.LevelWarn,
			Msg:       "modify",
			Component: "projects",
			Op:        "modify",
			Via:       "cli",
		})
		if got := rec.AttrString(t, "project"); got != "portal-new" {
			t.Errorf("project = %q, want %q", got, "portal-new")
		}
		if got := rec.AttrString(t, "path"); got != "/code/portal" {
			t.Errorf("path = %q, want %q", got, "/code/portal")
		}
		logtest.AssertWriteFailure(t, rec, "write-failed-temp-create", fileutil.ErrWriteTempCreate)
	})
}

func TestRemoveLogging(t *testing.T) {
	t.Run("emits INFO op=rm via=cli without a value attr for Remove", func(t *testing.T) {
		dir := t.TempDir()
		store := project.NewStore(filepath.Join(dir, "projects.json"))

		if _, err := store.Upsert("/code/portal", "portal", "internal"); err != nil {
			t.Fatalf("unexpected error on upsert: %v", err)
		}

		sink := logtest.Install(t)
		if err := store.Remove("/code/portal", "cli"); err != nil {
			t.Fatalf("unexpected error on remove: %v", err)
		}

		rec := sink.Records().Only(t, "log record")
		logtest.AssertRecord(t, rec, logtest.RecordWant{
			Level:     slog.LevelInfo,
			Msg:       "rm",
			Component: "projects",
			Op:        "rm",
			Via:       "cli",
		})
		if got := rec.AttrString(t, "project"); got != "portal" {
			t.Errorf("project = %q, want %q", got, "portal")
		}
		if got := rec.AttrString(t, "path"); got != "/code/portal" {
			t.Errorf("path = %q, want %q", got, "/code/portal")
		}
		if rec.HasAttr("value") {
			t.Errorf("rm record should not carry a value attr: %+v", rec.Attrs)
		}
	})

	t.Run("still emits INFO op=rm when removing an absent path", func(t *testing.T) {
		dir := t.TempDir()
		store := project.NewStore(filepath.Join(dir, "projects.json"))

		if _, err := store.Upsert("/code/portal", "portal", "internal"); err != nil {
			t.Fatalf("unexpected error on upsert: %v", err)
		}

		sink := logtest.Install(t)
		if err := store.Remove("/code/absent", "cli"); err != nil {
			t.Fatalf("unexpected error on remove of absent path: %v", err)
		}

		rec := sink.Records().Only(t, "log record")
		logtest.AssertRecord(t, rec, logtest.RecordWant{
			Level:     slog.LevelInfo,
			Msg:       "rm",
			Component: "projects",
			Op:        "rm",
			Via:       "cli",
		})
		if got := rec.AttrString(t, "path"); got != "/code/absent" {
			t.Errorf("path = %q, want %q", got, "/code/absent")
		}
		if got := rec.AttrString(t, "project"); got != "" {
			t.Errorf("project = %q, want empty (no matching entry)", got)
		}
	})

	t.Run("emits WARN with write-failed-* error_class when AtomicWrite fails on Remove", func(t *testing.T) {
		path := readOnlyDirPath(t)
		store := project.NewStore(path)
		sink := logtest.Install(t)

		err := store.Remove("/code/portal", "cli")
		if err == nil {
			t.Fatal("expected error from Remove on read-only dir, got nil")
		}
		if !errors.Is(err, fileutil.ErrWriteTempCreate) {
			t.Errorf("returned error not classified as temp-create: %v", err)
		}

		rec := sink.Records().Only(t, "log record")
		logtest.AssertRecord(t, rec, logtest.RecordWant{
			Level:     slog.LevelWarn,
			Msg:       "rm",
			Component: "projects",
			Op:        "rm",
			Via:       "cli",
		})
		if got := rec.AttrString(t, "path"); got != "/code/portal" {
			t.Errorf("path = %q, want %q", got, "/code/portal")
		}
		logtest.AssertWriteFailure(t, rec, "write-failed-temp-create", fileutil.ErrWriteTempCreate)
	})
}

func TestCleanStaleLogging(t *testing.T) {
	t.Run("emits per-entry DEBUG and one INFO summary for CleanStale removing N projects", func(t *testing.T) {
		dir := t.TempDir()
		stale1 := filepath.Join(t.TempDir(), "gone1")
		stale2 := filepath.Join(t.TempDir(), "gone2")
		live := t.TempDir()

		store := project.NewStore(filepath.Join(dir, "projects.json"))
		for _, p := range []struct{ path, name string }{
			{stale1, "gone1"},
			{stale2, "gone2"},
			{live, "live"},
		} {
			if _, err := store.Upsert(p.path, p.name, "internal"); err != nil {
				t.Fatalf("unexpected error on upsert: %v", err)
			}
		}

		sink := logtest.Install(t)
		removed, err := store.CleanStale()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(removed) != 2 {
			t.Fatalf("got %d removed, want 2", len(removed))
		}

		var debugs, infos logtest.Records
		for _, r := range sink.Records() {
			if r.Msg != "clean-stale" {
				t.Errorf("unexpected msg %q in %+v", r.Msg, r)
				continue
			}
			if got := r.AttrString(t, "op"); got != "clean-stale" {
				t.Errorf("op = %q, want %q", got, "clean-stale")
			}
			if got := r.AttrString(t, "component"); got != "projects" {
				t.Errorf("component = %q, want %q", got, "projects")
			}
			switch r.Level {
			case slog.LevelDebug:
				debugs = append(debugs, r)
			case slog.LevelInfo:
				infos = append(infos, r)
			default:
				t.Errorf("unexpected level %v in %+v", r.Level, r)
			}
		}

		if len(debugs) != 2 {
			t.Fatalf("got %d DEBUG clean-stale records, want 2: %+v", len(debugs), debugs)
		}
		debugNames := make(map[string]bool, len(debugs))
		debugPaths := make(map[string]bool, len(debugs))
		for _, r := range debugs {
			if got := r.AttrString(t, "via"); got != "internal" {
				t.Errorf("DEBUG via = %q, want %q", got, "internal")
			}
			debugNames[r.AttrString(t, "project")] = true
			debugPaths[r.AttrString(t, "path")] = true
		}
		for _, want := range []string{"gone1", "gone2"} {
			if !debugNames[want] {
				t.Errorf("missing DEBUG clean-stale for project name %q: %+v", want, debugs)
			}
		}
		for _, want := range []string{stale1, stale2} {
			if !debugPaths[want] {
				t.Errorf("missing DEBUG clean-stale for path %q: %+v", want, debugs)
			}
		}

		summary := infos.Only(t, "INFO clean-stale summary record")
		if got := summary.AttrString(t, "op"); got != "clean-stale" {
			t.Errorf("summary op = %q, want %q", got, "clean-stale")
		}
		if got := summary.AttrString(t, "entries"); got != "2" {
			t.Errorf("summary entries = %q, want %q", got, "2")
		}
		if got := summary.AttrString(t, "via"); got != "internal" {
			t.Errorf("summary via = %q, want %q", got, "internal")
		}
		summary.RequireDuration(t, "took")
		if summary.HasAttr("entries_failed") {
			t.Errorf("summary must omit entries_failed when no failures: %+v", summary.Attrs)
		}
	})

	t.Run("emits no summary and skips Save when CleanStale removes zero projects", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "projects.json")
		live := t.TempDir()

		store := project.NewStore(filePath)
		if _, err := store.Upsert(live, "live", "internal"); err != nil {
			t.Fatalf("unexpected error on upsert: %v", err)
		}

		infoBefore, err := os.Stat(filePath)
		if err != nil {
			t.Fatalf("failed to stat file: %v", err)
		}

		sink := logtest.Install(t)
		removed, err := store.CleanStale()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(removed) != 0 {
			t.Fatalf("got %d removed, want 0", len(removed))
		}

		if recs := sink.Records(); len(recs) != 0 {
			t.Errorf("zero-removal CleanStale emitted %d records, want 0: %+v", len(recs), recs)
		}

		infoAfter, err := os.Stat(filePath)
		if err != nil {
			t.Fatalf("failed to stat file: %v", err)
		}
		if !infoBefore.ModTime().Equal(infoAfter.ModTime()) {
			t.Error("file was modified on a zero-removal CleanStale (Save should be skipped)")
		}
	})

	t.Run("emits WARN with write-failed-* error_class when the batched Save fails", func(t *testing.T) {
		// The seed write must succeed before the directory is locked.
		dir := t.TempDir()
		stale := filepath.Join(t.TempDir(), "gone")
		seeded := filepath.Join(dir, "projects.json")
		store := project.NewStore(seeded)
		if _, err := store.Upsert(stale, "gone", "internal"); err != nil {
			t.Fatalf("unexpected error on upsert: %v", err)
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatalf("chmod parent dir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

		sink := logtest.Install(t)
		_, err := store.CleanStale()
		if err == nil {
			t.Fatal("expected error from CleanStale on read-only dir, got nil")
		}
		if !errors.Is(err, fileutil.ErrWriteTempCreate) {
			t.Errorf("returned error not classified as temp-create: %v", err)
		}

		warn := sink.Records().WithMessage("clean-stale").AtExactLevel(slog.LevelWarn).Only(t, "WARN clean-stale record")
		logtest.AssertRecord(t, warn, logtest.RecordWant{
			Level:     slog.LevelWarn,
			Msg:       "clean-stale",
			Component: "projects",
			Op:        "clean-stale",
			Via:       "internal",
		})
		logtest.AssertWriteFailure(t, warn, "write-failed-temp-create", fileutil.ErrWriteTempCreate)
		warn.RequireDuration(t, "took")
	})
}

func TestSaveDoesNotLog(t *testing.T) {
	dir := t.TempDir()
	store := project.NewStore(filepath.Join(dir, "projects.json"))

	sink := logtest.Install(t)
	if err := store.Save([]project.Project{{Path: "/code/portal", Name: "portal"}}); err != nil {
		t.Fatalf("unexpected error on save: %v", err)
	}

	if recs := sink.Records(); len(recs) != 0 {
		t.Errorf("Save emitted %d log records, want 0: %+v", len(recs), recs)
	}
}
