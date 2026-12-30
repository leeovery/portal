package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/hookstest"
)

// stageRegistrations points the hook store and config at files of the test's own
// holding hooks and config, verbatim.
func stageRegistrations(t *testing.T, hooks, config string) {
	t.Helper()
	dir := t.TempDir()
	for name, file := range map[string]struct{ env, body string }{
		"hooks.json":  {"PORTAL_HOOKS_FILE", hooks},
		"config.json": {"PORTAL_CONFIG_FILE", config},
	} {
		path := filepath.Join(dir, name)
		t.Setenv(file.env, path)
		if file.body == "" {
			continue
		}
		if err := os.WriteFile(path, []byte(file.body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEagerSessions(t *testing.T) {
	const registrations = `{
		"plain": {"on-resume": "agent --resume 1"},
		"unset": {"on-resume": {"command": "agent --resume 2"}},
		"lazy":  {"on-resume": {"command": "agent --resume 3", "resume": "lazy"}},
		"eager": {"on-resume": {"command": "agent --resume 4", "resume": "eager"}},
		"empty": {"on-resume": {"command": "", "resume": "eager"}},
		"other": {"on-start": {"command": "agent", "resume": "eager"}}
	}`
	for _, tc := range []struct {
		name   string
		config string
		want   map[string]bool
	}{
		{"with no config only a command set eager comes back", "", map[string]bool{"eager": true}},
		{"a lazy install is the same", `{"resume_mode": "lazy"}`, map[string]bool{"eager": true}},
		{"an eager install brings back every command not set lazy", `{"resume_mode": "eager"}`, map[string]bool{"plain": true, "unset": true, "eager": true}},
		{"a config that can't be read are the shipped default, lazy", `{`, map[string]bool{"eager": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stageRegistrations(t, registrations, tc.config)

			eager, err := eagerSessions()
			if err != nil {
				t.Fatalf("eagerSessions: %v", err)
			}

			for _, session := range []string{"plain", "unset", "lazy", "eager", "empty", "other", "unregistered"} {
				if got := eager(session); got != tc.want[session] {
					t.Errorf("eager(%s) = %v, want %v", session, got, tc.want[session])
				}
			}
		})
	}

	t.Run("no hooks.json is no session eager", func(t *testing.T) {
		stageRegistrations(t, "", `{"resume_mode": "eager"}`)
		eager, err := eagerSessions()
		if err != nil || eager("plain") {
			t.Errorf("eagerSessions = eager %v, %v; want none", eager("plain"), err)
		}
	})

	t.Run("a hooks.json that can't be read is an error, never no session eager", func(t *testing.T) {
		_, path := hookstest.StageStore(t, hookstest.Staging{Unreadable: true})
		t.Setenv("PORTAL_HOOKS_FILE", path)
		if _, err := eagerSessions(); err == nil {
			t.Error("eagerSessions = nil, want the read's failure")
		}
	})
}
