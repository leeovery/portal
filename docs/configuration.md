# Configuration

This page covers where Portal keeps its files and what each holds. It also covers your settings in `config.json`, logging, and what the saved state means for your privacy.

- [Where Portal keeps its files](#where-portal-keeps-its-files)
- [The files](#the-files)
- [Rebinding the attach keys](#rebinding-the-attach-keys)
- [Agents](#agents)
- [Theme](#theme)
- [Logging](#logging)
- [Privacy](#privacy)

## Where Portal keeps its files

Portal resolves its config directory using XDG: `$XDG_CONFIG_HOME/portal/` if set, otherwise `~/.config/portal/`. Each entry also has an environment variable that takes full precedence.

| File / directory | Purpose | Env override |
|---|---|---|
| [`aliases`](#aliases) | Path aliases | `PORTAL_ALIASES_FILE` |
| [`projects.json`](#projectsjson) | Remembered project directories | `PORTAL_PROJECTS_FILE` |
| [`hooks.json`](#hooksjson) | Per-session resume hooks | `PORTAL_HOOKS_FILE` |
| [`config.json`](#configjson) | Your settings: the theme, the resume mode, the attach keys and your agents | `PORTAL_CONFIG_FILE` |
| [`prefs.json`](#prefsjson) | How you left the picker: its order, its folds and the preview | `PORTAL_PREFS_FILE` |
| [`terminals.json`](#terminalsjson) | How to open a window in your terminal | `PORTAL_TERMINALS_FILE` |
| [`themes/`](#themes) | Drop-in theme files | `PORTAL_THEMES_DIR` |
| [`state/`](#state) | Saved sessions and scrollback, and Portal's log | `PORTAL_STATE_DIR` |

- Two of those overrides end in `_DIR` rather than `_FILE`: `themes/` and `state/` resolve a directory, not a single file.
- A relative path in any of these variables, `XDG_CONFIG_HOME` included, is read against the directory Portal was run from.
- Any of the files may be a symlink, such as one into a dotfiles repository. Portal writes through the link to the file it names, so the link survives Portal's own writes.

## The files

### `aliases`

Path aliases, `key=value`, one per line. `xctl alias` writes it, changing only the line of the alias it sets or removes. Any other line, a comment included, stays as you wrote it. A name can't hold `=` or a line break, and a path you write by hand can start with `~/`. See [Aliases](sessions.md#aliases).

### `projects.json`

Remembered project directories, with their names, and your [groups](picker.md#groups): each one's name, its linked folders, and whether it is hidden. [Edit a project](picker.md#editing-a-project) in the picker, and change groups with [`xctl group`](commands.md#xctl-group).

- **A project is added** the first time you start a session in it. A session there is named from the project's name, and never changes it.
- **A project whose directory is gone is dropped** hourly by the daemon, as the picker opens, and by `xctl doctor --fix`. Its group and the folders linked to it stay.
- **A project on a disk that isn't connected is kept,** if the disk belongs under `/Volumes`. Portal can't tell a disk mounted anywhere else from a directory that's gone.
- **A file Portal can't make sense of is left alone.** Sessions still open, the picker's new-session card says so, and [`xctl doctor`](troubleshooting.md#stale-projects) says why. Until you mend it, no project is remembered. That goes for 1.1.5's file too, which says no version: move it aside, and Portal starts a new one.
- **`projects.json.lock`** appears beside it on the first change, empty, and stays. Portal locks it so two writers can't overwrite each other.

### `hooks.json`

Per-session [resume hooks](resume.md): session name → event → registration.

- An event's value is either the command as a string, or an object carrying the command alongside its settings. Both shapes are permanently valid, neither deprecates the other, and there is no migration between them.
- The writer picks by whether there is anything to carry, so an entry that is only a command stays a plain string, and a hand-edited file keeps the shape you gave it.
- An object can also name the agent a command belongs to, by its processes. [`hook set --from-hook`](resume.md#an-agents-conversations) writes that, so Portal can drop the command once you leave the agent.
- **`hooks.json.lock`** appears beside it on the first change, empty, and stays. Portal locks it so two writers can't overwrite each other.

### `config.json`

Your settings, for you to write. A setting you leave out keeps its default, and so does every one while there is no file:

| Key | What it holds |
|---|---|
| `theme`, or `theme_light` / `theme_dark` | one theme, fixed, or the light and dark pair, which waits while one is fixed; see [Theme](#theme) |
| `resume_mode` | when a resume hook that names no mode of its own runs: `lazy`, as you open its session, or `eager`, by itself after a restart. `lazy` unless you set it; see [Lazy or eager](resume.md#lazy-or-eager) |
| `keys` | the attach keys; see [Rebinding the attach keys](#rebinding-the-attach-keys) |
| `agents` | the agents the new-session card starts; see [Agents](#agents) |

It is yours to keep in your dotfiles. Portal writes to it for one thing, the theme you choose in the [theme picker](theming.md#choosing-a-theme). That changes the theme's lines and leaves the rest of the file exactly as you wrote it. If the file isn't valid JSON, Portal leaves it alone and says it couldn't save the theme.

### `prefs.json`

How you left the picker, which Portal writes as you use it, so that it opens the same way next time:

| Key | What it holds |
|---|---|
| `session_list_mode` | the session list's [order](picker.md#the-session-list) last used: `all`, `by-state`, `by-group` or `most-recent`. Anything else reads as `all` |
| `preview_open` | whether you left the [preview](picker.md#scrollback-preview) open beside the list |
| `folds` | the [headings](picker.md#headings) you have folded: `folded` for groups and `states` for states |

You can delete it whenever you like. The picker goes back to listing every session by name, with nothing folded and the preview closed, and none of your settings is lost. A setting written here isn't read: it goes in [`config.json`](#configjson).

### `terminals.json`

How to open a window in your terminal, for [multi-select](picker.md#multi-select-and-new-windows) and `x` with several targets. Ghostty needs nothing here; any other terminal needs a recipe. You write the file, and Portal only reads it. [Custom terminals](custom-terminals.md) is the full setup guide.

### `themes/`

Drop-in theme files (`<slug>.theme`); see [Themes](theming.md). Portal never creates it: no directory means no drop-ins.

### `state/`

Saved sessions and their scrollback, which [sleeping sessions](sessions.md#sleeping-sessions) come back from. It holds:

| Entry | What it is |
|---|---|
| `sessions.json` | the session index: each session's label, directories and project, the program it runs, when it was made, and when a restart or a crash last stopped them |
| `scrollback/*.bin` | each session's saved scrollback, a new file each time it is made again |
| `scrollback/*.screen` | the last screen of a full-screen program a session was running, for its [preview](picker.md#scrollback-preview), kept the same way |
| `agents.json` | what each session's agent, and each part of its work, last [said it was doing](how-it-works.md#hearing-agents), since when, and which process said so |
| `looked/` | when you last opened or left each session |
| `daemon.pid`, `daemon.version` | which save daemon is running, and its version |
| `saver-seen` | when the save daemon last saw your sessions running, and the id of the boot it was in |
| `bootstrapped` | the record that Portal last started in full, and finished |
| `zmx-dir` | the zmx directory this state belongs to; see [The zmx directory](how-it-works.md#the-zmx-directory) |
| `restoring`, `hydrating/`, `snoozing/` | flags raised while sessions are brought back or put to sleep |
| `*.lock` | lock files |
| `runners/` | an entry and a control socket for each attached Portal, and in `takes/` who last [took each session](sessions.md#one-terminal-at-a-time) |
| `spawn-acks/` | each new window's receipt, removed once it's counted |
| `portal.log`, `portal.log.*` | structured, rotating diagnostics; see [Logging](#logging) |

See [Privacy](#privacy) for what the saved state can hold.

## Rebinding the attach keys

Set `keys` in `config.json` to rebind the keys Portal watches while you're attached. The actions are `detach`, `detach_to_shell`, `kill`, `kill_to_shell`, `snooze` and `snooze_to_shell`, and [Keys in a session](sessions.md#keys-in-a-session) has their default keys. Each takes one key or a list. An empty list turns an action off, and one you leave out keeps its default:

```json
"keys": {
  "detach": ["alt+d", "ctrl+o"],
  "detach_to_shell": "alt+shift+d",
  "kill": [],
  "kill_to_shell": [],
  "snooze": "alt+s",
  "snooze_to_shell": "alt+shift+s"
}
```

A key is one or more of `ctrl`, `alt` and `shift`, then a letter, a digit, a punctuation mark or `f1`–`f12`. It needs `ctrl` or `alt`, so a binding never swallows plain typing. Write the letter in lower case, with `shift` for the shifted key: `alt+d` and `alt+shift+d`, never `alt+D`. Refused:

- `ctrl` with a digit or punctuation mark, whose bytes other keys send too, `ctrl+\` (zmx's own detach key) among them;
- `ctrl+shift+<letter>`, which sends the same bytes as `ctrl+<letter>`;
- shift on a digit or punctuation mark, or a mark typed with Shift such as `!`, whose bytes depend on the keyboard layout;
- `f3` with any modifiers, which reads as a cursor-position report;
- `ctrl+g` (BEL) and `alt+\` (ST), which end a terminal's replies;
- the few letters whose `ctrl` is another key (`ctrl+h`, `ctrl+i`, `ctrl+j` and `ctrl+m` are Backspace, Tab, Linefeed and Enter);
- the few keys that begin an escape sequence, such as `alt+[`.

A key Portal refuses or can't read puts its whole action back to the default, any other keys in its list included. So does a key you set for two actions.

A key you set beats another action's default. Set `detach` to `alt+z`, and `alt+z` detaches, while `snooze` has no key until you give it one. The log and `xctl doctor` name what fell back or lost its key, and why. Changes apply from the next attach.

## Agents

Set `agents` in `config.json` to [start an agent](picker.md#starting-an-agent) from the new-session card, in the order you want them listed:

```json
"agents": [
  { "name": "claude", "run": "claude --name \"$(portal current)\"" },
  { "name": "codex", "run": "codex" }
]
```

- **`name`** is what the card shows.
- **`run`** is what starts it: any command, as you'd type it in your shell, an alias of your own included. `$(portal current)` in it is the session's name, so the first of these names each conversation after its session.

Each needs both, as text. Portal leaves out an entry that lacks either, and uses the rest. The log and `xctl doctor` say which entry was left out and why, by its place in the list, and quote nothing from it. Changes apply from the next time the picker opens.

## Theme

Every colour Portal draws comes from the active theme, painted onto its own canvas so the palette always sits on the surface it was tuned for.

- [Sixteen themes](theming.md#the-built-in-themes) ship, dark and light.
- You pick one for dark terminals and one for light. Portal tells which yours is by asking it what colour its background is, falling back to dark if the terminal doesn't answer. An open picker [follows the terminal](theming.md#how-light-and-dark-is-decided) as it turns from one to the other.
- Press `t` in the picker to choose them, or make one fixed, the same in any terminal: `"theme": "<slug>"` in `config.json`.
- Your own themes are `.theme` files dropped into the themes directory.
- Setting `NO_COLOR` to any non-empty value disables the canvas and renders on your terminal's native colours. With no colour to theme, `t` is unavailable there.

[Themes](theming.md) covers the colour roles, the file format, the naming rules, and how the light/dark pair is set.

## Logging

Portal writes a log you can read, a file for each day, `portal.log.<date>`, in its [state directory](#state). `portal.log` there is a link to today's alone, so `tail -f portal.log` follows it. [Troubleshooting](troubleshooting.md#the-logs) says how to search every day at once.

- **Rotation:** a new file each local day; older files are kept read-only. A day whose file reaches the size cap goes on in `portal.log.<date>.1`, then `.2`, and `portal.log` follows it.
- **Retention:** files older than 30 days are deleted by the first Portal process to log each day, which logs each deletion.
- **`xctl doctor --fix` deletes every log from before today,** whatever `PORTAL_LOG_RETENTION_DAYS` says. If you're after something in an earlier day's log, look for it first.
- **Level:** defaults to `info` (a few lines per meaningful event). Set `PORTAL_LOG_LEVEL=debug` to capture full reconstruction detail when investigating an issue.
- **Commands:** at any level, each logs `process: start`, with its arguments, and `process: exit`, with its exit code and any error. `xctl current`, `xctl hook list`, `portal init`, `portal completion` and tab completion log only a failure, since status lines and shells run them all day.

| Env var | Purpose | Default |
|---|---|---|
| `PORTAL_LOG_LEVEL` | Verbosity: `debug` / `info` / `warn` / `error` | `info` |
| `PORTAL_LOG_ROTATE_SIZE` | Per-day size cap before overflow (`K`/`M`/`G` suffix, e.g. `500M`, `1G`) | `500M` |
| `PORTAL_LOG_RETENTION_DAYS` | Days of rotated logs to keep, `0` to `365`; `0` keeps today's alone | `30` |

A value Portal can't read, such as `warning` for the level or `500MB` for the size, falls back to the default. The log warns of a level or a retention it couldn't read, but not of a size.

## Privacy

Portal saves the scrollback of your sessions to `~/.config/portal/state/`, or where `PORTAL_STATE_DIR` says, so they can come back after a reboot. A full-screen program's last screen is saved too, so the picker can preview it. Only you can read the files: they are written mode `0600`, and their directories `0700`.

- Same local-filesystem trust model as your shell history: anything visible in your terminal can end up in the saved state.
- **No encryption at rest.** If a session displays secrets (tokens, credentials, diffs of sensitive files), they will be captured.
- **The log records commands and config changes verbatim.** It holds no session scrollback, but redact it before you share it in a bug report. It holds:
  - each Portal command you run, with its arguments, but for the few logged only [when they fail](#logging). A command given to `-e` is among them. One given after `--` is not: the log says only how many arguments it had;
  - each resume command registered, and each one removed, however it went;
  - alias values and project paths.
- **None of an agent's own words are recorded.** Of what an agent reports, Portal keeps [what it is doing](how-it-works.md#hearing-agents) and since when.
- There is no per-session opt-out: a session's scrollback, or its full-screen program's screen, is saved whenever it changes, at most once a minute.
