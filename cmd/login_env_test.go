package cmd

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/saverhost"
	"github.com/leeovery/portal/internal/session"
	"github.com/leeovery/portal/internal/xdg"
)

func TestKeptUnopened(t *testing.T) {
	login := []string{
		"HOME", "USER", "LOGNAME", "SHELL", "PATH", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE", "SSH_AUTH_SOCK", "DISPLAY", "__CF_USER_TEXT_ENCODING",
		"TERM", "COLORTERM", "TERMINFO", "TERMINFO_DIRS", "TERM_PROGRAM", "TERM_PROGRAM_VERSION",
		"GHOSTTY_RESOURCES_DIR", "GHOSTTY_BIN_DIR", "GHOSTTY_SHELL_FEATURES",
	}
	// What an agent's shell sets for itself, and what tells a program where it
	// runs, among them.
	callers := []string{
		"GIT_EDITOR", "EDITOR", "ANTHROPIC_API_KEY", "GITHUB_TOKEN", "CLAUDECODE", "CLAUDE_CODE_SESSION_ID",
		"TMUX", "TERM_SESSION_ID", "GHOSTTY_SURFACE_ID", "KITTY_WINDOW_ID", "__CFBundleIdentifier", "XPC_SERVICE_NAME", "ZDOTDIR", "MANPATH", "XDG_DATA_DIRS", "ZMX_SESSION", "LCD", "path", "",
	}
	unreleased := []string{"PORTAL_SCRATCH_DIR", "PORTAL_TEST_SANDBOX_REGISTRY"}
	kept := func(names ...string) []string {
		return slices.DeleteFunc(names, func(name string) bool { return !keptUnopened(name) })
	}

	for _, released := range []bool{true, false} {
		withFuncSeam(t, &releasedBuild, func() bool { return released })
		want := slices.Concat(login, xdg.Variables(), log.Variables())
		if got := kept(slices.Clone(want)...); !slices.Equal(got, want) {
			t.Errorf("released %v: kept %q, want all of %q", released, got, want)
		}
		if got := kept(slices.Clone(callers)...); len(got) != 0 {
			t.Errorf("released %v: kept %q of the caller's own, want none", released, got)
		}
		if got := kept(slices.Clone(unreleased)...); (len(got) == len(unreleased)) == released || released && len(got) != 0 {
			t.Errorf("released %v: kept %q, want them in a build that is no release alone", released, got)
		}
	}
}

// An agent's portal list can be what starts the saver.
func TestBootstrapSaverIsMadeUnopened(t *testing.T) {
	fake := backendtest.New()
	fake.SetReachEnv([]string{"ZMX_DIR=" + t.TempDir()})
	withBackendDeps(t, BackendDeps{Backend: fake})
	isolateStateDir(t)
	withFuncSeam(t, &bootstrapExe, func() (string, error) { return keptExe, nil })
	p, err := newProductionBootstrap()
	if err != nil {
		t.Fatal(err)
	}
	ensurer, err := p.host.Ensurer(saverhost.Daemon{Exe: keptExe, Version: Version()})
	if err != nil {
		t.Fatal(err)
	}

	refused := errors.New("refused")
	fake.Fail(backendtest.OpCreate, refused)
	if err := ensurer.EnsureSaver(t.Context(), nil); !errors.Is(err, refused) {
		t.Fatalf("EnsureSaver = %v, want the create's refusal", err)
	}

	made := fake.CallsTo(backendtest.OpCreate)
	if len(made) == 0 || made[0].Name != saver.SessionName {
		t.Fatalf("Create calls = %+v, want the saver's", made)
	}
	assertUnopenedEnv(t, made[0])
}

func TestCallersVariables(t *testing.T) {
	got := callersVariables([]string{
		"PATH=/bin", "GIT_EDITOR=true", "ZMX_SESSION=api", "ZMX_DIR=/zmx", "LC_ALL=C", "TOKEN=a=b", "=C:=x", "stray", "PORTAL_STATE_DIR=/s",
	})
	if want := []string{"GIT_EDITOR", "TOKEN"}; !slices.Equal(got, want) {
		t.Errorf("callersVariables = %q, want %q", got, want)
	}
}

// Ghostty and Kitty name a TERM macOS has no entry of, and the directory that
// defines it. A shell given one without the other can't so much as clear.
func TestAnUnopenedSessionsShellKnowsItsTerminal(t *testing.T) {
	const term = "portal-test-term"
	info, home := t.TempDir(), t.TempDir()
	source := filepath.Join(home, "term.ti")
	if err := os.WriteFile(source, []byte(term+"|a terminal of this test's,\n\tam, cols#80, lines#24, clear=CLEARED, kcuu1=UP,\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/bin/tic", "-x", "-o", info, source).CombinedOutput(); err != nil {
		t.Fatalf("tic: %v\n%s", err, out)
	}
	caller := []string{"HOME=" + home, "PATH=/usr/bin:/bin", "SHELL=/bin/zsh", "TERM=" + term, "TERMINFO=" + info, "GIT_EDITOR=true"}
	const ask = "tput clear; print -r -- \" $terminfo[kcuu1] ${GIT_EDITOR-none}\"\n"
	const want = "CLEARED UP none"

	kept := slices.DeleteFunc(slices.Clone(caller), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return !keptUnopened(name)
	})
	made := session.LoginShellCommand([]string{"true"}, "/bin/zsh")
	prog, broughtBack := hookExecArgs("true", "/bin/zsh", callersVariables(caller))
	for name, tc := range map[string]struct{ argv, env []string }{
		"one start makes":                        {made, kept},
		"one brought back, past its own command": {append([]string{prog}, broughtBack[1:]...), caller},
	} {
		t.Run(name, func(t *testing.T) {
			run := exec.Command(tc.argv[0], tc.argv[1:]...)
			run.Env, run.Stdin = tc.env, strings.NewReader(ask)
			run.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

			out, err := run.CombinedOutput()

			if err != nil || !strings.Contains(string(out), want) {
				t.Errorf("its shell printed %q, %v; want %q", out, err, want)
			}
		})
	}
}
