package foreground_test

import (
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/sourceguardtest"
)

func TestRunning(t *testing.T) {
	started := time.Date(2026, 12, 27, 9, 0, 0, 123456000, time.FixedZone("CET", 3600))
	// wantOf is the process named name, and nothing of one with no name.
	wantOf := func(name string) foreground.State {
		if name == "" {
			return foreground.State{}
		}
		return foreground.State{Program: name, PID: 77, Started: started.UTC()}
	}
	for _, tt := range []struct {
		name string
		argv []string
		want string
	}{
		{"a bare name", []string{"vim", "notes.txt"}, "vim"},
		{"a full path", []string{"/opt/homebrew/bin/npm", "run", "dev"}, "npm"},
		{"a relative path", []string{"./bin/serve"}, "serve"},
		{"a title written over argv, its arguments in it", []string{"npm run dev --token=hunter2", "", ""}, "npm"},
		{"a title whose first word is a path", []string{"/usr/local/bin/worker --key hunter2"}, "worker"},
		{"a daemon's title", []string{"nginx: master process"}, "nginx"},
		{"a login shell's leading dash", []string{"-xonsh"}, "xonsh"},
		{"an interpreter's, whatever it runs", []string{"python3", "serve.py"}, "python3"},
		{"a name of another script", []string{"港"}, "港"},
		{"no argv", nil, ""},
		{"an empty argv[0]", []string{""}, ""},
		{"spaces alone", []string{"  "}, ""},
		{"a dash alone", []string{"-"}, ""},
		{"a directory", []string{"/"}, ""},
		{"an escape in it", []string{"/bin/\x1b[31mred"}, ""},
		{"a byte that isn't UTF-8", []string{"a\xff"}, ""},
		{"longer than any file's name", []string{strings.Repeat("a", 256)}, ""},
		{"Portal's own helper", []string{"/opt/homebrew/bin/portal", "state", "hydrate"}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := foreground.Running(tt.argv, 77, started); got != wantOf(tt.want) {
				t.Errorf("Running(%q) = %+v, want %+v", tt.argv, got, wantOf(tt.want))
			}
		})
	}
}

func TestForegroundPackage_IsALeaf(t *testing.T) {
	const module = "github.com/leeovery/portal/internal/"
	for _, lane := range sourceguardtest.Lanes() {
		sourceguardtest.AssertDepsWithin(t, module+"foreground", []string{module + "printable"}, sourceguardtest.ForbiddingThirdParty(), lane)
	}
}
