# Custom terminals (`terminals.json`)

Opening several sessions at once opens a window for each but one, which takes the
window you're in. You do that with several targets, as in `x 'api-*'`, or with
[`m` in the picker](picker.md#multi-select-and-new-windows). In **Ghostty** it needs no
setting up. Any other terminal needs a recipe in `terminals.json`: the command that
opens one of its windows running a command of Portal's.

Opening one session never needs this.

## When you need it

Every terminal other than Ghostty is unsupported until you add a recipe. Then:

- the picker shows a banner: `⚠ unsupported terminal — <name> · <bundleID>`;
- `x` with several targets opens nothing, nor does `Enter` on several picked with `m`.

Over ssh or mosh there is no window on this machine to open, so no recipe helps there.

## Finding your terminal's identity key

Each recipe is keyed by your terminal's identity. Two ways to read it:

- **The picker banner.** On an unsupported terminal the sessions picker shows
  `⚠ unsupported terminal — <name> · <bundleID>`. The right-hand value is the raw
  macOS bundle id, such as `dev.warp.Warp-Stable`; the left is a friendly name,
  such as `Warp`.
- **`xctl doctor`.** Its `host terminal` line names the detected terminal, and
  whether Portal can open a window in it, such as `Warp (unsupported)` or
  `ghostty (supported)`. It can also read `unsupported (remote session)`, or
  `unsupported (can't tell which terminal Portal is running in)`.

You can key a recipe by any of three forms:

| Form | Example | Notes |
|---|---|---|
| Raw bundle id | `dev.warp.Warp-Stable` | Exact match; the most specific form. |
| Friendly name / alias | `Warp`, `ghostty` | The friendly name, matched exactly, or a built-in Portal alias (`ghostty`, `warp`). |
| Family glob | `dev.warp.Warp-*`, `*` | `*` matches any run of characters; `*` alone is a catch-all. |

**Prefer the bundle id.** The friendly name can differ for one terminal. At a bare
shell it is usually the last part of the bundle id, so iTerm2
(`com.googlecode.iterm2`) is `iterm2`. Inside a session it is the name the app gives
itself. A key on one of those misses the other, where a bundle id, a glob or an alias
matches both.

### Key-matching precedence

Several keys can match the same terminal (say both `dev.warp.Warp-Stable` and
`dev.warp.Warp-*`). Portal always picks the single **most specific** match, in
this order:

1. Exact raw bundle id
2. Friendly name / alias
3. Longer glob (more literal, non-`*` characters wins between two globs)
4. Bare `*`

A recipe that matches Ghostty is used in place of Portal's built-in support for it.

## Recipe shape

The file is `~/.config/portal/terminals.json`. Each entry holds one command, `open`, in
**one** of two forms:

| Form | What it is |
|---|---|
| `argv` | The program that opens a window, with its arguments |
| `script` | A script of yours that opens one |

The file is strict JSON: with a comment in it, or a stray comma, all of it is ignored.

### `argv`: a program and its arguments

Portal runs the program directly, with no shell. Wherever an argument holds
`{command}`, it puts in the line the new window is to run. **At least one argument must
hold it.** The line stays whole inside its argument, so give it to a shell, as here for
Alacritty:

```json
{
  "org.alacritty": {
    "commands": {
      "open": {
        "argv": [
          "open", "-na", "Alacritty", "--args",
          "-e", "sh", "-c", "{command}"
        ]
      }
    }
  }
}
```

We took this from Alacritty's own options and haven't run it. For another terminal, look
in its own documentation for how to open a window that runs a command.

### `script`: a script of yours

Portal runs the script directly, handing it the line the new window is to run as `$1`.
There is no `{command}` here. The path may start with `~`.

```json
{
  "com.example.MyTerm": {
    "commands": {
      "open": {
        "script": "~/.config/portal/myterm.sh"
      }
    }
  }
}
```

```sh
#!/bin/sh
exec myterm --new-window -- sh -c "$1"
```

The script needs its first line, `#!`, and to be executable:

```sh
chmod +x ~/.config/portal/myterm.sh
```

## What the new window is given

The line needs nothing added to it. It runs the same Portal as the window that asked, on
the session or folder to open. It carries your `PATH`, the zmx directory and every
variable Portal reads, and leaves out those that say you're inside a session. So a recipe
sets no variables and reads no profile: it opens a window that runs the line.

## When a recipe doesn't work

A mistake in `terminals.json` never stops the picker. Portal goes on as if the recipe, or
the whole file, weren't there:

| What is wrong | What Portal does |
|---|---|
| There is no file | Nothing: you have no recipes |
| The file can't be read | Ignores it, and logs why |
| It isn't valid JSON, or a value is of the wrong type (`"argv": "open"`) | Ignores all of it, and logs why |
| The entry for your terminal is invalid | Skips it, and logs why |
| Another entry is invalid | Nothing: it checks only the entry for the terminal you're in |

An entry is invalid when:

- it has no `open`;
- its `open` declares both `argv` and `script`, or neither;
- its `argv` has no `{command}` element;
- its `script` path doesn't exist or isn't executable.

With its entry skipped, Ghostty has Portal's own support, and any other terminal is
unsupported. Portal never tries a less specific entry instead. The log has the reason:

```sh
grep -h "spawn:" \
  ~/.config/portal/state/portal.log.*
```

Once your recipe is valid, the `host terminal` line of `xctl doctor` says `(supported)`.

## File location

- Default: `~/.config/portal/terminals.json` (or
  `$XDG_CONFIG_HOME/portal/terminals.json` when `XDG_CONFIG_HOME` is set).
- Override: set `PORTAL_TERMINALS_FILE` to a path. A relative one is read against the
  directory Portal was run from.

Portal reads the file once as the picker opens, and never writes it.
