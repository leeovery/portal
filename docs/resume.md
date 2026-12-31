# Resume hooks

A resume hook is the command a session runs as it comes back, after you snooze it or your Mac restarts. Set one yourself, or have your coding agent's conversations keep it for you. The flags are in [Commands](commands.md#xctl-hook).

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

The command runs as you open the session: from the picker, with `x`, or with [`xctl start`](commands.md#xctl-start). There's nothing to answer first. Until then nothing of the session runs, so a reboot doesn't start every command you ever left open. To have one run by itself after a restart, set it to [eager](#lazy-or-eager).

## An agent's conversations

A coding agent resumes a conversation by its id, which only the agent knows, and which changes when you clear it. Some agents can run a command of yours as each conversation starts, their start hook, and hand it that id. So one line in the agent's settings keeps the session's resume hook up to date.

**Claude Code** is the only agent we have tried this with. Ask it to run [`portal setup`](commands.md#portal-setup-and-portal-agent) and it adds the line for you, in `~/.claude/settings.json`:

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

It counts from the next conversation you start or clear. Then `xctl hook list` shows the session with its command, which is how you know it worked. To have the conversation come back by itself after a restart, add `--resume-mode eager` to the line. Portal can't hear an agent that came back so, and shows its session as [running](how-it-works.md#programs-portal-cant-hear), under the agent's name, until you start the agent again.

**Another agent** can use the same line if its start hook hands over a JSON object on standard input, with the conversation's id in it as text:

```text
portal hook set --from-hook --on-resume '<cmd> {id}'
```

- Put the agent's own command for going back to a conversation in place of `<cmd>`, and the name its JSON gives the id in place of `id`. Any other member can be filled in the same way.
- Portal quotes what it fills in, so write `{id}` with no quotes of your own. It refuses one in backticks, or in a `$( )` inside double quotes, since the shell would run what the agent handed over.
- **An agent with no such hook** can't tell Portal its conversation. In its session, set the command yourself with `xctl hook set --on-resume`, and set it again when you move to another conversation.

Have the start hook run Portal directly, as these lines do. Portal knows the agent by the program that ran the hook, and a script in between, in Python say, hides it. If you had such a script, this line takes its place: remove the script from the agent's settings. `portal setup` has your agent find one, and ask you first.

The line prints nothing on standard output, always exits 0, and does nothing outside a session. If it stores nothing, the log says why:

```bash
grep -h 'op=set-skipped' \
  ~/.config/portal/state/portal.log.*
```

- **A session keeps one conversation, that of the agent you started first.** While that agent runs, Portal ignores any agent it starts, and any you start beside it with the first suspended by `Ctrl+Z`. Once the first has ended, a second is kept from the next conversation it starts or clears.
- **An agent your agent started can get in first,** if the session had no command yet. Your own agent's conversation replaces it the next time yours starts or clears one after that agent has ended.
- **Leaving the agent removes its command.** That is once it has been gone for 2 minutes with its session still running, or as soon as you [snooze](sessions.md#snoozing-a-session) the session. The session then comes back at a shell.
- **An agent that ends along with its session keeps its command,** as in a reboot. So do three or more that end within seconds of each other, when they are at least half of those running: Portal takes that for a crash.
- **It comes back where it last worked.** Portal reads the folder from the agent itself, so one that has moved, into a worktree say, comes back there.

**To open a conversation by its id,** from a script or another program, run [`portal open --resuming <id>`](commands.md#x-open): it opens the session whose command has that id in it, running or asleep, and fails if there is none.

**A command you set by hand** belongs to no program. It stays until you remove or replace it, or its session goes. An agent's start hook replaces it, unless the agent runs under a wrapper such as `npx`. Portal can't tell then whose command it is, and keeps yours. To let such an agent replace it, remove it first with `xctl hook rm --on-resume`.

## When hooks fire

A resume hook fires only as a [sleeping session](sessions.md#sleeping-sessions) comes back: one you snoozed, or one a reboot, a logout or a crash ended. Nothing happens when you detach from a session and open it again, because its command is still running there.

- **What runs is what is stored at that moment.** Change a hook or remove it while its session sleeps, and that counts. A session with no hook opens at a login shell.
- **It waits for your terminal.** A program can ask, as it starts, what the terminal showing it can do. So the command starts once your terminal is attached, or after 10 seconds if none attaches. [Woken from the picker](picker.md#waking-a-session) or by `xctl start`, it starts straight away, with Portal to answer it. What you type meanwhile goes to the command.
- **The command reads no profile.** It runs in the environment Portal was run in. The shell after it starts from your profile alone when nobody opened the session, as with an eager hook or `xctl start`.

## Lazy or eager

A hook resolves to one of two modes:

- **lazy**, the default: the session stays asleep after a restart, and the command runs when you open it or [wake it](picker.md#waking-a-session).
- **eager**: the first Portal command after a restart brings the session back with nobody opening it, and runs its command at once. This suits a command that should be running whether or not you look at it.

| Set it | For |
|---|---|
| `xctl hook set --resume-mode eager`, with the command | That hook alone |
| `"resume_mode": "eager"` in [`config.json`](configuration.md#configjson) | Every hook that names no mode of its own |

A hook set with `--resume-mode lazy` waits whatever `config.json` says. `xctl doctor` shows the mode in use.

- **A session you snoozed stays asleep,** however eager its hook, until you open or wake it.
- **A session with no hook** always stays asleep until you do.
- **An eager agent isn't heard.** It asks its terminal whether anyone is listening, with nobody there to answer, so its session shows `›` and its name until you start it again. See [A mark is wrong or missing](troubleshooting.md#a-mark-is-wrong-or-missing).

## Hooks and sessions

**Hooks are keyed by the session's name**, which never changes. Renaming a session sets its [label](sessions.md#labels) and leaves the name alone, so it keeps its hook.

**A hook goes with its session.** The session ending for good removes it. A session you kill keeps its hook for the 30 days Portal keeps the session, and runs it if you [open it again](commands.md#xctl-kill). A hook left behind is stale once its key names neither a session zmx lists, answering or not, nor one Portal has saved in `sessions.json`, killed ones included. The save daemon removes stale hooks once an hour, and `xctl doctor --fix` removes them at once.

Both leave every hook alone:

- while sessions are being brought back after a restart;
- while no session is listed and none is saved, so a state directory pointed somewhere fresh never costs the hooks in `hooks.json`;
- while the session list, `sessions.json` or the flag that says a restart's sessions are coming back can't be read;
- when one sweep would remove three hooks or more that are at least half of `hooks.json`.

That last case only happens when `hooks.json` is judged against another state or zmx directory, such as a scratch `PORTAL_STATE_DIR` or `ZMX_DIR` beside the real file. The log says so with a warning.

Each removed command is written to the log, so it can be copied back out; see [Getting a removed command back](troubleshooting.md#getting-a-removed-command-back). Look before you run `doctor --fix`, which deletes every log from before today. [Troubleshooting](troubleshooting.md#doctor---fix) lists what `doctor --fix` reports when it removes nothing.
