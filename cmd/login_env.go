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

// sessionVariables are what the backend gives each session: which it is, and the
// directory it is in.
var sessionVariables = []string{"ZMX_SESSION", "ZMX_DIR"}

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
// a login's environment: the saver, or one whose every shell is a login shell,
// which reads the user's profile. A resume command's isn't, so the session it
// brings back is made with its caller's, and only its login shell goes without.
func unopened(b backend.Backend) backend.Backend { return b.KeepingEnv(keptUnopened) }

// callersVariables names the variables of environ, a session's own, that a
// session nobody is opening goes without: all but those keptUnopened keeps and
// the sessionVariables.
func callersVariables(environ []string) []string {
	var names []string
	for _, kv := range environ {
		name, _, set := strings.Cut(kv, "=")
		if set && name != "" && !slices.Contains(sessionVariables, name) && !keptUnopened(name) {
			names = append(names, name)
		}
	}
	return names
}
