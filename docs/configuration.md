# Configuration

This page covers where Portal keeps its files and what each holds, `prefs.json`, the keys Portal watches while you're attached, the theme setting, logging, and what Portal's saved state means for your privacy.

- [Where Portal keeps its files](#where-portal-keeps-its-files)
- [The files](#the-files)
- [Rebinding the attach keys](#rebinding-the-attach-keys)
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
| [`prefs.json`](#prefsjson) | UI preferences, the resume mode and the attach keys | `PORTAL_PREFS_FILE` |
| [`terminals.json`](#terminalsjson) | Host-terminal window recipes | `PORTAL_TERMINALS_FILE` |
| [`themes/`](#themes) | Drop-in theme files | `PORTAL_THEMES_DIR` |
| [`state/`](#state) | Saved sessions and scrollback, and Portal's log | `PORTAL_STATE_DIR` |

- Two of those overrides end in `_DIR` rather than `_FILE`: `themes/` and `state/` resolve a directory, not a single file.
- A relative path in any of these variables, `XDG_CONFIG_HOME` included, is read against the directory Portal was run from.
- Any of the files may be a symlink, such as one into a dotfiles repository. Portal writes through the link to the file it names, so the link survives Portal's own writes.
- An older Portal kept these files in `~/Library/Application Support/portal/`. Any command that reads one, `xctl doctor` included, moves it to its place here first. It never replaces a file already here, and a file whose own variable is set isn't moved.

## The files

### `aliases`

Path aliases, `key=value`, one per line. `xctl alias` writes it, changing only the line of the alias it sets or removes, so any other line, a comment included, stays as you wrote it. A name can't hold `=` or a line break, and a path you write by hand can start with `~/`. See [Aliases](sessions.md#aliases).

### `projects.json`

Remembered project directories, with their names, and your [groups](picker.md#groups): each one's name and linked folders, and the projects it is set on. Projects are added automatically when you create new sessions, and those whose directory is gone are pruned hourly by the daemon, as the picker opens, and by `xctl doctor --fix`. One on a disk under `/Volumes` that isn't mounted now is kept; a disk mounted anywhere else can't be told from a directory that's gone. A prune leaves groups and their folders alone. [Edit a project](picker.md#editing-a-project) in the picker, and change groups with [`xctl group`](commands.md#xctl-group).

A new session in a remembered project is named from the project's name, and never changes it. Portal won't write to a `projects.json` it can't make sense of, whether the JSON is broken or a field isn't what it expects: sessions still open, the picker's Projects page and new-session card say so, [`xctl doctor`](troubleshooting.md#stale-projects) says why, and nothing is remembered until you mend it.

Portal creates an empty `projects.json.lock` beside it on the first change, which it locks to keep concurrent writers from overwriting each other, and never removes.

A `projects.json` from before groups, whose projects carry tags, reads the same as it will once rewritten: each tag a group, a project's first tag its group. The first change to the file rewrites it so. A Portal from before groups can't make sense of the rewritten file, so it leaves it alone.

### `hooks.json`

Per-session [resume hooks](resume.md): session name → event → registration.

- An event's value is either the command as a string, or an object carrying the command alongside its settings. Both shapes are permanently valid, neither deprecates the other, and there is no migration between them.
- The writer picks by whether there is anything to carry, so an entry that is only a command stays a plain string, and a hand-edited file keeps the shape you gave it.
- Portal creates an empty `hooks.json.lock` beside it on the first change, which it locks to keep concurrent writers from overwriting each other, and never removes.

### `prefs.json`

UI preferences:

| Key | What it holds |
|---|---|
| `session_list_mode` | the session list's [order](picker.md#the-session-list) last used: `by-state`, `by-group` or `most-recent` |
| `preview_open` | whether you left the [preview](picker.md#scrollback-preview) open beside the list |
| `folds` | the groups you have [folded](picker.md#by-group), and those whose sleeping sessions you have opened |
| `theme`, or `theme_light` / `theme_dark` | a pinned theme, or the light/dark pair; see [Theme](#theme) |
| `resume_mode` | `eager` or `lazy`: the install-wide default a resume hook that names no mode of its own inherits; see [Lazy or eager](resume.md#lazy-or-eager) |
| `keys` | the attach keys; see [Rebinding the attach keys](#rebinding-the-attach-keys) |
| `appearance`, `theme_migrated` | Portal's own: an older version's theme setting, and whether it has been carried over. Leave them be |

### `terminals.json`

Host-terminal window recipes for [multi-select](picker.md#multi-select-and-new-windows) and multi-target `x` on custom terminals (Ghostty is built in). User-authored, read-only to Portal. Portal opens host windows natively on Ghostty; for any other terminal, add a recipe. [Custom terminals](custom-terminals.md) is the full setup guide.

### `themes/`

Drop-in theme files (`<slug>.theme`); see [Themes](theming.md). Portal never creates it: no directory means no drop-ins.

### `state/`

Saved sessions and scrollback for automatic restoration on reboot. It holds:

| Entry | What it is |
|---|---|
| `sessions.json` | the session index: each session's label, directories, project and creation, and when a restart or a crash last stopped them |
| `scrollback/*.bin` | each session's saved scrollback, a file per creation |
| `scrollback/*.screen` | the last screen of a full-screen program a session was running, for its [preview](picker.md#scrollback-preview), a file per creation |
| `agents.json` | what each session's agent, and each part of its work, last [said it was doing](how-it-works.md#hearing-agents), since when, and which process said so |
| `looked/` | when you last opened or left each session |
| `daemon.pid`, `daemon.version` | liveness markers |
| `saver-seen` | when the save daemon last saw your sessions running, and the id of the boot it was in |
| `bootstrapped` | the record that the last bootstrap finished |
| `zmx-dir` | the zmx directory this state belongs to; see [The zmx directory](how-it-works.md#the-zmx-directory) |
| `restoring`, `hydrating/`, `snoozing/` | flags |
| `*.lock` | lock files |
| `runners/` | an entry and a control socket per attached Portal, for switching and new windows, and `takes/`, each session's last take's record and the lock its takes hold; see [One terminal at a time](sessions.md#one-terminal-at-a-time) |
| `spawn-acks/` | each new window's receipt, cleaned once its burst counts it |
| `portal.log`, `portal.log.*` | structured, rotating diagnostics; see [Logging](#logging) |

See [Privacy](#privacy) for what the saved state can hold.

## Rebinding the attach keys

Set `keys` in `prefs.json` to rebind the keys Portal watches while you're attached ([Keys in a session](sessions.md#keys-in-a-session) has the defaults). Each action takes one key or a list, an empty list turns it off, and an action you leave out keeps its default:

```json
"keys": {
  "detach": ["alt+d", "ctrl+o"],
  "detach_to_shell": "alt+shift+d",
  "kill": [],
  "snooze": "alt+s"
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

A refused or unparseable key, or one bound to two actions, puts the whole action back to its default, any other keys in its list included. The log and `xctl doctor` say why. Changes apply from the next attach.

## Theme

Every colour Portal draws comes from the active theme, painted onto its own canvas so the palette always sits on the surface it was tuned for.

- Six themes ship: `tokyo-night`, `tokyo-night-day`, `nord`, `nord-wave`, `gitlab-dark-grey`, and `horizon`.
- By default Portal picks a light or dark one by asking your terminal what colour its background is, falling back to dark if the terminal doesn't answer.
- Press `t` in the picker to choose a theme, or set `"theme": "<slug>"` in `prefs.json` to pin one whatever the terminal looks like.
- Your own themes are `.theme` files dropped into the themes directory.
- Setting `NO_COLOR` to any non-empty value disables the canvas and renders on your terminal's native colours. With no colour to theme, `t` is unavailable there.

[Themes](theming.md) covers the colour roles, the file format, the naming rules, and how the light/dark pair is set.

## Logging

Portal writes a structured diagnostic log to `state/portal.log` (under `PORTAL_STATE_DIR`). It is human-readable text. `portal.log` is a symlink to a calendar-daily file (`portal.log.<date>`), so `tail -f portal.log` always follows today's log, and only today's: an earlier day is in its own `portal.log.<date>`. [Troubleshooting](troubleshooting.md#the-logs) says how to search them all.

- **Rotation:** a new file each local day; older files are kept read-only. A day whose file reaches the size cap goes on in `portal.log.<date>.1`, then `.2`, and `portal.log` follows it.
- **Retention:** files older than 30 days are deleted by the first Portal process to log each day, which logs each deletion.
- **`xctl doctor --fix` deletes every log from before today,** whatever `PORTAL_LOG_RETENTION_DAYS` says. If you're after something in an earlier day's log, look for it first.
- **Level:** defaults to `info` (a few lines per meaningful event). Set `PORTAL_LOG_LEVEL=debug` to capture full reconstruction detail when investigating an issue.
- **Commands:** at any level, a command logs `process: start`, with its arguments and the level in use, and `process: exit`, with its exit code and, if it failed, the error. `xctl current`, `xctl hook list`, `xctl init`, `xctl completion` and tab completion, which status lines and shells run constantly, log theirs only when they fail. A command whose exit code is its answer, as `xctl current`'s is outside a session and `xctl doctor`'s is when a check fails, hasn't failed, so it logs no error.

| Env var | Purpose | Default |
|---|---|---|
| `PORTAL_LOG_LEVEL` | Verbosity: `debug` / `info` / `warn` / `error` | `info` |
| `PORTAL_LOG_ROTATE_SIZE` | Per-day size cap before overflow (`K`/`M`/`G` suffix, e.g. `500M`, `1G`) | `500M` |
| `PORTAL_LOG_RETENTION_DAYS` | Days of rotated logs to keep, `0` to `365`; `0` keeps today's alone | `30` |

A value Portal can't read, such as `warning` for the level or `500MB` for the size, falls back to the default. The log warns of a level or a retention it couldn't read, but not of a size.

## Privacy

Portal persists session scrollback to `~/.config/portal/state/` (override with `PORTAL_STATE_DIR`) so it can rehydrate sessions after a reboot. A full-screen program's last screen is saved too, so the picker can preview it. Files are written mode `0600`, directories `0700`.

- Same local-filesystem trust model as your shell history: anything visible in your terminal can end up in the saved state.
- **No encryption at rest.** If a session displays secrets (tokens, credentials, diffs of sensitive files), they will be captured.
- **The log records commands and config changes verbatim.** It holds no session scrollback, but redact it before you share it in a bug report. It holds:
  - each Portal command you run, with its arguments, a command given to `-e` among them, though one after `--` is only counted, but for the few logged only [when they fail](#logging);
  - each resume command you register, and each one removed: by you, gone with its session, left with its agent, or swept as stale;
  - alias values and project paths.
- **None of an agent's own words are recorded.** Of what an agent reports, Portal keeps [what it is doing](how-it-works.md#hearing-agents) and since when.
- There is no per-session opt-out: a session's scrollback, or its full-screen program's screen, is saved whenever it changes, at most once a minute.
