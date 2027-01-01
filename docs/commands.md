# Commands

This page describes every Portal command: what it does, its flags, and what it prints.

The examples use the default `x` / `xctl` function names that [`portal init`](#portal-init) defines. `x` runs `portal open`, and `xctl <command>` runs `portal <command>`. If you used `--cmd p`, substitute `p` and `pctl`. You can also call the `portal` binary directly. `portal` with no command prints its help; the picker is `portal open`. Any command takes `--help`.

| Group | Command | What it does |
|---|---|---|
| [Opening](#opening) | [`x`](#x-open) | Opens the picker, or a session, path, alias or zoxide match; several targets open several windows. |
| [Sessions](#sessions) | [`xctl list`](#xctl-list) | Lists your sessions, running and asleep. |
| | [`xctl start`](#xctl-start) | Gets sessions running in the background, leaving your terminal where it is. |
| | [`xctl snooze`](#xctl-snooze) | Puts sessions to sleep, to come back when they're opened. |
| | [`xctl kill`](#xctl-kill) | Kills a session, keeping it for 30 days in case you want it back. |
| | [`xctl rename`](#xctl-rename) | Sets the current session's label. |
| | [`xctl current`](#xctl-current) | Prints the current session's label. |
| [Paths](#paths) | [`xctl alias`](#xctl-alias) | Sets, removes and lists path aliases. |
| [Groups](#groups) | [`xctl group`](#xctl-group) | Puts projects in groups, one at a time or a folder at a time. |
| [Resume hooks](#resume-hooks) | [`xctl hook`](#xctl-hook) | Registers, removes and lists resume hooks. |
| [Health](#health) | [`xctl doctor`](#xctl-doctor) | Reports Portal's health. `--fix` clears out what is stale, and deletes every log from before today. |
| | [`xctl version`](#xctl-version) | Prints Portal's version. |
| [Themes](#themes) | [`xctl theme export`](#xctl-theme-export) | Prints a theme's file. |
| [Setting up and taking down](#setting-up-and-taking-down) | [`portal init`](#portal-init) | Prints the shell integration. |
| | [`portal setup`](#portal-setup-and-portal-agent) | Prints how to set Portal up, for a coding agent to follow. |
| | [`portal agent`](#portal-setup-and-portal-agent) | Prints how to use Portal, for a coding agent to follow. |
| | [`portal uninstall`](#portal-uninstall) | Stops Portal's save daemon, leaving your sessions and config. |

**Exit status.** Every command exits with one of these:

| Status | When |
|---|---|
| 0 | It did what you asked. For [`doctor`](#xctl-doctor), no check failed |
| 1 | It failed, and said why on standard error. [`current`](#xctl-current) says nothing, and `doctor`'s report says it |
| 2 | Portal refused the line: an unknown command or flag, a missing argument, or things that don't go together |

- **`x`** exits with the status `zmx attach` gave when a session ends while you're in it.
- **`hook set --from-hook`** always exits 0, so it never stops the program that runs it.

## Opening

### `x` (open)

With no target, `x` opens the picker. With one it opens that session or folder, and with several it opens a window for each. It runs `portal open`.

```bash
# The picker
x

# Back to a session: by its name, by a glob, which
# opens a window for each match, or by a search
x api-Rf4TmZ
x 'api-*'
x /api

# The picker, ready to find
x /

# A new session, at a path or an alias
x ~/Code/shop
x work

# The same, running a command: either form
x ~/Code/shop -e "make dev"
x ~/Code/shop -- npm start

# Three, a window each
x work 'api-*' ~/new

# The session a conversation is in,
# else a new one that picks it up
portal open --resuming 3f9c-11 \
  || portal open -p ~/Code/api \
    -- claude --resume 3f9c-11
```

**What a target finds.** A target with no flag is tried as each of these in turn, and the first match wins: **exact session name → sleeping session → glob → path → alias → zoxide query.**

- A session name attaches it.
- A [sleeping session](sessions.md#sleeping-sessions) is brought back and attached.
- A glob attaches each session it matches, a window each, bringing back those asleep.
- A path, alias or zoxide match makes a new session there, at the git root when there is one.
- A target that finds nothing fails, and the picker doesn't open.

[Opening a session](sessions.md#opening-a-session) has each step in full.

**Session search.** A target beginning with `/` and holding no other `/`, such as `x /port`, searches your sessions, all but the one you're in:

| It finds | What `x` does |
|---|---|
| One match | Opens it, bringing it back first if it's asleep |
| One match, when Portal can't tell that no other matches | Opens the picker finding by the term |
| Several, or none | Opens the picker finding by the term |

`x /` opens the picker with its finding box empty and ready. `x /tmp` is a search too, though `/tmp` is a folder: for a session there, type `x -p /tmp`. A search takes nothing else on its line. See [Searching your sessions](sessions.md#searching-your-sessions).

**Flags.** The first five say what a target is, so nothing else is tried. One that finds nothing fails, and never opens the picker:

| Flag / form | Looks for | What it does |
|---|---|---|
| `-s, --session <name/glob>` | a session | opens it; never makes one |
| `-p, --path <dir>` | a directory, which must exist | makes a session at its git root |
| `-a, --alias <key/glob>` | an alias | makes a session at its directory's git root |
| `-z, --zoxide <query>` | zoxide's best match | makes a session at its git root; fails if zoxide isn't installed |
| `--resuming <word>` | a session whose [resume command](resume.md) has the word in it | opens it; never makes one |
| `-f, --filter <text>` | | always opens the picker, [finding](picker.md#finding-a-session) by the text; not with a target, or with the five above |
| `/<term>` *(a target, not a flag)* | | searches, as above |
| `-e, --exec <cmd>` / `-- <cmd>` | | the command to run in a **new** session; refused for a session there already |

`--resuming` is for a program that knows a conversation by its id, and not the session it is in. The word is one whole word of the command, as a shell would read it, quotes aside and in the same case: an id that only starts with it is another, and one inside another shell's quotes, as in `zsh -ic 'agent --resume 3f9c-11'`, isn't found, since all that's quoted is one word. Of several sessions, a running one comes before one that's asleep, then the one used last, as the picker's most recent order has it. A running session whose agent has ended isn't one, though one whose command you set by hand always is, since Portal doesn't know what program that belongs to. If no session has the word it says so and exits 1, so a script can go on to start its own. Portal keeps the word out of its log.

With no target, `-e` or `--` opens the picker's [new-session card](picker.md#starting-a-session) to ask where. Add `-f` and its text is typed in the card already.

**Where you land.** Leaving Portal puts your shell in the directory the last session you left was working in. If that directory has gone, it is your home directory. If you attached nothing, as when you quit the picker or switched from inside a session, you stay where you were. `x` does the `cd`, since a program can't change its shell's directory, so `portal open` typed directly never moves you.

**Several windows.** Two or more targets, or a glob that matches several sessions, open in a window each, this terminal among them; see [Several sessions at once](sessions.md#several-sessions-at-once).

**Tab completion.** `x <TAB>` offers your session names, sleeping ones among them. `x /po<TAB>` completes the term after the slash, from every session but the one you're in.

- In zsh, completion needs `compinit`, which zsh has only once your profile runs it. Put `portal init` below that line. With no `compinit`, `x` and `xctl` work and complete nothing.
- `x` completes no file names. That needs zsh, fish, or bash 4 or later with `bash-completion`. The `/bin/bash` macOS ships is 3.2, which completes them all the same.

## Sessions

### `xctl list`

Lists your sessions, running ones first, then those [asleep](sessions.md#sleeping-sessions). Portal's own are hidden.

```bash
# Long in a terminal, else names
xctl list

# Every column, then names only
xctl list --long
xctl list --short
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
| 3. Terminal | `attached` while a terminal has it open, else `detached`. `-` for a session that isn't answering |
| 4. Folder | The directory Portal made it in, or the one its work was last in when Portal didn't make it |
| 5. State | What its [agent says it is doing](how-it-works.md#hearing-agents): `working`, `asking`, or `waiting` once it has ended its turn, or while it has nothing under way. `running` for a program that says nothing, such as a build or an agent Portal can't hear. `shell` at its prompt, or where Portal can't tell what it runs, as with `top` or anything under `sudo`, or before its first look: no proof that nothing is going on. `asleep` for a [sleeping session](sessions.md#sleeping-sessions), and `not answering` for one that doesn't answer Portal |
| 6. Started | When it was made, or last brought back. `-` for one not answering |
| 7. Last used | When a terminal last opened or left it: the moment of the listing while one has it open |
| 8. Program | The name of the [program in it](how-it-works.md#programs-portal-cant-hear), such as `npm`, whatever its state. `-` at a prompt, where Portal can't tell, and for a session that is asleep |

Times are UTC, as `2026-10-30T09:15:00Z`. A column Portal doesn't know holds `-`. A label or folder never shifts the columns after it: a newline, a tab, or a run of four spaces in one is shown as fewer spaces.

### `xctl start`

Gets a session running in the background. Nothing opens, and the terminal it is typed in stays where it is, inside a session or out.

```bash
# Bring a sleeping session back
xctl start -s api-Rf4TmZ

# A new session in a folder
xctl start -p ~/Code/api

# A new one, labelled, running a command
xctl start -p ~/Code/api --label "api tests" \
  -- npm test

# Each session a pattern matches
xctl start 'api-*'

# A new session in this folder
xctl start
```

A target is what [`x`](#x-open) takes, found by the same rules, but for a search. A sleeping session is brought back, and a path, alias or zoxide match gets a new session. One already running is left exactly as it is, whoever has it open. Give a script or an agent `-s` or `-p`, never a bare word, which may find something you didn't mean.

| Flag | Description |
|---|---|
| `-s, --session <name/glob>` | A session, running or asleep; never makes one |
| `-p, --path <dir>` | A new session at the directory's git root |
| `-a, --alias <key/glob>` | A new session at the aliased directory's git root |
| `-z, --zoxide <query>` | A new session at the git root of zoxide's best match |
| `--resuming <word>` | The session whose resume command has the word in it, as [`x`](#x-open) finds it; never makes one |
| `--label <text>` | Labels the session it makes; for one new session alone |
| `-- <command>` | What a new session runs; not for a session there already |

Several arguments after `--` reach the program as they were given, and one alone is a line of shell. Your own shell runs it, or `/bin/sh` if Portal can't quote for yours, as for Nushell. The shell you get after it is always your own.

The first five can be repeated and mixed. Targets with no flag are started first, then those of `-s`, `-p`, `-a`, `-z` and `--resuming`, in that order. `start` prints one line for each session, tab-separated, as soon as that session runs:

| Column | What it holds |
|---|---|
| 1. Name | The session's exact name |
| 2. Folder | The folder [`xctl list --long`](#xctl-list) shows for it |
| 3. What was done | `new`, `brought back` or `already running` |

- **A target that finds nothing starts none of them**, and the error names each one that missed. Nor does a line Portal refuses, such as a label for two sessions.
- **One that fails as it starts doesn't stop the rest.** Why goes to standard error, and the exit code is non-zero. A session whose label couldn't be saved is running, and `start` says it has none, the same way.
- **Don't count on a new session having your environment.** It starts as a new terminal window does, from what a login has and your profile. Put a variable for the command in the command: `-- env NAME=value program`. Never put a secret there, since `ps` shows it to other programs: set it in your profile, or in a file the program reads.
- **A session brought back** runs its [resume command](resume.md) in the environment `start` was run in. Only the shell after it starts afresh.
- **A program is heard with nobody watching.** A coding agent asks once, as it starts, whether its terminal reads what it says it's doing. Portal attaches a terminal nobody sees, answers, and leaves. That takes until the program asks, or 10 seconds if it never does, and `start` waits for it.
- **That terminal counts for nobody**, so `xctl list --long` shows the session `detached`. Open it meanwhile and it is yours at once. A raw `zmx attach` you switch into it is drawn at 120 by 24 until you press a key.

### `xctl snooze`

Puts sessions to sleep; see [Snoozing a session](sessions.md#snoozing-a-session).

```bash
xctl snooze api-Rf4TmZ web-x2Lq9b
xctl snooze "api tests" --force
```

| Flag | Description |
|---|---|
| `--force` | Snooze a session whatever it is running |

- **A session goes by its exact name or its exact label**, never by part of one or by a pattern. A label several sessions share snoozes none of them, and the error names them.
- **One the picker would [ask about](sessions.md#snoozing-a-session) is left running**, since the command can't ask: one running a program, one with a program suspended at its prompt, one whose agent is working, and one where Portal can't tell. The line names the program, never its arguments. The command looks as it is about to snooze the session, not when you ran it. `--force` snoozes them all. One that isn't answering can't be snoozed at all, and is left running.
- **The session it is run in** sleeps only if you name it, and goes last. Typed at its prompt, the command itself counts for nothing. In a script, or piped on as in `xctl snooze api-Rf4TmZ | tee log`, it needs `--force`, since something else runs there too.
- It prints one line for each session, tab-separated: the name, then `snoozed` or `already asleep`. Why one wasn't snoozed goes to standard error and stops none of the rest. It exits `0` only if every session you named is asleep.

### `xctl kill`

Kills a session by name, running or [asleep](sessions.md#sleeping-sessions).

```bash
# xctl list --long shows a name beside its label
xctl kill api-Rf4TmZ
```

What runs in it ends at once, and the command never asks first. Portal keeps the session for 30 days, with its label, scrollback, last folder and [resume hook](resume.md), and says so: `Killed api tests. It's under Killed in the picker for 30 days.`

Open it from there and it comes back as it was. Any terminal that had it open, the one you ran this in included, [says it was killed](sessions.md#when-a-session-leaves-your-terminal), and `Enter` there brings it back. Nothing else does: not a restart, however eager its hook, nor its name given to `x` or `xctl start`. After the 30 days it is deleted for good. To put away a session you know you'll want again, [snooze](#xctl-snooze) it.

- **It takes the exact name**, never a label or a pattern. To every command, one you've killed is no session found.
- **A session Portal can't keep is left running,** and the line says why, as when Portal can't write to its state directory. One it could never restore, such as a session whose name ends in `*`, is yours to end: type `exit` in it.
- **One that isn't answering** is told to end all the same, and the line says that it may yet. If it does, it is asleep rather than under Killed.
- **While another Portal is starting,** or bringing a session back, killing a sleeping one waits for it. If the session came back meanwhile, it is killed all the same.
- **Portal's own sessions,** such as `_portal-saver`, are no session found to `kill`, as they are hidden everywhere else.

### `xctl rename`

Sets the label of the session it runs in. Run it inside a session. The label is what the picker shows for the session; the session's name never changes.

```bash
# Label this session "api work"
xctl rename api work

# A label starting with - goes after --
xctl rename -- -wip

# Go back to the session's name
xctl rename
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
# Make or change one, remove it, list them all
xctl alias set work ~/Code/work
xctl alias rm work
xctl alias list
```

`list` prints one to a line, as `work=/Users/you/Code/work`. `rm` of an alias there isn't exits 1.

## Groups

### `xctl group`

Puts projects in groups, which the picker lists sessions by. See [Groups](picker.md#groups).

```bash
# Put every project under a folder in a group
xctl group link harbour ~/Code/harbour
xctl group unlink ~/Code/harbour

# Put one project in a group, whatever its folder's,
# then leave it to its folder again
xctl group add work api
xctl group remove api

# Rename a group, delete one, list them all
xctl group rename work billing
xctl group delete billing
xctl group list
```

- **`link`** and **`add`** make the group if it's new. A folder is linked to one group, so linking it to another moves it.
- **`unlink`** works on a folder that has gone too. One linked to no group is refused, with the folders that are linked.
- **`add`** and **`remove`** take a project Portal remembers, by its name or its path. When several share the name, they change nothing and list the paths to pick from.
- **`rename`** refuses the name of another group.
- **`delete`** leaves the projects, in no group or in their folder's.
- Each prints one line on what changed, such as `harbour is new, with 6 projects`. Asking for what is so already changes nothing and says so. Asking to clear or unlink what isn't there, or for a group or project there isn't, exits 1.
- **`list`** prints one thing to a line, tab-separated, for scripts to read. The first column says what the line is, and the second is the group:

| First column | Then |
|---|---|
| `group` | the group |
| `folder` | the group, and a folder linked to it |
| `project` | the group the project is in, by its own or its folder's (empty for none), the project's name, and its path |

## Resume hooks

### `xctl hook`

Registers the command a session runs when it comes back from [sleep](sessions.md#sleeping-sessions). [Resume hooks](resume.md) says what they do and when they fire.

```bash
# In a session, set its command
xctl hook set --on-resume "npm start"

# Set one that runs by itself after a restart
xctl hook set --on-resume "npm start" \
  --resume-mode eager

# Remove this session's, or any session's
xctl hook rm --on-resume
xctl hook rm --on-resume --key api-Rf4TmZ

# List them all
xctl hook list
```

| Subcommand | Flag | Description |
|---|---|---|
| `hook set` | `--on-resume <cmd>` | Required. The command to run as the session comes back |
| | `--resume-mode <mode>` | `lazy`: run it when the session is opened. `eager`: run it by itself after a restart |
| | `--from-hook` | For a coding agent's start hook, or any program's: fills each `{name}` in the command from the JSON object on stdin, prints nothing on stdout and always exits 0 |
| `hook rm` | `--on-resume` | Required. Remove the on-resume hook |
| | `--key <key>` | The hook key of the entry to remove, taken verbatim; defaults to the current session's name |

- **`hook set`** must be run from inside a session, which keeps one command: setting another replaces it.
- **Leave `--resume-mode` out** and the hook follows `resume_mode` in [`config.json`](configuration.md#configjson). It says nothing of the mode an earlier hook had, so give the mode again with each new command to keep it.
- **`hook set --from-hook`** keeps a program's own resume command, and removes it once you leave that program; see [An agent's conversations](resume.md#an-agents-conversations).
- **`hook rm`** removes the current session's hook. `--key` names another session's, asleep or gone ones among them, and works outside a session. It exits 1 when there was none to remove, so a script can tell.
- **`hook list`** prints one hook to a line, tab-separated: the session's name, the event, the command, the session's label, and the mode. The label is empty for a session that isn't running, and the mode for a hook that names none.

The verb is **`hook`** (singular); **`hooks`** is kept as a permanent silent alias, so `xctl hooks …` scripts keep working.

## Health

### `xctl doctor`

A read-only report on whether Portal is well: zmx, the save daemon, the state directory, hooks and projects. It starts nothing and signals nothing. [Troubleshooting](troubleshooting.md#doctor) explains each line it prints.

```bash
# Report, changing nothing
xctl doctor

# Clear out what is stale, then report again
xctl doctor --fix
```

| Flag | Description |
|---|---|
| `--fix` | Clear out stale hooks and projects, delete every log from before today, then run the diagnosis again; see [`doctor --fix`](troubleshooting.md#doctor---fix) |

It exits 0 unless a check fails, and 1 when one does, so a script can use it to tell. Lines that can't be judged, lines that only inform, and theme advisories never change that. With `--fix`, the exit status is of the second report, after the repairs. A `--fix` that refuses every repair exits 1.

### `xctl version`

Prints the Portal version.

```bash
xctl version
```

## Themes

### `xctl theme export`

Prints a theme's file to stdout, comments and all. This is the way to start your own theme from a built-in: copy one, edit it, drop it in your themes directory. See [Themes](theming.md).

```bash
# Print it
xctl theme export nord

# Start your own from it
mkdir -p ~/.config/portal/themes
cd ~/.config/portal/themes
xctl theme export nord > mine.theme
```

## Setting up and taking down

### `portal init`

Prints the shell integration script, for `eval`: the `x` and `xctl` functions and their tab completions. It takes the shell, `zsh`, `bash` or `fish`. Your shell profile runs it; see [Shell integration](../README.md#shell-integration) for the file. It reads none of Portal's state, so a new shell always gets `x` and `xctl`. `portal completion <shell>` prints the completions of the `portal` command alone.

After upgrading Portal, start a new shell to pick up a changed `x` and its completion. A terminal that had Portal open keeps the old version until you leave it, so press `Alt+Shift+D` in each and run `x` again.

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
# How to set Portal up here
portal setup

# How to run it for you
portal agent
```

Ask your agent to run `portal setup` and follow it. The guide has it:

- check zmx is installed, and new enough;
- add the shell line that gives you `x`;
- add the [start hook](resume.md#an-agents-conversations) that keeps its conversations, for Claude Code;
- save a short skill, which sends it to `portal agent` whenever you ask about your sessions;
- look at whether your terminal sends Option as Alt, for the [keys in a session](sessions.md#keys-in-a-session).

Then ask it for what you want in your own words:

```text
Start a session on the login tests.
Which of my sessions are waiting on me?
Snooze everything in harbour that's waiting.
Put every project under ~/Code/harbour in one group.
```

`portal agent` has it look at `portal list --long` before it touches a session, and use exact names and folders. It asks you before it snoozes a session it can't tell is idle. It is told to put a mistake right with `snooze`, never `kill`. Claude Code is the only agent we have tried them with.

### `portal uninstall`

Stops Portal's save daemon **without touching your saved sessions or config**. The next `x` brings the daemon back. It asks the daemon to stop with SIGTERM, so the daemon saves once more first, and waits up to 8 seconds. A daemon still running then gets SIGKILL. With no daemon running it says so and succeeds. If another Portal is starting the daemon at that moment, it waits for that to finish, then stops the daemon.

Before each signal it checks that the process is Portal's save daemon. If that check fails before the SIGTERM, nothing is sent. If it fails before the SIGKILL, the daemon has had the SIGTERM alone. Either way the session is left and `portal uninstall` exits non-zero, saying which.

```bash
portal uninstall
```

### Removing Portal

Two paths, depending on whether you want to keep your saved state:

- **Keep your state:** run `brew uninstall portal`, or `rm $(which portal)`. Your sessions run on in zmx, which stays installed. So does a save daemon already running, until its `_portal-saver` session ends. Reinstall and Portal picks up where it left off.
- **Remove everything:** run `portal uninstall`, uninstall the binary, then delete the directory `portal uninstall` names. It holds both state and config, and is `~/.config/portal/` unless `XDG_CONFIG_HOME` is set. Anything you moved with a [`PORTAL_*` variable](configuration.md#where-portal-keeps-its-files) is elsewhere.

Take the `portal init` line out of your shell's profile too, and, if you had an agent set Portal up, its start hook and its skill.
