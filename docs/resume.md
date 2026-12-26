# Resume hooks

This page covers bringing a session's command back after a reboot: registering a resume hook, when it fires, lazy and eager modes, and how hooks are kept and cleaned up. The flags are in [Commands](commands.md#xctl-hook).

- [What a resume hook is](#what-a-resume-hook-is)
- [An agent's conversations](#an-agents-conversations)
- [When hooks fire](#when-hooks-fire)
- [Lazy or eager](#lazy-or-eager)
- [Hooks and sessions](#hooks-and-sessions)

## What a resume hook is

[Restoration](how-it-works.md#bootstrap-and-restoration) brings a session back in its last working directory with its scrollback, but not the command that was running in it. A resume hook is that command, registered against the session, so a dev server or an editor comes back too.

```bash
xctl hook set --on-resume "npm start"            # inside the session
xctl hook list                                   # every hook
xctl hook rm --on-resume                         # remove the current session's hook
```

The command runs as you open the session, once its scrollback is back and your terminal is attached. Until then the session is [asleep](sessions.md#sleeping-sessions) and nothing of it runs, so a reboot doesn't start every command you ever left open. A hook whose mode resolves [eager](#lazy-or-eager) has its session brought back, and its command run, by the first command after the reboot.

## An agent's conversations

A coding agent resumes a conversation by its id, which only the agent knows and which changes when you clear it. Agents run a hook of your own as a conversation starts and hand it that id, so one line in the agent's settings keeps the session's resume command up to date. For Claude Code, in `~/.claude/settings.json` ([`portal setup`](commands.md#portal-setup-and-portal-agent) has your agent add it for you):

```json
{
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "portal hook set --from-hook --on-resume 'claude --resume {session_id}'"
          }
        ]
      }
    ]
  }
}
```

`--from-hook` reads the JSON object the agent hands its hook, and fills each `{name}` in the command with that member's text. Portal quotes it for the shell, so write `{name}` with no quotes of your own. A `{name}` in backticks, or in a `$( )` inside double quotes, is refused, since the shell would run what the agent handed over. Another agent's line joins this page once it has been tried.

Have the hook run Portal directly, as this line does. Portal knows the agent by the program that ran the hook, so one that runs it through a script of its own, in Python say, that ends each time hides which agent it was.

The line prints nothing on standard output and always exits 0, and does nothing outside a session. If it stores nothing, `portal.log` says why (on standard error, where the log can't be written):

```bash
grep -h 'op=set-skipped' ~/.config/portal/state/portal.log.*
```

- **A session keeps one agent's conversation, the first's, for as long as that agent runs.** So an agent your agent starts is ignored, and so is one you start beside an agent suspended with ctrl-Z: once the first has ended, the second is kept from when it next starts or clears.
- **The first is the first Portal hears from.** If the session holds no command yet, Portal can't tell an agent your agent started from one run by a wrapper such as `npx`, and keeps it while it runs. The next time your own agent starts or clears after that, its conversation takes over.
- **Leaving the agent removes its command.** Once the agent has been gone for 2 minutes and its session is still running, or as soon as you [snooze](sessions.md#snoozing-a-session) the session, it goes back to opening at a shell. An agent that ends along with its session, as in a reboot, keeps its command, and so do three or more that end within seconds of each other, when they are at least half of those running.
- **It comes back where it last worked.** Portal reads the folder from the agent itself, so one that has moved, into a worktree say, comes back there.

A command you set by hand, with no `--from-hook`, belongs to no program and stays until you remove or replace it, or its session goes. An agent that starts in the same session replaces it, but only when no other program stands between that agent and the session's shell: otherwise Portal can't tell which of them the command is for, and keeps it, unless the agent hands over that very command. To let an agent under a wrapper replace it, remove it first with `xctl hook rm --on-resume`.

## When hooks fire

A resume hook fires only when Portal makes a session again from saved state: after a reboot, or once a logout or crash has ended your sessions. Nothing happens on an ordinary detach and reattach, because the session and its process are still alive; running the command then would launch a second copy of a long-running one such as a dev server.

- **What runs is what is registered at that moment.** A hook removed or replaced while its session slept is honoured, and a session with none opens at a login shell.
- **The shell after the command** starts from your profile when nobody opened the session: one brought back by a restart, or by `xctl start`. It takes nothing from whatever ran Portal, which may have been an agent. The command itself reads no profile, so it runs in the environment Portal was run in.
- **It waits for your terminal.** A program can ask, as it starts, what the terminal showing it can do, so the command of a session you open starts once your terminal is attached. If none attaches within 10 seconds it starts anyway. A session brought back with [`xctl start`](commands.md#xctl-start) has a terminal of Portal's own for that moment. What you type meanwhile goes to the command.

## Lazy or eager

A hook resolves to one of two modes:

- **lazy**, the shipped default: the session stays asleep after a reboot, and the command runs when you open it.
- **eager**: the session is brought back with nobody opening it, and the command runs at once. This suits a command that should be running whether or not you look at it.

The mode comes from the registration, if it names one (`xctl hook set --resume-mode eager|lazy`); otherwise from `resume_mode` in [`prefs.json`](configuration.md#prefsjson); otherwise **lazy**. Setting `"resume_mode": "eager"` in `prefs.json` (there is no UI for this setting yet) makes every hook that names no mode of its own eager; a registration pinned `lazy` still waits until its session is opened. To change one hook alone, pin its registration with `--resume-mode`. A session with no hook always stays asleep until you open it. `xctl doctor` reports the install's resume mode.

## Hooks and sessions

**Hooks are keyed by the session's name**, which never changes. Renaming a session sets its [label](sessions.md#labels), from the picker's `r` modal or `xctl rename` inside the session, and leaves the name alone, so a relabelled session still brings its command back after the next reboot.

**A hook goes with its session.** Killing the session, or the session ending for good, removes it. A hook left behind is stale once its key names neither a session zmx lists, answering or not, nor one Portal has saved in `sessions.json`. The save daemon removes stale hooks once an hour, and `xctl doctor --fix` removes them at once.

Both leave every hook alone:

- while a restore runs;
- while no session is listed and none is saved, so a state directory pointed somewhere fresh never costs the hooks in `hooks.json`;
- while the session list, `sessions.json` or the restoring flag can't be read;
- when one sweep would remove three hooks or more that are at least half of `hooks.json`.

Since a hook goes with its session, that last case only happens when `hooks.json` is judged against another state or zmx directory, such as a scratch `PORTAL_STATE_DIR` or `ZMX_DIR` beside the real file, and the log says so with a warning.

Each removed command is written to the log, so it can be copied back out; see [Getting a removed command back](troubleshooting.md#getting-a-removed-command-back). Look before you run `doctor --fix`, which deletes every log from before today. [Troubleshooting](troubleshooting.md#doctor---fix) lists what `doctor --fix` reports when it removes nothing.
