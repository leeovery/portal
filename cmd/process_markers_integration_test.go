//go:build integration

package cmd_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/portaltest"
	"github.com/leeovery/portal/internal/state"
)

// What each command's process leaves in the log, from its argv to its exit.
func TestPortalBinaryProcessMarkers(t *testing.T) {
	binary := buildPortalBinary(t)

	tests := []struct {
		name  string
		args  []string
		wants []string
	}{
		{name: "a status line's read outside a session writes nothing", args: []string{"current"}},
		{name: "a shell's init writes nothing", args: []string{"init", "zsh"}},
		{name: "a hook listing writes nothing", args: []string{"hook", "list"}},
		{name: "a completion writes nothing", args: []string{"__complete", "op"}},
		{
			name: "one that fails writes both, with its error",
			args: []string{"init", "nushell"},
			wants: []string{
				`process: start cmd=portal args="init nushell" resolved=info source=default raw= `,
				`process: exit code=2 error="unsupported shell: nushell (supported: bash, zsh, fish)" took=`,
			},
		},
		{
			name: "any other writes both",
			args: []string{"version"},
			wants: []string{
				`process: start cmd=portal args=version resolved=info source=default raw= `,
				`process: exit code=0 took=`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env, stateDir := portaltest.IsolateStateForTest(t)
			cmd := exec.Command(binary, tt.args...)
			cmd.Env = append(env, "PORTAL_LOG_LEVEL=")
			// Its exit code is another test's; what it logged is this one's.
			out, _ := cmd.CombinedOutput()

			logged, err := os.ReadFile(state.PortalLog(stateDir))
			if err != nil {
				t.Fatalf("read log: %v\noutput: %s", err, out)
			}
			var lines []string
			if len(logged) > 0 {
				lines = strings.Split(strings.TrimSuffix(string(logged), "\n"), "\n")
			}
			if len(lines) != len(tt.wants) {
				t.Fatalf("logged %d lines, want %d:\n%s\noutput: %s", len(lines), len(tt.wants), logged, out)
			}
			for i, want := range tt.wants {
				if !strings.Contains(lines[i], want) {
					t.Errorf("line %d = %q, want %q", i, lines[i], want)
				}
			}
		})
	}
}
