<div align="center">

# 🌀 Portal

**The agent-aware session manager for your terminal.**

Running several coding agents at once? Portal keeps them in one list that shows which are working and which are waiting on you. After a restart, open any of them and its conversation carries on where it stopped.

Type `x` to see them all, and press Enter to step into one. Everything keeps running when you close the terminal, so you can pick a session up in another window, or on your phone over SSH. Dev servers and plain shells live in the same list, and anything that can wait can be snoozed until you want it.

[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8.svg)](https://go.dev)
[![Platform: macOS](https://img.shields.io/badge/platform-macOS-lightgrey.svg)](#install)

[Install](#install) · [Quick start](#quick-start) · [Docs](docs/README.md) · [Sessions](docs/sessions.md) · [Resuming](docs/resume.md) · [Commands](docs/commands.md) · [Configuration](docs/configuration.md) · [Troubleshooting](docs/troubleshooting.md)

<br>

<img src="art/portal-agents.webp" alt="Portal's list of sessions with coding agents at work. One asks a question, is answered, and is seen to finish. The Mac restarts, every session is asleep, and that conversation opens again where it was left" width="840">

</div>

---

## Why Portal?

Run a few agents at once and they end up scattered over windows and tabs. You go round them all to find the one that stopped an hour ago to ask you something. Then your Mac restarts, and you're left to remember what was running, and which folder each conversation was in.

- **See which agent needs you.** Each session shows whether its agent is asking you something, waiting for your reply, working or idle, and for how long. Press `s` for the list by state, and the ones that need you come first. The list keeps up with them all while it's open. [The picker](docs/picker.md)
- **Get your conversations back.** A session remembers the conversation its agent is in, with no scripts to write. After a restart, or a week asleep, open the session and Claude Code is back in that conversation, in the folder it was working in. [Resume hooks](docs/resume.md)
- **Answer without losing your place.** `Space` shows a session's live screen beside the list, `Enter` takes you into it, and `Alt+D` brings you back to the list. Open a session on your phone, and your Mac lets it go. [Sessions](docs/sessions.md)
- **Snooze what can wait.** `z` puts a session to sleep, so nothing of it runs. It keeps its place in the list, its scrollback and its conversation until you open it again, or `z` wakes it. [Sessions](docs/sessions.md)
- **Let your agent run Portal.** Ask Claude to start another session on the failing tests while you carry on, or to snooze everything you've finished with. [Commands](docs/commands.md)
- **Keep everything else there too.** A dev server, an editor or a plain shell comes back with its folder, its scrollback in colour and, if you give it one, the command to run. [Resume hooks](docs/resume.md)

Also: [opening by path, alias or zoxide](docs/sessions.md) · [groups of projects](docs/picker.md) · [finding as you type](docs/picker.md) · [several windows at once](docs/picker.md) · [sixteen themes, or your own](docs/theming.md)

[zmx](https://github.com/neurosnap/zmx) keeps the sessions running. Portal lists them, starts new ones in the right folder, saves them as you work and makes them again after a restart.

## Screenshots

<div align="center">
<img src="art/portal-tour.webp" alt="Portal feature tour: the list by state, by group and by most recent, one group shown alone, the preview beside the list, a session snoozed, found and opened again, and one started from the card" width="840">
</div>

The tour: which sessions wait on you, the list by group, one group alone, and a session's screen beside the list. Then one session is snoozed, found and opened again, and another is started from the card. Each still below opens the page that covers it.

|  |  |
|:---:|:---:|
| <a href="docs/picker.md#groups"><img src="art/sessions-by-group.webp" alt="Sessions by group, each heading with how many are under it" width="430"></a><br>**By group** | <a href="docs/picker.md#scrollback-preview"><img src="art/preview.webp" alt="A session asking a question, its screen previewed beside the list" width="430"></a><br>**Preview, beside the list** |
| <a href="docs/resume.md#lazy-or-eager"><img src="art/loading.webp" alt="The loading screen, bringing back two of three sessions" width="430"></a><br>**After a restart, only what you set to eager** | <a href="docs/picker.md#keys"><img src="art/help-modal.webp" alt="Keybindings help modal" width="430"></a><br>**Every key, on `?`** |
| <a href="docs/theming.md"><img src="art/theme-panel.webp" alt="Theme picker over the sessions" width="430"></a><br>**Theme picker** | <a href="docs/picker.md#editing-a-project"><img src="art/edit-project.webp" alt="A project's card, with its name, aliases and group" width="430"></a><br>**Edit project: name, aliases, group** |
| <a href="docs/picker.md#finding-a-session"><img src="art/filtering.webp" alt="Finding a session, sleeping ones among them" width="430"></a><br>**Find as you type, asleep or not** | <a href="docs/picker.md#starting-a-session"><img src="art/new-session.webp" alt="The card that starts a session, listing the folder Portal was opened in, then projects by when they were last used" width="430"></a><br>**Start a session, on `n`** |

<div align="center">
<img src="art/themes.webp" alt="The theme picker previewing each built-in theme over the sessions" width="840">
</div>

The sixteen built-in themes: Tokyo Night, Nord, GitLab, Catppuccin, gruvbox, Rosé Pine and GitHub, each dark and light, with Nord Wave and Horizon. The same screens render in light mode and under `NO_COLOR` (see [Themes](docs/theming.md)).

## Install

You need macOS. With [Homebrew](https://brew.sh), install Portal and [zmx](https://github.com/neurosnap/zmx), which keeps its sessions:

```bash
brew install neurosnap/tap/zmx leeovery/tools/portal
```

Then paste this into Claude Code, or another coding agent:

```text
Set Portal up on this Mac: run portal setup and
follow it. If portal is missing, install it first:
brew install neurosnap/tap/zmx leeovery/tools/portal
```

Your agent does the rest. It leaves alone what's done already, and tells you what it changes:

- **Your shell** gets the line that gives you `x`, which opens Portal, and `xctl`, which runs its other commands.
- **Claude Code's settings** get Portal's line, so [its conversations come back](docs/resume.md#an-agents-conversations) with their sessions. If a script of yours does that already, your agent asks before replacing it.
- **A short skill** lets you ask Claude, from then on, to [list, start, snooze or group](docs/commands.md#portal-setup-and-portal-agent) your sessions.
- **Your terminal's Option key** has to send Alt for [Portal's keys](docs/sessions.md#keys-in-a-session). Your agent asks before it changes that.

When it has finished, start a new shell and type `x`.

<details>
<summary>Set it up yourself</summary>

Install Portal and zmx with the `brew` line above. zmx lives in its own tap, which Homebrew won't add or trust for a dependency, so the line names it beside Portal. Then add this to `~/.zshrc`, or [the line for bash or fish](#shell-integration), and start a new shell:

```bash
eval "$(portal init zsh)"
```

To have an agent's conversations come back too, add [Portal's line](docs/resume.md#an-agents-conversations) to its settings.

With Go 1.26 or later you can build Portal instead:

```bash
go install github.com/leeovery/portal@latest
```

That builds Portal alone. Install zmx 1.0.1 or later separately, with `brew install neurosnap/tap/zmx` or from [zmx's getting started guide](https://zmx.sh/getting-started). [How it works](docs/how-it-works.md) says which zmx Portal refuses, and why.

</details>

To take Portal off again, see [Removing Portal](docs/commands.md#removing-portal).

## Quick start

Once Portal is [set up](#install), in a new shell:

```bash
# The picker. Its list is empty the first time:
# press n, then Enter, for a session in this folder.
# Later, arrows move, / finds and Enter opens.
x

# Claude Code, in a new session at the
# repository's root
x ~/Code/api -e claude

# The same with a plain shell
x ~/Code/api

# Go back to one: search your sessions
x /api

# Name a path, then start sessions by that name
xctl alias set work ~/Code/work
x work

# In a plain session: start a dev server, and have
# it start again when the session comes back
xctl hook set --on-resume "make dev"
make dev

# Is everything well?
xctl doctor
```

A session is named after its project, with a short random ending, such as `api-Rf4TmZ`. `xctl list --long` shows the name beside its label, which is yours to change. `xctl kill` takes the name.

Your sessions are saved as you work, so there's nothing to do before a restart.

While attached, `Alt+D` detaches back to the picker, with the session highlighted, so `Enter` goes back in. On macOS the terminal must send Option as Alt for Portal's keys; see [Keys in a session](docs/sessions.md#keys-in-a-session).

## Shell integration

`portal init` prints two functions: `x` opens Portal, and `xctl` runs its other commands. Add one line to your shell profile, then start a new shell:

```bash
# zsh, in ~/.zshrc
eval "$(portal init zsh)"

# bash, in ~/.bash_profile, or in ~/.bashrc
# if ~/.bash_profile sources that
eval "$(portal init bash)"

# fish, in ~/.config/fish/config.fish
portal init fish | source
```

As you leave Portal, `x` puts your shell in the directory the last session you left was working in. If you attached nothing, it stays where it was. [Commands](docs/commands.md) has the rest.

Name the functions something else with `--cmd`:

```bash
# Creates p and pctl
eval "$(portal init zsh --cmd p)"
```

## How it works

Portal runs `zmx attach` itself and stays running while you're attached, watching for its own keys. Its save daemon, in a hidden session named `_portal-saver`, saves what changes in your sessions, and hears what the agents in them say they're doing.

After a restart, the first command that needs your sessions starts the save daemon again, and brings back the sessions whose [resume hook is eager](docs/resume.md). Every other session is asleep, with nothing of it running, until you open it. [How it works](docs/how-it-works.md) has the whole of it.

## Commands

| Command | What it does |
|---|---|
| [`x`](docs/commands.md#x-open) | Opens the picker, or a session, path, alias or zoxide match; several at once open several windows |
| [`xctl list`](docs/commands.md#xctl-list) | Lists your sessions, running and asleep |
| [`xctl start`](docs/commands.md#xctl-start) | Gets sessions running in the background, leaving your terminal where it is |
| [`xctl snooze`](docs/commands.md#xctl-snooze) | Puts sessions to sleep, to come back when they're opened |
| [`xctl kill`](docs/commands.md#xctl-kill) | Kills a session, keeping it for a week |
| [`xctl rename`](docs/commands.md#xctl-rename) | Sets the current session's label |
| [`xctl current`](docs/commands.md#xctl-current) | Prints the current session's label |
| [`xctl alias`](docs/commands.md#xctl-alias) | Sets, removes and lists path aliases |
| [`xctl group`](docs/commands.md#xctl-group) | Puts projects in groups, one at a time or a folder at a time |
| [`xctl hook`](docs/commands.md#xctl-hook) | Registers, removes and lists resume hooks |
| [`xctl doctor`](docs/commands.md#xctl-doctor) | Reports Portal's health; `--fix` clears out what is stale, and deletes every log from before today |
| [`xctl version`](docs/commands.md#xctl-version) | Prints Portal's version |
| [`xctl theme export`](docs/commands.md#xctl-theme-export) | Prints a theme's file, to start your own from |
| [`portal init`](docs/commands.md#portal-init) | Prints the shell integration |
| [`portal setup`](docs/commands.md#portal-setup-and-portal-agent) | Prints how to set Portal up, for a coding agent to follow |
| [`portal agent`](docs/commands.md#portal-setup-and-portal-agent) | Prints how to use Portal, for a coding agent to follow |
| [`portal uninstall`](docs/commands.md#portal-uninstall) | Stops Portal's save daemon, leaving your sessions and config |

Every command and flag is in [Commands](docs/commands.md).

## Documentation

- [The picker](docs/picker.md): its keys, the session list, finding a session, starting one, editing a project, groups, the scrollback preview, and multi-select
- [Sessions](docs/sessions.md): opening a session, sleeping and snoozing, searching them, aliases and zoxide, keys in a session, and one terminal at a time
- [Resume hooks](docs/resume.md): the command a session runs as it comes back, and keeping an agent's conversation
- [How it works](docs/how-it-works.md): what Portal does with zmx, how it saves your sessions and hears your agents, and what comes back after a restart
- [Commands](docs/commands.md): every command, flag and exit status, and having your agent run Portal
- [Configuration](docs/configuration.md): the config files and their paths, your settings in `config.json`, the attach keys, logging and privacy
- [Themes](docs/theming.md): choosing one, writing your own, and the light and dark pair
- [Custom terminals](docs/custom-terminals.md): `terminals.json` recipes for opening windows on terminals other than Ghostty
- [Coming from an older version](docs/upgrading.md): what changed since 1.1.5, and the tmux version
- [Troubleshooting](docs/troubleshooting.md): sessions that don't come back, marks that are wrong, `xctl doctor`, the messages Portal gives as it starts, and the logs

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
