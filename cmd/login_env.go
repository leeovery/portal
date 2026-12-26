package cmd

import (
	"slices"
	"strings"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/scratch"
	"github.com/leeovery/portal/internal/xdg"
)

// loginVariables are the variables a login has before its shell reads the
// user's profile, on macOS as a terminal gives them.
var loginVariables = []string{
	"HOME", "USER", "LOGNAME", "SHELL", "PATH", "TMPDIR", "LANG", "SSH_AUTH_SOCK",
	"TERM", "COLORTERM", "__CF_USER_TEXT_ENCODING",
}

// testVariablePrefix begins every variable that only an integration build
// reads. One that lost them would leave its tests' sandboxes.
const testVariablePrefix = "PORTAL_TEST_"

// keptUnopened reports whether a session nobody is opening inherits this
// process's variable name: what a login needs, and what Portal resolves by, the
// backend's own directory aside, which the backend sets. The rest is whoever's
// ran Portal, which may be an agent, with an editor that answers for its user
// and tokens of its own.
func keptUnopened(name string) bool {
	if slices.Contains(loginVariables, name) || strings.HasPrefix(name, "LC_") ||
		slices.Contains(xdg.Variables(), name) || slices.Contains(log.Variables(), name) {
		return true
	}
	return !releasedBuild() && (slices.Contains(scratch.Variables(), name) || strings.HasPrefix(name, testVariablePrefix))
}

// unopened is b for making a session that nobody is opening, which starts from
// a login's environment. It is only for one whose program needs none of the
// user's profile, or is a login shell, which reads it: a session's command runs
// in a shell that doesn't, and would lose what the profile exports.
func unopened(b backend.Backend) backend.Backend { return b.KeepingEnv(keptUnopened) }
