# Themes (`.theme` files)

A Portal theme is one palette: 19 named colour roles in a flat `key = value`
file. Everything Portal draws resolves through those 19 roles. No part of the
interface carries a colour of its own, so a new palette restyles all of it.

The themes Portal ships with are ordinary `.theme` files, read by the same parser
as one you write yourself. A built-in has no privileges a drop-in lacks: same
keys, same rules, same result.

One file is one palette, and a palette is light or dark by virtue of the colours
in it. A light theme and a dark theme are two separate files.

## The 19 roles

These names are the contract between your file and Portal. All 19 must be
present, since Portal has no default for one you leave out.

Roles are named for what they **mean** and how **prominent** they are, never for
a hue or for one place they are drawn. `state.destructive` stays true in any
palette, and Portal uses each role in several places. Two are named after another
token, `text.on-selection` and `text.on-attention`, because their job is to stay
legible on that tint.

The use-sites below illustrate each role. They are not an inventory of every
place it appears.

### Text ramp

Six of the seven roles in this section form a single ramp, ordered here from
**brightest to faintest**:

`text.primary` → `text.secondary` → `text.tertiary` → `text.muted` →
`text.subtle` → `text.faint`

Each step should recede a little further than the one before it. The order you
write the keys in doesn't matter.

The seventh, `text.on-selection`, is not a step on the ramp. Choose it to read
against the selection tint.

| Token | Role |
|---|---|
| `text.primary` | The brightest text. Session names, the selected one's among them, the `PORTAL` wordmark, card titles. |
| `text.secondary` | One step down. What each key does, in the help. |
| `text.tertiary` | Mid-ramp. The names of idle and shell sessions, the place and age on the selected row, a card's values while you're elsewhere in it, completed loading steps. |
| `text.muted` | Supporting detail, read at a glance. Paths, counts, ages, footer labels, a sleeping session's name. |
| `text.subtle` | De-emphasised but still readable. The asleep heading and line, `▼ 14 more`, `+ add`, loading steps not yet reached. |
| `text.faint` | Decorative only. Inactive page dots, a loading step's glyph before its turn. |
| `text.on-selection` | The order in use, the highlighted name in the theme picker, and the notices drawn on the same tint. Choose it to read against `bg.selection`. |

`text.faint` never carries anything you must read, so pick something visible but
plainly receding. Portal's own themes keep it *below* the legibility threshold
every other text role has to clear.

### Accents and states

Accents keep meaning names rather than weight names, because choosing a value for
one means knowing what the colour signifies.

| Token | Role |
|---|---|
| `accent.primary` | The primary accent, and the most used. The cursor, the selector bar, group headings, the mark of a session picked, a focused field's label, the active page dot, the loading bar. |
| `accent.key` | The keys named in the footer, the help and the cards. |
| `accent.mode` | Something under way. A working session, the loading step in progress. |
| `accent.attention` | The warm one. A session asking you something, a notice's bar, the `⚠` warning glyph. |
| `state.positive` | Done. A finished session, a loading step ticked off. |
| `state.destructive` | Kill and delete, the `▲` marker, a loading step that failed. |

### Surfaces

Backgrounds, the one border role, and the text that sits on a tint.

| Token | Role |
|---|---|
| `canvas` | The backdrop Portal paints on every cell, window gutter included. This is the value that makes a theme light or dark, and every other role is chosen to read against it. |
| `bg.selection` | The tint behind the selected row, the order in use, and some notices. |
| `bg.attention` | The band behind a warning flash. |
| `bg.subtle` | A low neutral fill — the unfilled part of the loading bar. Nothing is drawn on top of it. |
| `border` | One role for every rule and frame: the title rule, the footer rule, the preview's box, modal panel frames, and edit-modal chips. |
| `text.on-attention` | The message inside a warning flash. Choose it to read against `bg.attention`, the tint it sits on. |

## Example theme

A complete theme — every key Portal requires, with a real value. Copy it and
change the colours. These are the values of Portal's dark built-in.

```ini
# Tokyo Night — https://github.com/tokyo-night/tokyo-night-vscode-theme
#
# Portal's dark built-in, reproduced here in full as a starting point.

# Text ramp, bright to faint.
text.primary = #C0CAF5
text.secondary = #A9B1D6
text.tertiary = #828BB8
text.muted = #737AA2
text.subtle = #535C86
text.faint = #3B4261
text.on-selection = #FFFFFF

# Accents and states.
accent.primary = #BB9AF7
accent.key = #7AA2F7
accent.mode = #7DCFFF
accent.attention = #FF9E64
state.positive = #9ECE6A
state.destructive = #F7768E

# Surfaces, and the text drawn on the attention surface.
canvas = #0b0c14
bg.selection = #28243a
bg.attention = #241B10
bg.subtle = #26283A
border = #292E42
text.on-attention = #E8C9A0
```

## The file format

A theme file is a flat list of `key = value` lines with `#` comments — no
sections, no nesting, no includes. It carries colours and nothing else: a theme
cannot reach any other Portal setting, so a file someone hands you is only ever a
palette.

### `#` starts a comment only at the start of a line

**This is the rule worth reading twice**, because every value in a theme file
begins with `#` as well. Portal settles the collision by position: a `#` opens a
comment **only at the beginning of a line**, after any leading whitespace. There
are no trailing comments — a `#` anywhere to the right of the `=` is part of the
colour.

```ini
# A whole-line comment.
  # Indented, still a comment.

text.primary = #C0CAF5 # slightly warmer
```

That last line is not a colour with a note attached. The value is everything
after the first `=`, the note included, which is not a colour. So the file is
rejected as `bad colour`, naming that key. Notes go on a line of their own above.

### The rest of the rules

| Rule | Detail |
|---|---|
| **Values are bare** | Never quoted. A value beginning with `"` or `'` is rejected as `bad syntax`, matched quote or not. |
| **A key appears once** | Writing a key twice rejects the file (`bad syntax`), whether or not the two values agree. Portal will not quietly pick one of them. |
| **Whitespace is trimmed** | Each line is trimmed at both ends, then around the `=`, so indenting a key is fine. Blank lines are ignored. |
| **Keys are lowercase, matched exactly** | `Text.Primary` is not `text.primary`. It is an unknown key (below), and the file then fails for the role it never declared. |
| **Every other line must parse** | Anything that is neither blank, nor a comment, nor a well-formed `key = value` pair rejects the file (`bad syntax`): a key with no `=`, a value with no key, a key containing a space. |
| **Line endings and BOM** | A CRLF file reads the same as an LF one, and a byte-order mark at the very start of the file is stripped. A BOM anywhere else rejects the file (`bad syntax`). |

`portal doctor` names the offending line:

```
⚠ theme mine: bad syntax — line 30: duplicate key text.primary
```

### Colour values

Every value is a six-digit hex colour — `#RRGGBB`, upper or lower case, and
nothing else. There is no `#RGB` shorthand, no ANSI colour number (`212`), and no
colour name (`blue`). Anything else is `bad colour`, and the message names each
key alongside the value you wrote. A key with nothing after the `=` is a `bad
colour` too.

Hex alone means a theme looks the same on every machine. An ANSI number such as
`212` is whatever that terminal says it is.

### Unknown keys are ignored, a missing key rejects the theme

Two rules pulling in opposite directions, deliberately:

- **An unknown key is ignored** — key and value alike, so its value is not even
  checked. A line left over from an older Portal costs nothing.
- **A missing key rejects the whole theme.** It is not selectable, Portal renders
  a built-in in its place, and the message names what is missing:

  ```
  ⚠ theme short: missing tokens — missing text.primary, bg.subtle
  ```

So there is **no merge, no `inherits` / `parent` / `base` key, and no partial
files**. The short route to a valid file is to start from a copy of a built-in,
which has all 19 roles already.

A mistyped key is an unknown key, so it is ignored, and the file fails for the
role the key was meant to fill. Doctor names that role, so look there for the
typo.

## Naming the file

Worth reading before you write the file: a name Portal will not accept means a
theme that never loads, whatever is inside it.

- **The filename is the identity.** The name minus `.theme` is the theme's
  **slug** — what the theme picker lists, what the config names, what
  `portal theme export` takes. There is no `name` field inside the file and no
  separate display label, so renaming a theme is renaming the file.
- **The slug must match `^[a-z0-9][a-z0-9-]*$`** — lowercase letters, digits and
  hyphens, starting with a letter or a digit. No spaces, no underscores, no
  capitals, and no leading hyphen (it would read as a flag everywhere a slug is
  typed). There is no length limit.
- **The extension must be exactly lowercase `.theme`.**
- **Six slugs are already taken** — the built-ins' own, listed under *The
  built-in themes* below. A `nord.theme` of your own is rejected as
  `reserved name`, whatever is in it.

Break the slug rule or the extension rule and the file is rejected as
`bad name`. The theme picker shows it as a row you can't select, and
`portal doctor` says which rule the name broke:

```
⚠ theme file Nord.theme: slug must be lowercase letters, digits and hyphens
⚠ theme file nord.THEME: extension must be lowercase .theme
```

**Portal rejects a name; it never repairs one.** `Nord.theme` is not quietly read
as `nord`, since that would let your file take the place of the built-in Portal
falls back to when a theme fails to load.

A file with a wrong-cased extension, such as `nord.THEME`, is still **listed**,
then rejected for its extension, so you can see what went wrong.

## Where the file goes

Portal reads themes from one directory, resolved in this order:

1. `PORTAL_THEMES_DIR`, when it is set to a non-empty value
2. `$XDG_CONFIG_HOME/portal/themes/`
3. `~/.config/portal/themes/`

The `_DIR` suffix is the mechanical difference from `PORTAL_TERMINALS_FILE` and
its siblings: this one resolves a **directory**, where the others resolve single
files.

### What Portal sees in it

- **Top level only** — the files in the directory itself. There is no recursion
  into subdirectories.
- **Symlinked files are followed**, so you can keep the real ones in a dotfiles
  repo. The slug comes from the link's name, not its target's.
- **The themes directory itself may be a symlink**, and is followed too —
  symlinking `~/.config/portal` wholesale is a normal thing to do.
- **An entry that resolves to a directory is skipped silently**, whether it is a
  real subdirectory named `something.theme` or a symlink pointing at one. What
  the entry resolves to is what decides, not whether a link is involved.
- **A dangling symlink is listed, then reported `unreadable`.** That reason
  covers every read failure, not only permissions.

A file whose name does not end in `.theme` — in any casing — is ignored
completely: no row, no reason, no log line. A file that was never a theme file
did not fail to be one.

### When the directory is missing, or unreadable

**An absent themes directory is silent.** Having no drop-ins is not a problem to
report: no doctor line, no log entry, nothing in the picker. Portal never creates
the directory and never seeds it, which is why the workflow below opens with
`mkdir -p`.

A directory that exists but cannot be read is a mistake to put right: its
permissions are wrong, or it is a file. `portal doctor` reports it:

```
⚠ themes directory unreadable: /Users/you/.config/portal/themes
```

and the theme picker pins a `⚠ dir unreadable` row above the list.

## Starting from a built-in

`portal theme export <slug>` writes a theme's file to stdout, comments and all.
The built-ins live inside the binary, so this is the way to get one onto disk. It
prints your own themes too, so it also shows you what Portal read.

To start a theme of your own from Nord:

```sh
mkdir -p ~/.config/portal/themes
cd ~/.config/portal/themes
portal theme export nord > nord-mine.theme
```

The `mkdir -p` is there because Portal never creates the themes directory. The
copy needs a name of its own, since a built-in's slug is reserved.

Edit the copy, then open the theme picker (`t`) to see it. The directory is
re-read each time the theme picker opens, so there is nothing to restart.

An export that fails prints the reason on stderr, writes nothing to stdout, and
exits 1. The name may be unknown, the file invalid, or the directory unreadable:

```
$ portal theme export nord-min
no theme named nord-min
```

## The built-in themes

Portal ships six built-in themes:

| Slug | Palette |
|---|---|
| `tokyo-night` | Tokyo Night — dark |
| `tokyo-night-day` | Tokyo Night Day — light |
| `nord` | Nord — dark |
| `nord-wave` | Nord Wave — dark; Nord on a near-black canvas |
| `gitlab-dark-grey` | GitLab Dark Grey — dark |
| `horizon` | Horizon — dark |

**All six slugs are reserved.** A file of your own called `nord.theme` is
rejected as `reserved name`, whatever is in it, since an invalid theme falls back
to a built-in. Rename it to anything outside the six that keeps to the naming
rules above. `portal doctor` names both the collision and the fix:

```
⚠ theme file nord.theme: nord is a built-in — rename it (e.g. nord-mine.theme)
```

The theme picker doesn't say which rows are built-in, so check a name against the
list above.

## Choosing a theme

The theme picker (`t`) writes the theme setting for you, to `prefs.json`. That is
`$XDG_CONFIG_HOME/portal/prefs.json`, or `~/.config/portal/prefs.json`. You can
edit it by hand too, and the change lands at the next launch.

Under `NO_COLOR` Portal draws in the terminal's native colours and `t` is
unavailable, so there you set the theme keys by hand.

There are **two states, not three**.

**Constant** — one theme, whatever the terminal looks like:

```json
{
  "theme": "nord"
}
```

Detection is never consulted. The theme you name is the theme that paints, from
the first frame.

**Adaptive** — a light theme and a dark theme, with detection choosing between
them:

```json
{
  "theme_light": "tokyo-night-day",
  "theme_dark": "nord"
}
```

**With nothing set, Portal is adaptive.** The pair it ships is
`theme_light = tokyo-night-day` and `theme_dark = tokyo-night`.

Nothing checks that a slot's theme is actually light or dark — the slot says
*when* a theme is used, not what is in it.

### Partial pairs do not exist

An unset slot holds the shipped default rather than nothing, so overriding one
slot leaves the other exactly where it was:

```json
{
  "theme_dark": "nord"
}
```

That is `theme_light = tokyo-night-day`, `theme_dark = nord`. Light is not
missing and there is nothing to complete — a partially overridden pair and the
shipped default are the same mechanism, not two.

### One form or the other

Portal's own writes keep the two forms apart: committing a constant clears both
slots, and assigning a slot clears the constant. Whichever you set last is what
the file carries, so **the picker can never leave both present**.

A hand-edited file can, and that is the only way to reach the state, so it has a
rule of its own: **`theme` wins**. A non-empty `theme` is a constant and the two
slots are not read at all. They are also not cleared — nothing prunes them — so a
stale slot becomes live the moment the constant goes.

### How light and dark is decided

Detection asks **the terminal what colour its background is**, over OSC 11. It
does not read the operating system's light/dark setting. The two routinely
disagree — a terminal pinned dark on a light desktop is the ordinary case — and
the terminal is the one Portal lives inside. The picker is on screen for seconds
at a time, so blending with what surrounds it is the whole point of detecting
anything.

The query races a short timeout at startup and resolves **once**, so Portal never
paints one theme and flips to another a moment later. **A terminal that does not
answer resolves to dark.** Under a constant none of this applies — there is
nothing to choose, and nothing is waited for.

The one accepted cost: OSC 11 answers when asked and does not announce a later
change, so Portal is correct *at launch* rather than live-following. Change your
terminal's background mid-session and Portal notices at the next launch.

### Going back to the shipped pair

Every action in the theme picker *sets* something; nothing clears. So returning
to the shipped pair after pinning a theme is a hand-edit — delete the theme keys
from `prefs.json`.

Deleting them is not the same as writing the shipped slugs in by hand. An absent
key follows whatever Portal ships, now and later, and one you write in stays as
you wrote it.

## Attribution

Every palette Portal ships was ported from other people's work, and keeps its own
name:

| Theme | Source |
|---|---|
| `tokyo-night`, `tokyo-night-day` | Tokyo Night — https://github.com/tokyo-night/tokyo-night-vscode-theme |
| `nord` | Nord — https://www.nordtheme.com/ |
| `nord-wave`, `gitlab-dark-grey`, `horizon` | The terminal schemes of the same names in iTerm2-Color-Schemes — https://github.com/mbadolato/iTerm2-Color-Schemes (the set Ghostty ships) |

Each file carries the same credit in its header, so an exported copy travels with
it.

Attribution lives here and in the repository, and **nowhere in the interface** —
there is no credits screen and nothing in the theme picker.

### Nord ships with two values corrected

Nord's canvas is `#2E3440`, a mid-dark. Two of the palette's own colours do not
clear Portal's contrast floors against it, so both ship corrected:

- **`state.destructive`** — Nord's red is not legible enough on that canvas for
  text Portal expects you to read.
- **`state.positive`** — one green serves both the canvas and the selected row.
  Nord's green clears the canvas, but not the selection tint.

Both are minimal, perceptually close to Nord's own values, and judged by eye. The
reasoning sits as a `#` comment beside the value in the file, so
`portal theme export nord` prints it.

### The light built-in ships with seven values corrected

`tokyo-night-day` ships seven values corrected for contrast, most of them measured
against its own canvas, `#e1e2e7`. Two, `text.tertiary` and `state.positive`, had
to clear the selected row's tint, `#D0C6F0`. Each has a `#` comment beside it, so
`portal theme export tokyo-night-day` prints the reasons.

### The terminal-scheme ports

`nord-wave`, `gitlab-dark-grey` and `horizon` come from sixteen-colour terminal
schemes: a foreground, a background and sixteen ANSI colours. Their accents carry
over as published. A terminal scheme has no selected-row tint, no warning band, and
too few greys for the text ramp. Those values come from the palette the scheme is
built on, or are invented on its hues, and clear the same floors as every built-in.

- **`nord-wave`** is Nord on the scheme's `#212121` canvas. The darker canvas
  moves the surfaces one step down Nord's own dark greys. Nord's green is legible
  on the selected row there, so it ships as published. Nord's red still
  falls short on this canvas and ships corrected, by a smaller margin than the
  `nord` built-in needs.
- **`gitlab-dark-grey`** and **`horizon`** ship with no value corrected: every
  colour taken from the scheme clears its floor as published.

Each invented value carries its derivation as a `#` comment beside it, so
`portal theme export <slug>` prints it.
