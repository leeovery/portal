# Resume hooks

A resume hook is the command a session runs as it comes back, after you snooze it or your Mac restarts. Set one yourself, or have your coding agent keep its own conversation there. The flags are in [Commands](commands.md#xctl-hook).

- [What a resume hook is](#what-a-resume-hook-is)
- [An agent's conversations](#an-agents-conversations)
- [When hooks fire](#when-hooks-fire)
- [Lazy or eager](#lazy-or-eager)
- [Hooks and sessions](#hooks-and-sessions)

## What a resume hook is

```bash
# Inside the session
xctl hook set --on-resume "npm start"

# Every hook, then remove this session's
xctl hook list
xctl hook rm --on-resume
```

A [sleeping session](sessions.md#sleeping-sessions) comes back in its last working directory, with its scrollback, but not with what was running in it. With a resume hook, it runs that command too, so a dev server or an editor comes back as well.

The command runs as you open the session: from the picker, with `x`, or with [`xctl start`](commands.md#xctl-start). There's nothing to answer first. Until then nothing of the session runs, so a reboot doesn't start every command you ever left open. To have one run by itself after a restart, make it [eager](#lazy-or-eager).

## An agent's conversations

A coding agent resumes a conversation by its id, which only the agent knows, and which changes when you clear it. An agent can run a hook as a conversation starts, and hand it that id. So one line in the agent's settings keeps the session's resume command up to date.

Ask your agent to run [`portal setup`](commands.md#portal-setup-and-portal-agent) and it adds the line for you. For Claude Code it goes in `~/.claude/settings.json`:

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

Have the hook run Portal directly, as this line does. Portal knows the agent by the program that ran the hook, and a script in between, in Python say, hides which agent it was. If you had such a script, this line takes its place: remove the script from the agent's settings. `portal setup` has your agent find one, and ask you first.

The line prints nothing on standard output, always exits 0, and does nothing outside a session. If it stores nothing, the log says why:

```bash
grep -h 'op=set-skipped' \
  ~/.config/portal/state/portal.log.*
```

- **A session keeps one agent's conversation, the first's, while that agent runs.** An agent it starts is ignored. So is one you start beside it, with the first suspended by `Ctrl+Z`. Once the first has ended, the second is kept from when it next starts or clears.
- **The first is the first Portal hears from.** With no command stored yet, an agent your agent started can be that one. Your own agent's conversation takes over the next time it starts or clears after that one ends.
- **Leaving the agent removes its command.** That is once it has been gone for 2 minutes with its session still running, or as soon as you [snooze](sessions.md#snoozing-a-session) the session. The session then comes back at a shell.
- **An agent that ends along with its session keeps its command,** as in a reboot. So do three or more that end within seconds of each other, when they are at least half of those running: Portal takes that for a crash.
- **It comes back where it last worked.** Portal reads the folder from the agent itself, so one that has moved, into a worktree say, comes back there.

**A command you set by hand** belongs to no program. It stays until you remove or replace it, or its session goes. An agent that starts in the same session replaces it, unless the agent runs under a wrapper such as `npx`. Portal can't tell then which of the two the command is for, and keeps it. To let such an agent replace it, remove it first with `xctl hook rm --on-resume`.

## When hooks fire

A resume hook fires only as a [sleeping session](sessions.md#sleeping-sessions) comes back: one you snoozed, or one a reboot, a logout or a crash ended. Nothing happens when you detach from a session and open it again, because its command is still running there.

- **What runs is what is stored at that moment.** Change a hook or remove it while its session sleeps, and that counts. A session with no hook opens at a login shell.
- **It waits for your terminal.** A program can ask, as it starts, what the terminal showing it can do. So the command starts once your terminal is attached, or after 10 seconds if none attaches. What you type meanwhile goes to the command.
- **The command reads no profile.** It runs in the environment Portal was run in. The shell after it starts from your profile alone when nobody opened the session, as with an eager hook or `xctl start`.

## Lazy or eager

A hook resolves to one of two modes:

- **lazy**, the default: the session stays asleep after a restart, and the command runs when you open it.
- **eager**: the first Portal command after a restart brings the session back with nobody opening it, and runs its command at once. This suits a command that should be running whether or not you look at it.

| Set it | For |
|---|---|
| `xctl hook set --resume-mode eager`, with the command | That hook alone |
| `"resume_mode": "eager"` in [`prefs.json`](configuration.md#prefsjson) | Every hook that names no mode of its own |

A hook set with `--resume-mode lazy` waits whatever `prefs.json` says. `xctl doctor` shows the mode in use.

- **A session you snoozed stays asleep,** however eager its hook, until you open it.
- **A session with no hook** always stays asleep until you open it.
- **An eager agent isn't heard.** It starts with nobody there to answer what it asks its terminal, so its session shows `$` until you start the agent again. See [A mark is wrong or missing](troubleshooting.md#a-mark-is-wrong-or-missing).

## Hooks and sessions

**Hooks are keyed by the session's name**, which never changes. Renaming a session sets its [label](sessions.md#labels) and leaves the name alone, so it keeps its hook.

**A hook goes with its session.** Killing the session, or the session ending for good, removes it. A hook left behind is stale once its key names neither a session zmx lists, answering or not, nor one Portal has saved in `sessions.json`. The save daemon removes stale hooks once an hour, and `xctl doctor --fix` removes them at once.

Both leave every hook alone:

- while a restore runs;
- while no session is listed and none is saved, so a state directory pointed somewhere fresh never costs the hooks in `hooks.json`;
- while the session list, `sessions.json` or the restoring flag can't be read;
- when one sweep would remove three hooks or more that are at least half of `hooks.json`.

That last case only happens when `hooks.json` is judged against another state or zmx directory, such as a scratch `PORTAL_STATE_DIR` or `ZMX_DIR` beside the real file. The log says so with a warning.

Each removed command is written to the log, so it can be copied back out; see [Getting a removed command back](troubleshooting.md#getting-a-removed-command-back). Look before you run `doctor --fix`, which deletes every log from before today. [Troubleshooting](troubleshooting.md#doctor---fix) lists what `doctor --fix` reports when it removes nothing.
