# Commands

This page describes every Portal command: what it does, its flags, and what it prints.

The examples use the default `x` / `xctl` function names that [`portal init`](#portal-init) defines. `x` runs `portal open`, and `xctl <command>` runs `portal <command>`. If you used `--cmd p`, substitute `p` and `pctl`. You can also call the `portal` binary directly. `portal` with no command prints its help; the picker is `portal open`. A line Portal refuses for its command, flags or arguments exits 2.

| Group | Command | What it does |
|---|---|---|
| [Opening](#opening) | [`x`](#x-open) | Opens the picker, or a session, path, alias or zoxide match; several targets open several windows. |
| [Sessions](#sessions) | [`xctl list`](#xctl-list) | Lists your sessions, running and asleep. |
| | [`xctl start`](#xctl-start) | Gets sessions running in the background, leaving your terminal where it is. |
| | [`xctl snooze`](#xctl-snooze) | Puts sessions to sleep, to come back when they're opened. |
| | [`xctl kill`](#xctl-kill) | Kills a session, and everything Portal saved for it. |
| | [`xctl rename`](#xctl-rename) | Sets the current session's label. |
| | [`xctl current`](#xctl-current) | Prints the current session's label. |
| [Paths](#paths) | [`xctl alias`](#xctl-alias) | Sets, removes and lists path aliases. |
| [Groups](#groups) | [`xctl group`](#xctl-group) | Puts projects in groups, one at a time or a folder at a time. |
| [Resume hooks](#resume-hooks) | [`xctl hook`](#xctl-hook) | Registers, removes and lists resume hooks. |
| [Health](#health) | [`xctl doctor`](#xctl-doctor) | Reports Portal's health. `--fix` makes the low-stakes repairs, and deletes every log from before today. |
| | [`xctl version`](#xctl-version) | Prints Portal's version. |
| [Themes](#themes) | [`xctl theme export`](#xctl-theme-export) | Prints a theme's file. |
| [Setting up and taking down](#setting-up-and-taking-down) | [`portal init`](#portal-init) | Prints the shell integration. |
| | [`portal setup`](#portal-setup-and-portal-agent) | Prints how to set Portal up, for a coding agent to follow. |
| | [`portal agent`](#portal-setup-and-portal-agent) | Prints how to use Portal, for a coding agent to follow. |
| | [`portal uninstall`](#portal-uninstall) | Stops Portal's save daemon, leaving your sessions and config. |

## Opening

### `x` (open)

The single session verb: the picker, opening a target, and multi-window bursts all live here. `x` maps to `portal open`.

```bash
x                                    # interactive TUI picker
x api                                # attach the existing session named "api"
x 'api-*'                            # attach every session matching the glob
x /port                              # search your sessions for "port"
x /                                  # open the picker with the filter ready to type
x ~/Code/myproject                   # mint a new session at a path
x myalias                            # resolve alias → mint a new session there
x ~/Code/app -e "make dev"           # mint a session and run a command
x ~/Code/app -- npm start            # alternative command syntax
x work api ~/Code/new                # open three surfaces at once (see below)
```

**Resolution.** A bare target runs the precedence chain, first match wins: **exact session name → sleeping session → glob → path → alias → zoxide query.** A session name attaches; a [sleeping session](sessions.md#sleeping-sessions) is brought back and attached; a glob attaches the sessions it matches, one window each, bringing back those asleep; a path, alias or zoxide match mints a new session there, at the git root when there is one. A target that resolves to nothing fails; there is no fallback to the picker. [Opening a session](sessions.md#opening-a-session) has each step in full.

**Session search.** A positional beginning with `/` and containing no further `/`, such as `x /port`, searches your sessions, bar the one you're in, rather than resolving a target: one match attaches, several or none open the picker filtered by the term, and `x /` opens the picker with the filter ready to type. A single-segment absolute directory typed without a trailing slash, such as `x /tmp`, searches too; mint there with `x -p /tmp`. A search composes with nothing else on its line. See [Searching your sessions](sessions.md#searching-your-sessions).

**Domain pins** skip the chain and force one domain. A pin that misses hard-fails without popping the picker. `-f`, `/<term>` and `-e`/`--` are not pins:

| Flag / form | Pins to | Behaviour |
|---|---|---|
| `-s, --session <name/glob>` | session | attach; never mints |
| `-p, --path <dir>` | path | mint at the directory's git root (the directory must exist) |
| `-a, --alias <key/glob>` | alias | mint at the aliased directory's git root |
| `-z, --zoxide <query>` | zoxide | mint at the git root of zoxide's best match (errors if zoxide isn't installed) |
| `-f, --filter <text>` | — | skip resolution, open the picker pre-filtered (mutually exclusive with any target or pin) |
| `/<term>` *(positional, not a flag)* | — | open the picker pre-filtered by the term, or attach outright when exactly one session matches |
| `-e, --exec <cmd>` / `-- <cmd>` | — | command to run in a **freshly minted** session (never an attach target); with no target, the picker's [new-session card](picker.md#starting-a-session) asks where, `-f`'s text typed in it |

**Where you land.** Leaving Portal leaves your shell in the directory of the last session you left, where its work runs as you leave Portal: your home directory if that has gone, and where you were if you attached nothing, such as a picker quit at once or a switch from inside a session. `x` does the `cd`, since Portal can't change its shell's directory, so calling `portal open` directly leaves you where you were.

**Multi-window bursts.** Two or more targets, or one glob expanding to several sessions, open each in its own window, this terminal among them; see [Several sessions at once](sessions.md#several-sessions-at-once).

**Tab completion.** Tab after the session-opening function asks Portal for `open`'s completions: `x <TAB>` offers your session names, sleeping ones' among them, and `x /po<TAB>` completes the term after the slash against the sessions a search can reach (every session but the one you are attached to, since a search never lands you back where you already are), leaving the slash in place. A shell has this only once it has evaluated the current output of `portal init`: start a new shell, or run the `eval` in your profile again. The `/term` form itself is `portal open`'s own parsing, and doesn't depend on the shell integration. A path argument after the function does not fall through to filename completion. Switching that fallback off needs a shell that supports it: bash 4+ with `bash-completion`, zsh, or fish. macOS's stock `/bin/bash` 3.2 can't, so filenames still complete there.

## Sessions

### `xctl list`

Lists your sessions, running ones first, then those [asleep](sessions.md#sleeping-sessions). Portal's own are hidden.

```bash
xctl list                            # auto-detect format
xctl list --long                     # full details
xctl list --short                    # names only
```

| Flag | Description |
|---|---|
| `--long` | Full session details, in the columns below |
| `--short` | Session names only, one per line |

With neither flag, the long form goes to a terminal and names alone go to a pipe. `--long` and `--short` can't be given together.

The long form is for scripts and agents to read too. Its columns are four spaces apart, and each keeps its place:

| Column | What it holds |
|---|---|
| 1. Name | The session's name, which never changes |
| 2. Label | Its [label](sessions.md#labels), or its name when it has none |
| 3. Terminal | `attached` while a terminal has it open, else `detached` |
| 4. Folder | The directory Portal made it in, or the one its work was last in when Portal didn't make it. A newline or tab in it, or four or more spaces in a row, shows as fewer spaces, so it can't shift the columns after it |
| 5. State | What its [agent says it is doing](how-it-works.md#hearing-agents): `working`, `asking`, `finished` or `idle`. `shell` when nothing has said, whatever runs there: a build, or an agent Portal can't hear. `asleep` for a [sleeping session](sessions.md#sleeping-sessions) |
| 6. Started | When it was made, or last brought back |
| 7. Last used | When a terminal last opened or left it: the moment of the listing while one has it open |

Times are UTC, as `2026-10-30T09:15:00Z`. A column Portal doesn't know holds `-`. A session that doesn't answer has its name, then `not answering`, and nothing more.

### `xctl start`

Gets a session running in the background. Nothing opens, and the terminal it is typed in stays where it is, inside a session or out.

```bash
xctl start -s api-Rf4TmZ                                  # bring a sleeping session back
xctl start -p ~/Code/api                                  # a new session in a folder
xctl start -p ~/Code/api --label "api tests" -- npm test  # ...labelled, running a command
xctl start 'api-*'                                        # each session a pattern matches
xctl start                                                # a new session in this folder
```

A target is what [`x`](#x-open) takes, found by the same rules, but for a search. A sleeping session is brought back, a path, alias or zoxide match gets a new session, and one already running is left exactly as it is, whoever has it open. Give a script or an agent `-s` or `-p`, never a bare word, which may find something you didn't mean.

| Flag | Description |
|---|---|
| `-s, --session <name/glob>` | A session, running or asleep; never makes one |
| `-p, --path <dir>` | A new session at the directory's git root |
| `-a, --alias <key/glob>` | A new session at the aliased directory's git root |
| `-z, --zoxide <query>` | A new session at the git root of zoxide's best match |
| `--label <text>` | Labels the session it makes; for one new session alone |
| `-- <command>` | What a new session runs. Several arguments reach the program as they were given; one alone is a line of shell. Your own shell runs it, or `/bin/sh` where Portal can't quote for yours, as for Nushell; the shell after it is always your own. It can't be given to a session there already |

The four pins can be repeated and mixed. Targets with no flag are started first, in turn, then those of `-s`, of `-p`, of `-a` and of `-z`. `start` prints one line for each session, tab-separated, as soon as that session runs:

| Column | What it holds |
|---|---|
| 1. Name | The session's exact name |
| 2. Folder | The folder [`xctl list --long`](#xctl-list) shows for it |
| 3. What was done | `new`, `brought back` or `already running` |

- **A target that finds nothing starts none of them**, and the error names each one that missed. Nor does a line Portal refuses, such as a label for two sessions.
- **One that fails as it starts doesn't stop the rest.** Why goes to standard error, and the exit code is non-zero. A session whose label couldn't be saved is running, and `start` says it has none, the same way.
- **Don't count on the session having your environment.** One `start` makes is what a new terminal window gives: it starts from what a login has (`PATH`, `HOME` and the like, and Portal's own variables), and its command, then its shell, read your profile. So put a variable for the command in the command: `-- env NAME=value program`. Never put a secret there, since `ps` shows a command's line to other programs: set it in your profile, or in a file the program reads. One it brings back runs its [resume command](resume.md) in the environment `start` was run in, and only the shell after it starts afresh.
- **A program is heard with nobody watching.** A coding agent asks once, as it starts, whether its terminal reads what it says it's doing. So Portal attaches a terminal of its own that nobody sees, answers, and leaves. That takes until the program asks, and at most 10 seconds, so a command that never asks holds `start` up for all 10. Open the session meanwhile and it is yours at once. For those seconds `xctl list --long` shows it `attached`, and a raw `zmx attach` you switch into it is drawn at 120 by 24 until you press a key.

### `xctl snooze`

Puts sessions to sleep; see [Snoozing a session](sessions.md#snoozing-a-session).

```bash
xctl snooze api-Rf4TmZ web-x2Lq9b
xctl snooze "api tests" --force
```

| Flag | Description |
|---|---|
| `--force` | Snooze a session even while its agent is working |

- **A session goes by its exact name or its exact label**, never by part of one or by a pattern. A label several sessions share snoozes none of them, and the error names them.
- **One whose agent is working is left running**, or with any part of it working, since the command can't ask first as the picker does. It looks as it is about to snooze the session, not when you ran it. So is one where Portal can't tell. `--force` snoozes both. One that isn't answering can't be snoozed at all, and is left running.
- **The session it is run in** sleeps only if you name it, and goes last.
- It prints one line for each session, tab-separated: the name, then `snoozed` or `already asleep`. Why one wasn't snoozed goes to standard error and stops none of the rest. It exits `0` only if every session you named is asleep.

### `xctl kill`

Kills a session by name.

```bash
xctl kill myproject
```

A kill is final: the session's saved state, scrollback and resume hooks are removed, and it does not come back after a reboot. A [sleeping session](sessions.md#sleeping-sessions) is discarded the same way, and the kill says so. While another Portal is starting or bringing a session back, the kill waits for it first, and kills the session outright if it came back meanwhile. Portal's own `_`-prefixed sessions, such as `_portal-saver`, are no session found to `kill`, as they are hidden everywhere else.

### `xctl rename`

Sets the label of the session it runs in. Run it inside a session. The label is what the picker shows for the session; the session's name never changes.

```bash
xctl rename api work                 # label the current session "api work"
xctl rename -- -wip                  # a label starting with - goes after --
xctl rename                          # reset the label to the session's name
```

Empty text, or the session's own name, resets the label to the name. A label holding a control or formatting character is refused; see [Labels](sessions.md#labels).

### `xctl current`

Prints the label of the session it runs in, or its name when it has no label. Outside a session it prints nothing and exits 1, so a status line or prompt reading it shows nothing there.

```bash
xctl current
```

## Paths

### `xctl alias`

Manages path aliases for quick session access. See [Aliases](sessions.md#aliases).

```bash
xctl alias set work ~/Code/work      # create alias
xctl alias rm work                   # remove alias
xctl alias list                      # list all aliases
```

## Groups

### `xctl group`

Puts projects in groups, which the picker lists sessions by. See [Groups](picker.md#groups).

```bash
xctl group link harbour ~/Code/harbour   # put every project under a folder in a group
xctl group unlink ~/Code/harbour         # unlink the folder
xctl group add work api                  # put one project in a group, whatever its folder's
xctl group remove api                    # clear its own group, leaving it in its folder's, if any
xctl group rename work billing           # rename a group
xctl group delete billing                # delete a group, leaving its projects
xctl group list                          # list groups and projects
```

- **`link`** and **`add`** make the group if it's new. A folder is linked to one group, so linking it to another moves it.
- **`unlink`** works on a folder that has gone too. One linked to no group is refused, with the folders that are linked.
- **`add`** and **`remove`** take a project Portal remembers, by its name or its path. When several share the name, they change nothing and list the paths to pick from.
- **`rename`** refuses the name of another group.
- Each prints one line on what changed, such as `harbour is new, with 6 projects`. Asking for what is so already changes nothing and says so. Asking to clear or unlink what isn't there, or for a group or project there isn't, exits non-zero.
- **`list`** prints one thing to a line, tab-separated, for scripts to read. The first column says what the line is, and the second is the group:

| First column | Then |
|---|---|
| `group` | the group |
| `folder` | the group, and a folder linked to it |
| `project` | the group the project is in, by its own or its folder's (empty for none), the project's name, and its path |

## Resume hooks

### `xctl hook`

Registers per-session commands to bring back after a reboot. [Resume hooks](resume.md) says what they do and when they fire.

```bash
xctl hook set --on-resume "npm start"                      # register a resume hook
xctl hook set --on-resume "npm start" --resume-mode lazy   # register it pinned to a resume mode
xctl hook rm --on-resume                                   # remove the current session's hook
xctl hook rm --on-resume --key 'api-Rf4TmZ'                # remove the entry under any hook key, verbatim (works outside a session)
xctl hook list                                             # list hooks
```

| Subcommand | Flag | Description |
|---|---|---|
| `hook set` | `--on-resume <cmd>` | Required. The command to bring back when the session is restored |
| | `--resume-mode <mode>` | `eager` or `lazy`: the resume mode this registration is pinned to |
| | `--from-hook` | For the start hook of a program such as a coding agent: fills each `{name}` in the command from the JSON object on stdin, prints nothing on stdout and always exits 0 |
| `hook rm` | `--on-resume` | Required. Remove the on-resume hook |
| | `--key <key>` | The hook key of the entry to remove, taken verbatim; defaults to the current session's name |

- **`hook set`** must be run from inside a session. `--resume-mode` takes `eager` or `lazy` and nothing else; any other value is refused and nothing is written. A registration carries eager, lazy or nothing, and one carrying nothing follows the install-wide `resume_mode` in [`prefs.json`](configuration.md#prefsjson). Leaving `--resume-mode` out writes a registration that names no mode, whatever its predecessor carried, so pass the mode again alongside the command to keep a pin.
- **`hook set --from-hook`** keeps a program's own resume command, and removes it once you leave that program; see [An agent's conversations](resume.md#an-agents-conversations).
- **`hook rm`** defaults to the current session's name, but `--key` removes the entry under any hook key, taken verbatim, including sessions that no longer exist. It exits non-zero when it removes nothing (a missing entry, or a session with no hook of its own), so a scripted caller can tell a real removal from a no-op.
- **`hook list`** prints one hook to a line, tab-separated: the key, the event, the command, the session's label (empty if no live session carries the key), and the registration's resume mode (`eager`, `lazy`, or empty when it follows the install).

The verb is **`hook`** (singular); **`hooks`** is kept as a permanent silent alias, so `xctl hooks …` scripts keep working.

## Health

### `xctl doctor`

A read-only health report across Portal's resurrection machinery, from zmx and the saver to the state directory, hooks and projects. It starts nothing and signals nothing. [Troubleshooting](troubleshooting.md#doctor) explains each line it prints.

```bash
xctl doctor              # health report
xctl doctor --fix        # repair, delete old logs, then re-diagnose
```

| Flag | Description |
|---|---|
| `--fix` | Make the low-stakes repairs, delete every log from before today, then run the diagnosis again; see [`doctor --fix`](troubleshooting.md#doctor---fix) |

It exits `0` unless a check fails, non-zero when one does, so it serves as a scriptable health gate. Lines that can't be judged, lines that only inform, and theme advisories never affect the exit code. With `--fix`, the exit code reflects the state after the repairs, and a `--fix` that refuses every repair exits non-zero.

### `xctl version`

Prints the Portal version.

```bash
xctl version
```

## Themes

### `xctl theme export`

Prints a theme's file to stdout, comments and all. This is the way to start your own theme from a built-in: copy one, edit it, drop it in your themes directory. See [Themes](theming.md).

```bash
xctl theme export nord                                    # print it
mkdir -p ~/.config/portal/themes
xctl theme export nord > ~/.config/portal/themes/mine.theme
```

## Setting up and taking down

### `portal init`

Prints the shell integration script, for `eval`: the `x` and `xctl` functions and their tab completions, `x` changing to the directory of the last session you left as Portal exits. It takes the shell, `zsh`, `bash` or `fish`. You call it through the `portal` binary directly. It reads no state, so a new shell's `eval` keeps defining `x` and `xctl` whatever the state directory holds.

A shell keeps the functions it evaluated, so after upgrading Portal, start a new shell, or run the `eval` again, to pick up a changed `x`.

```bash
portal init zsh
portal init bash --cmd p
```

| Flag | Description |
|---|---|
| `--cmd <name>` | Name the functions `<name>` and `<name>ctl` rather than `x` and `xctl`; `portal` is refused, since a function of that name would hide the binary |

### `portal setup` and `portal agent`

Two guides for a coding agent, as plain text. Neither starts, changes or reads anything of yours.

```bash
portal setup             # how to set Portal up on this machine
portal agent             # how to list, start and snooze sessions for you
```

Ask your agent to run `portal setup` and follow it. It checks zmx, adds the shell line, adds the [start hook](resume.md#an-agents-conversations) that keeps the agent's conversations, and saves a short skill that sends the agent to `portal agent` whenever you ask it about your sessions. Claude Code is the agent it has been tried with.

### `portal uninstall`

Stops Portal's save daemon **without touching your saved sessions or config**. It asks the daemon to stop with SIGTERM, so the daemon saves once more first, and waits up to 8 seconds; a daemon still running then gets SIGKILL. Once the daemon has exited, its `_portal-saver` session ends. Saved sessions and all config are left in place, and the next `x`/`portal open` brings the daemon back, so it means "stop Portal's machinery now," not "destroy my data." With no daemon running it says so and succeeds. If another Portal command is starting the daemon at that moment, it waits for that to finish, then stops the daemon that command started.

Before each signal it checks that the process is Portal's save daemon. If that check fails before the SIGTERM, nothing is sent; if it fails before the SIGKILL, the daemon has had the SIGTERM but not the SIGKILL. Either way the session is left and `portal uninstall` exits non-zero, saying which.

```bash
portal uninstall
```

#### Removing Portal

Two paths, depending on whether you want to keep your saved state:

- **Remove the binary:** `brew uninstall portal` or `rm $(which portal)`. `brew uninstall portal` leaves zmx installed, as Homebrew leaves a dependency. Either way your sessions keep running in zmx, and a save daemon already running keeps running until its `_portal-saver` session ends. Your saved state is preserved, and reinstalling picks up where it left off.
- **Explicit teardown:** run `portal uninstall`, which stops the save daemon once it has saved. It touches **none of your files**: saved sessions and all config are left in place, and running `x` again brings the daemon back. To remove Portal completely, run `portal uninstall`, then uninstall the binary and delete the directory `portal uninstall` names, which holds both state and config. It is `~/.config/portal/` unless `XDG_CONFIG_HOME` is set. Anything you moved with a [`PORTAL_*` variable](configuration.md#where-portal-keeps-its-files) is elsewhere.
