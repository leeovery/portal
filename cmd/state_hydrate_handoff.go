package cmd

import (
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/shellquote"
)

// execHandOff replaces this process's image with prog. The exec marker must
// stay the statement immediately before the exec: the writer behind it is
// unbuffered, so it reaches the kernel before the image is replaced, and a
// marker emitted after the exec is never written at all. It records whether
// the session carried a registered command, and args as shown.
func execHandOff(logger *slog.Logger, execShell func(prog string, args []string), prog string, args []string, shown string, hookPresent bool) {
	logger.Info("exec", "target", prog, "args", shown, "hook_present", hookPresent)
	execShell(prog, args)
}

func defaultExecShell(prog string, args []string) { execShown(prog, args, shellquote.Readable(args)) }

// execShown becomes prog, its args shown as shown in the record of a failure.
// syscall.Exec returns only on one, and that path must end through
// log.Close(1, err) + osExit(1), or the just-emitted exec marker stands as a
// phantom handoff.
func execShown(prog string, args []string, shown string) {
	err := syscall.Exec(prog, args, os.Environ())
	hydrateLogger.Warn("exec handoff failed", "target", prog, "args", shown, "error", err)
	log.Close(1, err)
	osExit(1)
}

// handOffToHookOrShell hands the session to its resume command, or to a login
// shell for an empty one, which means it has none. A session handed /bin/sh
// gets it as its $SHELL too, so one handed it in place of a $SHELL that can't
// be found, and whatever it starts, inherit a $SHELL that runs: the exec hands
// on this process's environment. The login shell starts without the variables
// unset names, whether it is handed the session now or once the command ends.
func handOffToHookOrShell(logger *slog.Logger, execShell func(prog string, args []string), command string, unset []string) {
	shell := resolveShell(logger)
	if shell == fallbackShell {
		// Setenv fails only for a malformed name.
		_ = os.Setenv("SHELL", fallbackShell)
	}
	if command == "" {
		for _, name := range unset {
			_ = os.Unsetenv(name)
		}
		execHandOff(logger, execShell, shell, loginShellArgv(shell), shellquote.Readable(loginShellArgv(shell)), false)
		return
	}
	prog, args := hookExecArgs(command, shell, unset)
	execHandOff(logger, execShell, prog, args, shellquote.Readable(args), true)
}

// fallbackShell is the shell a session is handed when $SHELL names none: the
// one zmx starts a fresh session's with.
const fallbackShell = "/bin/sh"

// resolveShell is the shell a session is handed: $SHELL, or else /bin/sh, as
// zmx picks a fresh session's. A $SHELL naming no path is found on PATH, as
// zmx's execvpe finds it: the exec it is handed to searches nothing. One that
// can't be found, at its path or on PATH, is /bin/sh, with one WARN: an exec
// that failed would end the session, and the saver would drop it and its
// transcript with it.
func resolveShell(logger *slog.Logger) string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		return fallbackShell
	}
	found, err := exec.LookPath(shell)
	if err != nil {
		logger.Warn("shell not found, so the session gets the fallback shell", "path", shell, "target", fallbackShell, "error", err)
		return fallbackShell
	}
	return found
}

// loginShellArgv is the argv a session's shell is exec'd with: a login shell,
// as zmx starts a fresh session's, named by its base name after a dash.
func loginShellArgv(shell string) []string {
	return []string{"-" + filepath.Base(shell)}
}

// loginShellFlag asks for a login shell where a shell script execs one: sh
// has no way to set the dash argv[0] zmx starts a session's shell with, and
// every shell that can log in takes this flag.
const loginShellFlag = "-l"

// hookShellTrap keeps the shell running a resume hook alive through a SIGTERM,
// as an interactive shell is, so the session outlasts a shutdown's SIGTERM
// until its daemon ends it. It must stay a caught trap: an ignored signal
// stays ignored across exec, and the hook and the user's shell would inherit
// it. SIGHUP stays uncaught so a kill still ends the session.
const hookShellTrap = "trap : TERM; "

// hookExecArgs composes the argv a session's registered command is run as. The
// command is spliced into the -c script unquoted, so sh's own parser handles
// any embedded quotes, and the trailing exec leaves the session on its own
// login shell, so it closes on the first exit. env takes the variables away, not
// sh's own unset, which ends sh, and the session with it, at a name sh keeps for
// itself.
func hookExecArgs(command, shell string, unset []string) (prog string, args []string) {
	login := []string{shellquote.Single(shell), loginShellFlag}
	if len(unset) > 0 {
		env := []string{"/usr/bin/env"}
		for _, name := range unset {
			env = append(env, "-u", shellquote.Single(name))
		}
		login = append(env, login...)
	}
	return "/bin/sh", []string{"sh", "-c", hookShellTrap + command + "; exec " + strings.Join(login, " ")}
}

// resumeCommand is the session's resume command as hooks.json holds it now,
// and empty for one that has none, or whose store can't be read or found.
func resumeCommand(cfg hydrateConfig) string {
	var onResume hooks.OnResume
	var err error
	if cfg.HookStore != nil {
		onResume, err = cfg.HookStore.LookupOnResume(cfg.Session, hooks.ViaHydrate)
	}
	switch {
	case err != nil:
		cfg.Logger.Debug("hook lookup", "hook_key", cfg.Session, "result", "error", "error", err)
		cfg.Logger.Warn("lookup on-resume hook failed", "hook_key", cfg.Session, "error", err)
	case !onResume.Found:
		cfg.Logger.Debug("hook lookup", "hook_key", cfg.Session, "result", "miss")
	default:
		cfg.Logger.Debug("hook lookup", "hook_key", cfg.Session, "result", "hit")
	}
	return onResume.Command
}
