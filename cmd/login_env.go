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
// user's profile, as macOS sets them.
var loginVariables = []string{
	"HOME", "USER", "LOGNAME", "SHELL", "PATH", "TMPDIR", "LANG", "SSH_AUTH_SOCK", "DISPLAY", "__CF_USER_TEXT_ENCODING",
}

// terminalVariables say which terminal it is, and are kept or left together: a
// TERM that only a TERMINFO beside it defines, as Ghostty's and Kitty's are on
// macOS, leaves a shell without it no arrow keys and nothing that can clear the
// screen. One that names the caller's own window, as TERM_SESSION_ID does, isn't
// among them: a shell keeps its history by that.
var terminalVariables = []string{
	"TERM", "COLORTERM", "TERMINFO", "TERMINFO_DIRS", "TERM_PROGRAM", "TERM_PROGRAM_VERSION",
	"GHOSTTY_RESOURCES_DIR", "GHOSTTY_BIN_DIR", "GHOSTTY_SHELL_FEATURES",
}

// sessionVariables are what the backend gives each session: which it is, and the
// directory it is in.
var sessionVariables = []string{"ZMX_SESSION", "ZMX_DIR"}

// testVariablePrefix begins every variable that only an integration build
// reads. One that lost them would leave its tests' sandboxes.
const testVariablePrefix = "PORTAL_TEST_"

// keptUnopened reports whether a session nobody is opening inherits this
// process's variable name: what a login needs, what says which terminal it is, and
// what Portal resolves by, the
// backend's own directory aside, which the backend sets. The rest is whoever's
// ran Portal, which may be an agent, with an editor that answers for its user
// and tokens of its own.
func keptUnopened(name string) bool {
	if slices.Contains(loginVariables, name) || slices.Contains(terminalVariables, name) || strings.HasPrefix(name, "LC_") ||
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
