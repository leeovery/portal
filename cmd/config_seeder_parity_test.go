package cmd

import (
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/hookstest"
)

// TestSeederResolvesTheProductionRule pins the delegation that makes a seeded
// hooks.json and the hooks.json the binary under test reads the same file. Both
// routes are driven over one env: the production route through the process
// environment, the seeder route through the equivalent slice. A route that
// grows an env layer the other does not — the failure mode that turns a
// destructive integration suite green while it asserts on a file nothing
// touched — shows up here as two different paths.
func TestSeederResolvesTheProductionRule(t *testing.T) {
	t.Run("it resolves the same path as the production rule for the same env", func(t *testing.T) {
		base := t.TempDir()
		explicit := filepath.Join(t.TempDir(), "explicit-hooks.json")

		cases := []struct {
			name string
			env  [][2]string
		}{
			{
				name: "the per-file variable alone",
				env:  [][2]string{{"XDG_CONFIG_HOME", ""}, {"PORTAL_HOOKS_FILE", explicit}},
			},
			{
				name: "XDG_CONFIG_HOME alone",
				env:  [][2]string{{"XDG_CONFIG_HOME", base}, {"PORTAL_HOOKS_FILE", ""}},
			},
			{
				name: "both, the per-file variable winning",
				env:  [][2]string{{"XDG_CONFIG_HOME", base}, {"PORTAL_HOOKS_FILE", explicit}},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env := applyEnvCase(t, tc.env)

				production, err := hooksFilePath()
				if err != nil {
					t.Fatalf("production route: %v", err)
				}
				seeder := hookstest.ResolveHooksFilePathFromEnv(t, env)

				if production != seeder {
					t.Errorf("the two routes diverged over one env:\nproduction %q\nseeder     %q", production, seeder)
				}
			})
		}
	})
}

// applyEnvCase puts one env case on both routes at once: onto the process
// environment the production rule reads, and into the slice the seeder reads,
// so a case cannot describe two different environments. HOME is pinned to a
// temp dir unless the case names its own, keeping the home fallback off the
// developer's real files.
func applyEnvCase(t *testing.T, pairs [][2]string) []string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	env := []string{"HOME=" + home}
	for _, pair := range pairs {
		t.Setenv(pair[0], pair[1])
		env = append(env, pair[0]+"="+pair[1])
	}
	return env
}
