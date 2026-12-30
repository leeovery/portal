package cmd

import (
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/theme"
)

func configStoreForTest(t *testing.T) *config.Store {
	t.Helper()
	store, err := loadConfigStore()
	if err != nil {
		t.Fatalf("resolve the config store: %v", err)
	}
	return store
}

func fixing(slug string) func(theme.RawKeys) theme.RawKeys {
	return func(saved theme.RawKeys) theme.RawKeys { return saved.Fixed(slug) }
}

func TestThemePersister_SavesOverWhatIsHeldAndReturnsIt(t *testing.T) {
	path := setConfigFile(t, `{"resume_mode":"eager","theme_light":"solar\n","theme_dark":"gruv"}`)
	persister := newThemePersister(configStoreForTest(t))

	saved, err := persister.CommitThemes(nordSlug, fixing(nordSlug))
	if want := (theme.RawKeys{Theme: nordSlug, Light: "solar", Dark: "gruv"}); err != nil || saved != want {
		t.Errorf("CommitThemes = %+v, %v, want %+v", saved, err, want)
	}
	assertConfigOnDisk(t, path, configOnDisk{ResumeMode: "eager", Theme: nordSlug, ThemeLight: "solar", ThemeDark: "gruv"})
}

// What the decoder stopped at may be of what an agent runs, so the log leaves it out.
func TestThemePersister_FailedCommitLogsAndReturns(t *testing.T) {
	const malformed = `{"resume_mode":"eager","agents":[{"name":"scribe","run":hush}]}`
	path := setConfigFile(t, malformed)
	persister := newThemePersister(configStoreForTest(t))
	sink := logtest.Install(t)

	_, err := persister.CommitThemes(nordSlug, fixing(nordSlug))

	if err == nil {
		t.Fatal("CommitThemes returned nil over a malformed config.json; a failed commit must report the failure as its return VALUE, not only as a log line")
	}
	assertConfigUnchanged(t, path, []byte(malformed))

	rec := sink.Records().Only(t, "log record")
	if rec.Level != slog.LevelWarn {
		t.Errorf("level = %v, want WARN", rec.Level)
	}
	if want := "commit failed"; rec.Msg != want {
		t.Errorf("message = %q, want %q verbatim from the event catalogue", rec.Msg, want)
	}
	want := "config: " + path + " is not valid JSON"
	if got := rec.AttrString(t, "reason"); got != want {
		t.Errorf("reason = %q, want %q, and nothing the decoder says", got, want)
	}
	if told := err.Error(); !strings.HasPrefix(told, want+": invalid character 'h'") {
		t.Errorf("the error returned is %q, want %q with where the decoder stopped", told, want)
	}
}

func TestThemePersister_CommitFailedAttrs(t *testing.T) {
	for slug, want := range map[string][]string{
		nordSlug: {"component", "slug", "reason"},
		"":       {"component", "reason"}, // The starters, which nobody named.
	} {
		setConfigFile(t, `{"theme":"nord",`)
		persister := newThemePersister(configStoreForTest(t))
		sink := logtest.Install(t)

		if _, err := persister.CommitThemes(slug, fixing(slug)); err == nil {
			t.Fatal("the commit succeeded over a malformed config.json; there is no failure to describe")
		}

		rec := sink.Records().Only(t, "log record")
		if !slices.Equal(rec.Keys, want) || rec.AttrString(t, "component") != "theme" {
			t.Errorf("attr keys = %v, want %v of the theme component", rec.Keys, want)
		}
		if slug != "" && rec.AttrString(t, "slug") != slug {
			t.Errorf("slug = %q, want %q — the slug that failed to commit", rec.AttrString(t, "slug"), slug)
		}
	}
}

// The failing commit at the end is the sink's positive control.
func TestThemePersister_SuccessIsSilent(t *testing.T) {
	path := setConfigFile(t, `{"resume_mode":"eager"}`)
	persister := newThemePersister(configStoreForTest(t))
	sink := logtest.Install(t)

	if _, err := persister.CommitThemes(nordSlug, fixing(nordSlug)); err != nil {
		t.Fatalf("CommitThemes(%s): %v", nordSlug, err)
	}
	if records := sink.Records(); len(records) != 0 {
		t.Errorf("a successful commit emitted %d record(s): %v, want none", len(records), sink.Lines())
	}

	makeConfigDirUnwritable(t, path)
	if _, err := persister.CommitThemes("horizon", fixing("horizon")); err == nil {
		t.Fatal("the control commit succeeded over an unwritable directory; the silence above is unproven")
	}
	if records := sink.Records(); len(records) != 1 {
		t.Errorf("the failing control commit emitted %d record(s): %v, want exactly 1 — the sink was live all along", len(records), sink.Lines())
	}
}
