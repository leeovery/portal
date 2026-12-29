<div align="center">

# 🌀 Portal

**Interactive session picker for zmx**

Terminal sessions that run on with no terminal open,
<br>and come back after a restart.

[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8.svg)](https://go.dev)
[![Platform: macOS](https://img.shields.io/badge/platform-macOS-lightgrey.svg)](#install)

[Install](#install) · [Quick start](#quick-start) · [Screenshots](#screenshots) · [How it works](#how-it-works) · [Commands](#commands) · [Documentation](#documentation) · [Coming from 1.1.5](#coming-from-115) · [Coming from tmux](#coming-from-the-tmux-version)

<br>

<img src="art/portal-agents.webp" alt="Portal's list of sessions with coding agents at work. One asks a question, is answered, and is seen to finish. The Mac restarts, every session is asleep, and that conversation opens again where it was left" width="840">

</div>

---

A session is a shell with no window of its own: close the terminal, and what you were running in it carries on. [zmx](https://github.com/neurosnap/zmx) keeps the sessions. Portal lists them, opens them, starts new ones in the right folder, and makes them again after a restart.

After [shell setup](#shell-integration) there are two commands. **`x`** opens the picker or a session, and **`xctl`** has the rest, such as `list` and `kill`.

## Why Portal?

zmx keeps your sessions running, and leaves you to find your way back to them. That means `zmx list`, and picking out a name you half remember. Starting one in the right place takes a `cd`, a `zmx attach` and a name to make up. After a restart they have all gone, with everything you had running in them.

With Portal:

- **`x` gets you anywhere.** Give it a path, an alias or a folder [zoxide](https://github.com/ajeetdsouza/zoxide) knows (`x work`) for a new session at the git root. Give it a session's name, a glob or [a search](docs/sessions.md) (`x api-Rf4TmZ`, `x 'api-*'`, `x /api`) to go back to one.
- **Sessions outlast a restart.** Every one is still in the list afterwards, asleep until you open it. It comes back in the directory you were last in, with its scrollback, colours and all.
- **Commands come back when you ask.** Give a session a [resume hook](docs/resume.md), the command it runs as it comes back. It runs as you open the session, so a restart doesn't start every dev server you ever left open. Set one to eager and it comes back by itself.
- **So do your agent's conversations.** With [one line in its settings](docs/resume.md), a coding agent keeps its session's resume hook on the conversation it's in. The session then opens where you left off. Claude Code is the agent we've tried.
- **Snooze what can wait.** `z` in the list, or `Alt+Z` inside a session, ends what runs in it. The session keeps its place, its scrollback and its resume hook. [Open it](docs/sessions.md) next week, and if it has a hook its command runs again.
- **A keyboard-driven picker.** It paints its own canvas, with every key on `?`. Six themes ship, matched to your terminal's background unless you choose one; drop-in `.theme` files restyle every screen, and `NO_COLOR` is honoured.
- **What each session is doing.** For [the agents that report it](docs/how-it-works.md), the list says which are asking, waiting, working or idle, and for how long. By state puts the ones that need you first, and the list follows them all while it's open.
- **Your agent can run it too.** Ask your coding agent to [start, snooze, list or group](docs/commands.md#portal-setup-and-portal-agent) sessions. `portal agent` tells it how, and `portal setup` tells it how to set Portal up.
- **Groups.** `s` orders the list by name, by state, by group or by most recent. Link a folder to a group, and every project under it is in that group. A git worktree's sessions stay with its repository's.
- **Scrollback preview.** `Space` opens any session's screen and scrollback beside the list, kept live while it's open, without attaching.
- **Several windows at once.** `x 'api-*'` opens each session it matches in its own window, as `m` in the list does those you pick. So one command puts back the windows a restart closed. Ghostty works out of the box, and other terminals through a [`terminals.json` recipe](docs/custom-terminals.md).
- **One terminal at a time.** Open a session here, and any other terminal showing it lets it go, so it's drawn at your terminal's size.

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

The six built-in themes: Tokyo Night, Tokyo Night Day, Nord, Nord Wave, GitLab Dark Grey and Horizon. The same screens render in light mode and under `NO_COLOR` (see [Themes](docs/theming.md)).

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

- **Your shell** gets the line that gives you `x` and `xctl`.
- **The agent's own settings** get Portal's line, so [its conversations come back](docs/resume.md#an-agents-conversations) with their sessions. If a script of yours does that already, it asks before replacing it.
- **A short skill** lets you ask it, from then on, to [list, start, snooze or group](docs/commands.md#portal-setup-and-portal-agent) your sessions.
- **Your terminal's Option key** has to send Alt for [Portal's keys](docs/sessions.md#keys-in-a-session). It asks before it changes that.

Claude Code is the only agent we've tried this with. When it has finished, start a new shell and type `x`.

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

# A new session at the repository's root
x ~/Code/api

# The same, with a command running in it
x ~/Code/api -e "make dev"

# Go back to one: search your sessions
x /api

# Name a path, then start sessions by that name
xctl alias set work ~/Code/work
x work

# In a session, the command it comes back to
xctl hook set --on-resume "make dev"

# Is everything well?
xctl doctor
```

A session is named after its project, with a short random ending, such as `api-Rf4TmZ`. `xctl list --long` shows the name beside its label, which is yours to change. `xctl kill` takes the name.

Your sessions are saved as you work, so there's nothing to do before a restart.

While attached, `Alt+D` detaches back to the picker, with the session highlighted, so `Enter` goes back in. On macOS the terminal must send Option as Alt for Portal's keys; see [Keys in a session](docs/sessions.md#keys-in-a-session).

## Shell integration

`portal init` prints the functions `x` and `xctl`. Add one line to your shell profile, then start a new shell:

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
| [`xctl kill`](docs/commands.md#xctl-kill) | Kills a session for good |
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
- [Configuration](docs/configuration.md): the config files and their paths, `prefs.json`, the attach keys, logging and privacy
- [Themes](docs/theming.md): choosing one, writing your own, and the light and dark pair
- [Custom terminals](docs/custom-terminals.md): `terminals.json` recipes for opening windows on terminals other than Ghostty
- [Troubleshooting](docs/troubleshooting.md): sessions that don't come back, marks that are wrong, `xctl doctor`, the messages Portal gives as it starts, and the logs

## Coming from 1.1.5

Your running sessions, labels, aliases, themes and resume hooks all carry on.

**Before you upgrade,** answer any session still waiting on the old resume panel. This version doesn't know the panel, so one left waiting can end as you open it, and not come back.

**Once you've upgraded,** press `Alt+Shift+D` in each terminal that has Portal open and run `x` again, since it keeps the old version until you leave it. Then move 1.1.5's `projects.json` aside. This version can't read it, and starts a new one:

```bash
mv ~/.config/portal/projects.json \
  ~/.config/portal/projects.json.1.1.5
```

What you'll meet:

- **Nothing resumes until you open it.** The resume panel has gone. After a restart your sessions are [asleep](docs/sessions.md), and opening one runs its resume command straight away.
- **The panel's discard has gone with it.** To drop a sleeping session's command without running it, use `xctl hook rm --on-resume --key <name>`.
- **`lazy` now means asleep until you open it.** It is still the default, in `resume_mode` and for a hook of its own, and [`eager`](docs/resume.md) still runs the command by itself.
- **The list has new orders,** and by project and by tag aren't among them. `s` steps through every session by name, as before, then by state, by group and most recent, and `Tab` does too. By state and by group, the sessions under each heading are by name. To see one project's sessions, find it by name with `/`.
- **The highlight stops on headings,** which it used to pass over. `Enter` or a tap on one folds its sessions away, and opens them again.
- **Finding looks in more.** It is fuzzy as before, and still looks in the label, the name and the directory. Now it looks in the project and the group too, and in sleeping sessions. What you typed whole comes first, in name order, and the letters that matched stand out.
- **Each row starts with [a mark](docs/picker.md)** for what its session is doing. The green dot still says that a session is open in a terminal. The other one, for a session waiting on the resume panel, went with the panel. An agent already running may show `›` and its name, as any other program does, until you start it again.
- **Groups take the place of tags.** Your projects' names and tags stay behind in the old `projects.json`. A project is remembered again as you start a session in it, and you make your [groups](docs/picker.md#groups) afresh.
- **The Projects page has gone.** `n` opens a card to start a session in any project, so a new one in this folder is `n`, then `Enter`. `e` edits the highlighted session's project, and `d` on its card deletes the project. `x` does nothing on the list. With no sessions, Portal opens on the empty list.
- **A glob or a search finds sleeping sessions too.** `x 'api-*'` and `x /api` looked only at running ones, and now bring back those asleep.
- **Leave a session, and the picker opens on it.** The highlight used to start on the first row. It still does where the session's group is hidden, as the list leaves it out.
- **`Alt+Z` snoozes the session you're in,** and so does `Alt+Shift+Z`, which goes to the shell. Neither reaches the program there any more. If you had bound one to another action, it stays that action's, and you can [give `snooze` or `snooze_to_shell`](docs/configuration.md) a key of its own.
- **A resume script of your own gives way to one line.** If your agent runs a script that hands Portal its conversation, take the script out of the agent's settings and put [Portal's own line](docs/resume.md) there. Leave both in, and whichever runs last wins.
- **`xctl list` prints sleeping sessions too,** after the running ones, so check any script that reads it. `--long` has new columns after the old ones.

### The preview's keys

`Space` opens the [preview](docs/picker.md) beside the list, whose own keys still work, and closes it.

| Key | In 1.1.5 | Now |
|---|---|---|
| `j` / `k` | Scroll the preview | `Shift+↓` / `Shift+↑` do. `j` does nothing, and `k` asks to kill the session |

In a terminal under 100 columns wide the preview takes the whole screen, as it did. `Esc` closes it either way, as it did. Over the whole screen `k` does nothing.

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
