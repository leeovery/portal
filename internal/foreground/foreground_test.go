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
	if got, want := foreground.Running("npm", 77, started), (foreground.State{Program: "npm", PID: 77, Started: started.UTC()}); got != want {
		t.Errorf("Running = %+v, want %+v", got, want)
	}
	if got := foreground.Running("", 77, started); got != (foreground.State{}) {
		t.Errorf("Running of a program with no name = %+v, want nothing known", got)
	}
}

func TestProgram(t *testing.T) {
	const sublime = "/Applications/Sublime Text.app/Contents/MacOS/sublime_text"
	for _, tt := range []struct {
		name, path string
		argv       []string
		want       string
	}{
		{"a bare name", "/usr/bin/vim", []string{"vim", "notes.txt"}, "vim"},
		{"a full path", "/opt/homebrew/bin/npm", []string{"/opt/homebrew/bin/npm", "run", "dev"}, "npm"},
		{"a relative path", "./bin/serve", []string{"./bin/serve"}, "serve"},
		{"a path with a space in it", sublime, []string{sublime, "--key", "hunter2"}, "sublime_text"},
		{"a name with a space in it, found by PATH", "/opt/bin/my tool", []string{"my tool"}, "my tool"},
		{"a path with a space in it, exec'd as another file", "/opt/bin/launcher", []string{sublime}, "launcher"},
		{"a title written over argv, its arguments in it", "/opt/bin/node", []string{"npm run dev --token=hunter2", "", ""}, "npm"},
		{"a title whose first word is a path", "/usr/local/bin/worker", []string{"/usr/local/bin/worker --key hunter2"}, "worker"},
		{"a title ending in a path", "/usr/local/bin/worker", []string{"worker --key-file /srv/hunter2"}, "worker"},
		{"a daemon's title", "/opt/bin/nginx", []string{"nginx: master process"}, "nginx"},
		{"a login shell's leading dash", "/bin/xonsh", []string{"-xonsh"}, "xonsh"},
		{"an interpreter's, whatever it runs", "/usr/bin/python3", []string{"python3", "serve.py"}, "python3"},
		{"a name of another script", "/opt/bin/x", []string{"港"}, "港"},
		{"no argv", "/opt/bin/x", nil, ""},
		{"an empty argv[0]", "/opt/bin/x", []string{""}, ""},
		{"spaces alone", "/opt/bin/x", []string{"  "}, ""},
		{"a dash alone", "/opt/bin/x", []string{"-"}, ""},
		{"a directory", "/", []string{"/"}, ""},
		{"an escape in it", "/bin/\x1b[31mred", []string{"/bin/\x1b[31mred"}, ""},
		{"a byte that isn't UTF-8", "a\xff", []string{"a\xff"}, ""},
		{"longer than any file's name", "", []string{strings.Repeat("a", 256)}, ""},
		{"Portal's own helper", "/opt/homebrew/bin/portal", []string{"/opt/homebrew/bin/portal", "state", "hydrate"}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := foreground.Program(tt.path, tt.argv); got != tt.want {
				t.Errorf("Program(%q, %q) = %q, want %q", tt.path, tt.argv, got, tt.want)
			}
		})
	}
}

func TestShell(t *testing.T) {
	const prompt, wrapper, script = foreground.Prompt, foreground.Wrapper, foreground.Script
	for _, tt := range []struct {
		command string
		argv    []string
		want    foreground.Role
		names   string
	}{
		{"zsh", []string{"-zsh"}, prompt, ""},
		{"zsh", []string{"/bin/zsh", "-il"}, prompt, ""},
		{"bash", []string{"bash", "--rcfile", "/opt/kit/rc", "-i"}, prompt, ""},
		{"bash", []string{"bash", "--rcfile=/opt/kit/rc"}, prompt, ""},
		{"bash", nil, prompt, ""},
		{"bash", []string{"sh", "-s", "hunter2"}, prompt, ""},
		{"fish", []string{"fish", "-C", "set -x TOKEN hunter2"}, prompt, ""},
		{"fish", []string{"fish", "--init-command", "set -x TOKEN hunter2", "-i"}, prompt, ""},
		{"nu", []string{"nu", "--execute", "hunter2"}, prompt, ""},

		{"bash", []string{"sh", "-c", "trap : TERM; agent --key hunter2"}, wrapper, ""},
		{"zsh", []string{"zsh", "-lic", "npm run dev"}, wrapper, ""},
		{"bash", []string{"bash", "-eo", "pipefail", "-c", "hunter2"}, wrapper, ""},
		{"bash", []string{"bash", "-euoc", "pipefail", "hunter2"}, wrapper, ""},
		{"bash", []string{"bash", "-sc", "hunter2"}, wrapper, ""},
		{"fish", []string{"fish", "--command=hunter2"}, wrapper, ""},
		{"fish", []string{"fish", "--command", "hunter2"}, wrapper, ""},
		{"nu", []string{"nu", "-c", "hunter2"}, wrapper, ""},

		{"bash", []string{"/bin/bash", "./deploy.sh", "--token", "hunter2"}, script, "deploy.sh"},
		{"bash", []string{"/bin/sh", "/opt/My Tools/dep loy.sh"}, script, "dep loy.sh"},
		{"bash", []string{"bash", "-eu", "-o", "pipefail", "deploy.sh", "-c", "hunter2"}, script, "deploy.sh"},
		{"bash", []string{"bash", "-oe", "pipefail", "deploy.sh"}, script, "deploy.sh"},
		{"bash", []string{"bash", "-oO", "pipefail", "extglob", "deploy.sh"}, script, "deploy.sh"},
		{"zsh", []string{"zsh", "-eo", "extendedglob", "deploy.sh"}, script, "deploy.sh"},
		{"bash", []string{"bash", "+x", "--norc", "deploy.sh"}, script, "deploy.sh"},
		{"bash", []string{"bash", "--", "-c"}, script, "-c"},
		{"zsh", []string{"zsh", "-oextendedglob", "deploy.sh"}, script, "deploy.sh"},
		{"zsh", []string{"zsh", "-f", "-", "deploy.sh"}, script, "deploy.sh"},
		{"csh", []string{"/bin/csh", "-f", "./deploy"}, script, "deploy"},
		{"fish", []string{"fish", "-N", "deploy.fish"}, script, "deploy.fish"},
		{"nu", []string{"nu", "deploy.nu"}, script, "deploy.nu"},

		// A script no file's name tells is any other command given to a shell.
		{"bash", []string{"bash", "/dev/fd/63"}, wrapper, ""},
		{"bash", []string{"bash", "a\x1b[31m"}, wrapper, ""},
		{"bash", []string{"bash", ""}, wrapper, ""},
		{"bash", []string{"bash", "--"}, prompt, ""},
	} {
		t.Run(strings.Join(append([]string{tt.command}, tt.argv...), " "), func(t *testing.T) {
			for typed, want := range map[bool]foreground.Role{true: tt.want, false: max(tt.want, wrapper)} {
				got, names, err := foreground.Shell(tt.command, tt.argv, func() (bool, error) { return typed, nil })
				if got != want || names != tt.names || err != nil {
					t.Errorf("Shell(%q, %q), typed at %v = %v, %q, %v; want %v, %q", tt.command, tt.argv, typed, got, names, err, want, tt.names)
				}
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

func TestOwn(t *testing.T) {
	for want, lines := range map[bool][][]string{
		true:  {{"/opt/homebrew/bin/portal", "state", "await-terminal", "--", "zsh"}, {"portal", "state", "hydrate"}},
		false: {nil, {"portal"}, {"portal", "open"}, {"/opt/bin/portald", "state"}, {"terraform", "state", "list"}},
	} {
		for _, argv := range lines {
			if got := foreground.Own(argv); got != want {
				t.Errorf("Own(%q) = %v, want %v", argv, got, want)
			}
		}
	}
}
