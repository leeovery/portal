<div align="center">

# 🌀 Portal

**Interactive session picker for zmx**

Fast, fuzzy session management from a bare shell, with project memory,
<br>path aliases, reboot-safe restoration, and a keyboard-driven TUI.

[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8.svg)](https://go.dev)
[![Platform: macOS](https://img.shields.io/badge/platform-macOS-lightgrey.svg)](#install)

[Install](#install) · [Quick start](#quick-start) · [Screenshots](#screenshots) · [How it works](#how-it-works) · [Commands](#commands) · [Documentation](#documentation) · [Coming from 1.1.5](#coming-from-115) · [Coming from tmux](#coming-from-the-tmux-version)

<br>

<img src="art/portal-cold.webp" alt="Portal's first launch after a restart: the list with its sessions asleep, one previewed, then opened, where its resume command runs" width="840">

</div>

---

Portal runs at a bare shell and gives you an interactive TUI for picking, creating, and managing [zmx](https://github.com/neurosnap/zmx) sessions. It remembers your projects, resolves paths via aliases and zoxide, auto-detects git roots, and keeps your sessions through a reboot.

After [shell setup](#shell-integration) you drive it through two functions: **`x`** (the picker and opener) and **`xctl`** (subcommands like `list`, `kill`, `alias`). Both names are configurable with `--cmd`.

## Why Portal?

zmx keeps sessions alive; getting back into the right one is the chore. Finding it means `zmx list` and a name you half remember. Starting one in the right place means a `cd`, a `zmx attach` and a name to invent. A reboot takes the lot. Bring them back by hand and every command comes back at once, whether you still need it or not.

Portal folds that into two shell functions and a picker:

- **One verb to get anywhere.** Open a project by path, alias or zoxide (`x work`). Attach a session by name or glob (`x api`, `x 'api-*'`), or [search](docs/sessions.md#searching-your-sessions) by name, directory or project (`x /api`). New sessions start at the git root, and Portal remembers your projects.
- **Reboot-safe sessions.** After a reboot your sessions are all still in the list, asleep. Open one and it comes back in its last working directory, with its ANSI scrollback.
- **Commands come back when you ask.** A session with a [resume hook](docs/resume.md) runs its command again as you open it, so a reboot doesn't start every dev server you ever left open. One you want back at once can be marked eager.
- **Snooze what can wait.** `z` in the list, or `Alt+Z` inside a session, ends what it runs and keeps the rest. [Open it](docs/sessions.md#snoozing-a-session) next week and it goes straight back into its command.
- **A keyboard-driven picker.** It paints its own canvas, with every key on `?`. Six themes ship, matched to your terminal's background unless you pin one; drop-in `.theme` files restyle every screen, and `NO_COLOR` is honoured.
- **What each session is doing.** The list says which agents are asking, finished, working or idle, and for how long. The ones waiting on you come first, and it follows them while it's open.
- **Your agent can run it too.** Ask your coding agent to [start, snooze, list or group](docs/commands.md#portal-setup-and-portal-agent) sessions. `portal agent` tells it how, and `portal setup` tells it how to set Portal up.
- **Groups.** One key orders the list by state, by group or by most recent. Link a folder to a group, and every project under it is in that group, a worktree's sessions with its repository's.
- **Scrollback preview.** `Space` opens any session's screen and scrollback beside the list, kept live while it's open, without attaching.
- **Multi-window open.** `x work api db`, or sessions marked with `m` in the picker, open each in its own terminal window, so a post-reboot window layout is back in one command. Ghostty works out of the box, and other terminals through a [`terminals.json` recipe](docs/custom-terminals.md).
- **One terminal at a time.** Opening a session takes it from any other terminal showing it, so it is drawn for yours from the first frame.

## Screenshots

<div align="center">
<img src="art/portal-tour.webp" alt="Portal feature tour: the list by state and by group, one group shown alone, the preview beside the list, a session snoozed, found and opened again, and one started from the card" width="840">
</div>

The full tour: which sessions wait on you, the list by group, one group alone, and a preview beside the list. Then one session is snoozed, found and opened again, and another is started from the card. Each still below opens the page that covers it.

|  |  |
|:---:|:---:|
| <a href="docs/picker.md#groups"><img src="art/sessions-by-group.webp" alt="Sessions by group, each group counting what its sessions are doing" width="430"></a><br>**By group** | <a href="docs/picker.md#scrollback-preview"><img src="art/preview.webp" alt="A session asking a question, its screen previewed beside the list" width="430"></a><br>**Preview, beside the list** |
| <a href="docs/resume.md#lazy-or-eager"><img src="art/loading.webp" alt="The loading screen, bringing back two of three sessions" width="430"></a><br>**After a restart, only what you marked eager** | <a href="docs/picker.md#keys"><img src="art/help-modal.webp" alt="Keybindings help modal" width="430"></a><br>**Every key, on `?`** |
| <a href="docs/theming.md"><img src="art/theme-panel.webp" alt="Theme picker over the sessions" width="430"></a><br>**Theme picker** | <a href="docs/picker.md#editing-a-project"><img src="art/edit-project.webp" alt="A project's card, with its name, aliases and group" width="430"></a><br>**Edit project: name, aliases, group** |
| <a href="docs/picker.md#finding-a-session"><img src="art/filtering.webp" alt="Finding a session, sleeping ones among them" width="430"></a><br>**Find as you type, asleep or not** | <a href="docs/picker.md#starting-a-session"><img src="art/new-session.webp" alt="The card that starts a session, listing the folder Portal was opened in, then projects by when they were last used" width="430"></a><br>**Start a session, on `n`** |

<div align="center">
<img src="art/themes.webp" alt="The theme picker previewing each built-in theme over the sessions" width="840">
</div>

The six built-in themes: Tokyo Night, Tokyo Night Day, Nord, Nord Wave, GitLab Dark Grey and Horizon. The same screens render in light mode and under `NO_COLOR` (see [Themes](docs/theming.md)).

## Install

You need macOS and **[zmx](https://github.com/neurosnap/zmx)** 1.0.1 or later. [zmx](docs/how-it-works.md#zmx) says what Portal refuses, and why. Building from source needs **Go** 1.26+.

```bash
brew install neurosnap/tap/zmx leeovery/tools/portal
```

zmx lives in its own tap, which Homebrew won't add or trust for a dependency, so the command names it beside Portal. Or, with Go:

```bash
go install github.com/leeovery/portal@latest
```

`go install` builds Portal alone: install zmx separately, with `brew install neurosnap/tap/zmx` or from [zmx's getting started guide](https://zmx.sh/getting-started).

Or have your coding agent set it up: once Portal is installed, ask it to run `portal setup` and follow it.

To take Portal off again, see [Removing Portal](docs/commands.md#removing-portal).

## Quick start

```bash
# In ~/.zshrc: defines x and xctl.
# The bash and fish lines are below.
eval "$(portal init zsh)"

# The picker. Arrows move, / finds, Space previews
# and Enter opens.
x

# A new session at the repository's root
x ~/Code/api

# The same, with a command running in it
x ~/Code/api -e "make dev"

# Later, search your sessions
x /api

# Name a path, then open it by that name
xctl alias set work ~/Code/work
x work

# In a session, the command it comes back to
xctl hook set --on-resume "make dev"

# Is everything well?
xctl doctor
```

Your sessions are saved as you work. After a reboot they are all in the list, asleep, and each comes back as you open it.

While attached, `Alt+D` detaches back to the picker. On macOS the terminal must send Option as Alt for Portal's keys; see [Keys in a session](docs/sessions.md#keys-in-a-session).

## Shell integration

`portal init` prints the shell functions. Add one line to your shell profile:

```bash
# zsh
eval "$(portal init zsh)"

# bash
eval "$(portal init bash)"

# fish
portal init fish | source
```

This defines **`x`**, which launches Portal (the picker, or opening a target), and **`xctl`**, which runs Portal's subcommands (`list`, `kill`, `alias` and the rest).

As you leave Portal, `x` puts your shell in the directory the last session you left was working in. If you attached nothing, it stays where it was. [Where you land](docs/commands.md#x-open) has the rest.

Name the functions something else with `--cmd`:

```bash
# Creates p and pctl
eval "$(portal init zsh --cmd p)"
```

## How it works

Portal runs `zmx attach` itself and stays running while you're attached, watching for its own keys. A daemon in a hidden `_portal-saver` session saves what changes in your sessions, and hears what the agents in them say they're doing.

After a reboot, the first command that needs your sessions brings the saver back, and the sessions whose [resume hook is eager](docs/resume.md#lazy-or-eager). Every other session is asleep, with nothing of it running, until you open it. [How it works](docs/how-it-works.md) has the whole of it.

## Commands

The examples use the default `x` / `xctl` names; with `--cmd p`, use `p` and `pctl`. You can also call the `portal` binary directly.

| Command | What it does |
|---|---|
| [`x`](docs/commands.md#x-open) | Opens the picker, or a session, path, alias or zoxide match; several at once open several windows |
| [`xctl list`](docs/commands.md#xctl-list) | Lists your sessions, running and asleep |
| [`xctl start`](docs/commands.md#xctl-start) | Gets sessions running in the background, leaving your terminal where it is |
| [`xctl snooze`](docs/commands.md#xctl-snooze) | Puts sessions to sleep, to come back when they're opened |
| [`xctl kill`](docs/commands.md#xctl-kill) | Kills a session for good |
| [`xctl rename`](docs/commands.md#xctl-rename) | Sets the current session's label |
| [`xctl current`](docs/commands.md#xctl-current) | Prints the current session's label |
| [`xctl alias`](docs/commands.md#xctl-alias) | Sets, removes and lists path aliases |
| [`xctl group`](docs/commands.md#xctl-group) | Puts projects in groups, one at a time or a folder at a time |
| [`xctl hook`](docs/commands.md#xctl-hook) | Registers, removes and lists resume hooks |
| [`xctl doctor`](docs/commands.md#xctl-doctor) | Reports Portal's health; `--fix` makes the low-stakes repairs, and deletes every log from before today |
| [`xctl version`](docs/commands.md#xctl-version) | Prints Portal's version |
| [`xctl theme export`](docs/commands.md#xctl-theme-export) | Prints a theme's file, to start your own from |
| [`portal init`](docs/commands.md#portal-init) | Prints the shell integration |
| [`portal setup`](docs/commands.md#portal-setup-and-portal-agent) | Prints how to set Portal up, for a coding agent to follow |
| [`portal agent`](docs/commands.md#portal-setup-and-portal-agent) | Prints how to use Portal, for a coding agent to follow |
| [`portal uninstall`](docs/commands.md#portal-uninstall) | Stops Portal's save daemon, leaving your sessions and config |

Every command and flag is in [Commands](docs/commands.md).

## Documentation

- [The picker](docs/picker.md): its keys, the session list, finding a session, starting one, editing a project, groups, the scrollback preview, and multi-select
- [Sessions](docs/sessions.md): opening a session, the search form, aliases and zoxide, keys in a session, and one terminal at a time
- [Resume hooks](docs/resume.md): bringing commands back after a reboot
- [How it works](docs/how-it-works.md): zmx and its directory, the saver, and restoration after a reboot
- [Commands](docs/commands.md): every command and flag
- [Configuration](docs/configuration.md): the config files and their paths, `prefs.json`, the attach keys, logging and privacy
- [Themes](docs/theming.md): the colour roles, the `.theme` format, and the light/dark pair
- [Custom terminals](docs/custom-terminals.md): `terminals.json` recipes for opening windows on terminals other than Ghostty
- [Troubleshooting](docs/troubleshooting.md): `doctor`, `doctor --fix`, the messages Portal gives as it starts, and the logs

## Coming from 1.1.5

Your running sessions, labels, aliases, themes and resume hooks all carry on. A terminal with Portal open keeps the old version until you leave it, so press `Alt+Shift+D` in each and run `x` again. What you'll meet:

- **Nothing resumes until you open it.** The resume panel has gone. After a restart every session is [asleep](docs/sessions.md#sleeping-sessions), and opening one runs its resume command straight away. A session still waiting on the old panel is put to sleep by the first `x`.
- **`resume_mode` still takes `lazy` or `eager`,** and so does a hook of its own. [`lazy`](docs/resume.md#lazy-or-eager), the default, now means asleep until you open it. `eager` still brings the session back and runs its command by itself.
- **Your tags are groups now.** A project is in [one group](docs/picker.md#groups) at most, so one with several tags took its first. The others are groups too, without that project in them. `portal.log` names them, on the lines with `op=migrate`.
- **A resume script of your own gives way to one line.** If your agent runs a script that hands Portal its conversation, take the script out of the agent's settings and put [Portal's own line](docs/resume.md#an-agents-conversations) there. Leave both in, and whichever runs last wins.
- **The Projects page has gone.** `n` opens a card to [start a session](docs/picker.md#starting-a-session) in any project, and `e` edits the highlighted session's project. `x` does nothing on the list.
- **The list has new orders.** `s` steps through by state, by group and most recent. A list you left by tag opens by group, and any other opens by state.
- **Two keys changed under your fingers.** The [preview](docs/picker.md#scrollback-preview) now opens beside the list, and `Shift+↑` and `Shift+↓` scroll it. `k` no longer does: it asks to kill the session.
- **`Alt+Z` snoozes the session you're in.** If you had bound it to another action, that action is back on its default key until you [bind `snooze`](docs/configuration.md#rebinding-the-attach-keys) to something else.
- **`xctl list` prints sleeping sessions too,** after the running ones, so check any script that reads it. `--long` has new columns after the old ones.
- **An agent already running shows `$`,** as a shell does, until you start it again.

1.1.5 can't read `projects.json` once this version has changed it. If you may go back, copy that file first.

## Coming from the tmux version

Coming from the tmux version? This version is incompatible with its saved state: ask your agent to migrate it.

## Contributing

[`CLAUDE.md`](CLAUDE.md) has the house rules: how to build and test, and the invariants the code keeps.

```bash
# Build and run
scripts/scratch-portal

# The unit lane
go test ./...

# The integration lane: real zmx, built binaries
scripts/integration-lane

# Lint
golangci-lint run
```

- **A build runs through `scripts/scratch-portal`,** which gives it a temporary directory for everything. Run any other way, a build that isn't a release refuses to start on your real sessions and files.
- **Tests never touch the real system:** not your files outside their temp directories, your zmx sessions, or any process they didn't start. `CLAUDE.md` says how each boundary is held.
- **The pictures here are recorded** from the picker with every seam faked, never the real binary. [demo/README.md](demo/README.md) says how to record them again.

## License

MIT
