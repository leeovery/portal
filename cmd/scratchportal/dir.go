package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/xdg"
)

// scratchDir is the one directory a run uses.
type scratchDir struct{ path string }

// newScratchDir makes the directory, and in it each a run needs there. It is in
// /tmp, which Portal takes for scratch whatever TMPDIR says, and short: a
// socket's path holds 103 bytes.
func newScratchDir() (scratchDir, error) {
	path, err := os.MkdirTemp("/tmp", "scratch-portal.")
	if err != nil {
		return scratchDir{}, err
	}
	d := scratchDir{path: path}
	for _, dir := range []string{d.bin(), d.home(), d.config(), d.state(), d.zmx()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			_ = os.RemoveAll(path)
			return scratchDir{}, err
		}
	}
	return d, nil
}

func (d scratchDir) bin() string    { return filepath.Join(d.path, "bin") }
func (d scratchDir) portal() string { return filepath.Join(d.bin(), "portal") }
func (d scratchDir) home() string   { return filepath.Join(d.path, "home") }
func (d scratchDir) config() string { return filepath.Join(d.path, "config") }
func (d scratchDir) state() string  { return filepath.Join(d.path, "state") }
func (d scratchDir) zmx() string    { return filepath.Join(d.path, "zmx") }

// strayVariables would lead what a run starts to the caller's own files,
// beside every variable of Portal's, zmx's and tmux's.
var strayVariables = []string{
	"ENV", "BASH_ENV", "HISTFILE",
	"XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR",
}

func strays(name string) bool {
	return slices.Contains(strayVariables, name) || slices.ContainsFunc([]string{"PORTAL_", "ZMX_", "TMUX"}, func(prefix string) bool {
		return strings.HasPrefix(name, prefix)
	})
}

// environ is what the command runs with: the caller's environment with every
// path of Portal's and zmx's in the directory, and the build, then zmx, first
// on PATH, in the login shell of each session too.
func (d scratchDir) environ(caller []string, zmx string) ([]string, error) {
	path := d.bin() + string(filepath.ListSeparator) + filepath.Dir(zmx)
	// The state directory at the top keeps its sockets' paths short.
	set := []string{
		"HOME=" + d.home(),
		"ZDOTDIR=" + d.home(),
		"PATH=" + path + string(filepath.ListSeparator) + value(caller, "PATH"),
		"XDG_CONFIG_HOME=" + d.config(),
		xdg.StateDir.EnvVar + "=" + d.state(),
		"ZMX_DIR=" + d.zmx(),
	}
	places, err := xdg.Places(xdg.EnvSlice(set))
	if err != nil {
		return nil, err
	}
	for _, p := range places {
		if !p.Named {
			set = append(set, p.Variable+"="+p.Path)
		}
	}
	registry := filepath.Join(d.path, "sandbox-registry")
	set = append(set, state.SandboxRegistryEnv+"="+registry)
	if err := os.WriteFile(registry, []byte(d.state()+"\n"), 0o600); err != nil {
		return nil, err
	}
	if err := d.writeProfiles(path); err != nil {
		return nil, err
	}

	env := slices.DeleteFunc(slices.Clone(caller), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return strays(name) || slices.ContainsFunc(set, func(own string) bool { return strings.HasPrefix(own, name+"=") })
	})
	return append(env, set...), nil
}

// writeProfiles puts path first in a login shell too: macOS's /etc/profile and
// /etc/zprofile put Homebrew's directory, and so an installed portal and zmx,
// ahead of the PATH it is given.
func (d scratchDir) writeProfiles(path string) error {
	quoted := "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
	for _, name := range []string{".profile", ".zprofile"} {
		if err := os.WriteFile(filepath.Join(d.home(), name), fmt.Appendf(nil, "export PATH=%s:\"$PATH\"\n", quoted), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func value(env []string, name string) string { return xdg.EnvSlice(env)(name) }
