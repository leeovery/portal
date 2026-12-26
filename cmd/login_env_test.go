package cmd

import (
	"errors"
	"slices"
	"testing"

	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/saverhost"
	"github.com/leeovery/portal/internal/xdg"
)

func TestKeptUnopened(t *testing.T) {
	login := []string{
		"HOME", "USER", "LOGNAME", "SHELL", "PATH", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE", "SSH_AUTH_SOCK",
		"TERM", "COLORTERM", "__CF_USER_TEXT_ENCODING",
	}
	// What an agent's shell sets for itself, and what tells a program where it
	// runs, among them.
	callers := []string{
		"GIT_EDITOR", "EDITOR", "ANTHROPIC_API_KEY", "GITHUB_TOKEN", "CLAUDECODE", "CLAUDE_CODE_SESSION_ID",
		"TMUX", "TERM_PROGRAM", "__CFBundleIdentifier", "ZMX_SESSION", "LCD", "path", "",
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
