# Themes

A theme is the set of colours Portal draws in. This page covers choosing one, then making
your own. A theme is one `.theme` file: 19 named colours, light or dark by what they are.
Portal's own sixteen are ordinary `.theme` files, read by the same rules as yours.

- [Choosing a theme](#choosing-a-theme)
- [The built-in themes](#the-built-in-themes)
- [Starting from a built-in](#starting-from-a-built-in)
- [Naming the file](#naming-the-file)
- [Where the file goes](#where-the-file-goes)
- [The 19 roles](#the-19-roles)
- [Example theme](#example-theme)
- [The file format](#the-file-format)
- [Attribution](#attribution)

## Choosing a theme

Press `t` in the picker. The theme picker is a card over the list. The dark themes come
first, then the light ones, and everything behind the card is drawn in each theme as you
reach it.

You have a theme for dark terminals and one for light, or one that is fixed: the same in
any terminal. `Enter` sets the theme highlighted, and the card's last line says what it
will do there:

| The theme highlighted | `Enter` |
|---|---|
| A dark theme | Uses it for dark |
| A light theme | Uses it for light |
| The one you already use for its mode | Makes it fixed |
| Any other, while one is fixed | Fixes that one instead |
| The one that is fixed | Goes back to a pair: it for its own mode, and what you had for the other |

The card stays open, so you can pick both. Each pick is saved at once, and marked:
`● dark`, `● light` or `● fixed`. If you pick for one mode while the other has none, the
other gets Portal's own, `tokyo-night` for dark or `tokyo-night-day` for light.

| Key | Action |
|---|---|
| `↑` / `↓` | Move up / down |
| `Ctrl+↑` / `Ctrl+↓` | Move a page |
| `Enter` | Set the theme, as above |
| `Esc` | Close, back to what is set |

A tap highlights a theme too. Themes of yours that Portal can't use come last, with why.
`Enter` does nothing on one.

Under `NO_COLOR` Portal draws in the terminal's own colours, and `t` isn't available.

### When it opens by itself

Portal asks a new user once: the first time you open a picker, the card is up, its
highlight on Portal's own theme for your terminal. `Enter` sets the theme highlighted, and
`Esc` keeps Portal's own. Either way you then have a theme for dark and one for light, so it
doesn't ask again.

If `config.json` has a theme for one mode alone, as when you wrote it by hand, the card
opens for the other the first time your terminal is in that mode, even as it turns with a
picker open.

It never opens while a theme is fixed, or over something you asked for, such as `x /term`
or `x -f`. It waits for the next plain picker. If Portal can't save what you pick, it says
so, and doesn't ask again until the next time you run `x`.

### In `config.json`

Your choice is in [`config.json`](configuration.md#configjson). You can edit that by hand,
and the change counts from the next launch.

A pair:

```json
{
  "theme_light": "tokyo-night-day",
  "theme_dark": "nord"
}
```

One fixed:

```json
{
  "theme": "nord"
}
```

With all three, `theme` wins, and the pair waits in the file until `theme` goes. That is
what making a theme fixed writes, and why going back finds the pair you had.

By hand you can set any theme for either mode, a light one for dark terminals too. The
same theme for both is marked `● both`.

### How light and dark is decided

Portal asks **the terminal what colour its background is**, never macOS whether it's in
dark mode. The two often differ, as with a dark terminal on a light desktop.

It asks once, as it starts, and takes no answer as dark. With a theme fixed, none of
this applies.

**While the picker is open, it follows the terminal's background**, in Ghostty,
Contour, foot and the terminals built on VTE, such as GNOME Terminal. As that turns between
light and dark, Portal changes to the other theme of the pair, over SSH and inside a session
too. In any other terminal, open the picker again.

## The built-in themes

Portal ships sixteen, most in families with a dark half and a light one. Each goes by its
slug, the name of its file without `.theme`:

| Slug | Palette | Canvas |
|---|---|---|
| `tokyo-night` | Tokyo Night | dark |
| `tokyo-night-day` | Tokyo Night Day | light |
| `nord` | Nord | dark |
| `nord-wave` | Nord Wave, which is Nord on a near-black canvas | dark |
| `nord-light` | Nord Light | light |
| `gitlab-dark-grey` | GitLab Dark Grey | dark |
| `gitlab-light` | GitLab Light | light |
| `catppuccin-mocha` | Catppuccin Mocha | dark |
| `catppuccin-latte` | Catppuccin Latte | light |
| `gruvbox-dark` | gruvbox, at medium contrast | dark |
| `gruvbox-light` | gruvbox, at medium contrast | light |
| `rose-pine` | Rosé Pine | dark |
| `rose-pine-dawn` | Rosé Pine Dawn | light |
| `github-dark` | GitHub Dark | dark |
| `github-light` | GitHub Light | light |
| `horizon` | Horizon | dark |

These names are taken, so a file of your own needs another. The theme picker doesn't
say which of its rows are built in.

## Starting from a built-in

`xctl theme export <slug>` prints a theme's file, comments and all, your own themes'
too.

To start a theme of your own from Nord:

```sh
mkdir -p ~/.config/portal/themes
cd ~/.config/portal/themes
xctl theme export nord > nord-mine.theme
```

Edit the copy, then open the theme picker (`t`) to see it. The directory is
re-read each time the theme picker opens, so there is nothing to restart.

An export that fails prints the reason on stderr, writes nothing to stdout, and
exits 1. The name may be unknown, the file invalid, or the directory unreadable:

```
$ xctl theme export nord-min
no theme named nord-min
```

## Naming the file

A theme whose file has a name Portal won't accept never loads, whatever is in it.

- **The filename is the identity.** The name without `.theme` is the theme's
  **slug**: what the theme picker lists, what the config names, what
  `xctl theme export` takes. There is no `name` field inside the file and no
  separate display label, so renaming a theme is renaming the file.
- **The slug must match `^[a-z0-9][a-z0-9-]*$`** — lowercase letters, digits and
  hyphens, starting with a letter or a digit. No spaces, no underscores, no
  capitals, and no leading hyphen (it would read as a flag everywhere a slug is
  typed). There is no length limit.
- **The extension must be exactly lowercase `.theme`.**
- **[The built-ins'](#the-built-in-themes) slugs are taken.** A `nord.theme` of your
  own is rejected as `reserved name`, whatever is in it, since Portal falls back to a
  built-in when a theme fails. `xctl doctor` names the fix:

  ```
  ⚠ theme file nord.theme: nord is a built-in — rename it (e.g. nord-mine.theme)
  ```

Break the slug rule or the extension rule and the file is rejected as
`bad name`. The theme picker shows it as a row you can't select, and
`xctl doctor` says which rule the name broke:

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
the directory, so you make it yourself.

A directory that exists but cannot be read is a mistake to put right: its
permissions are wrong, or it is a file. `xctl doctor` reports it:

```
⚠ themes directory unreadable: /Users/you/.config/portal/themes
```

and the theme picker says `⚠ dir unreadable` under its list.

## The 19 roles

Your file sets all 19: Portal has no default for one you leave out.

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
| `text.primary` | The brightest text. The names of sessions asking, waiting or working, the `PORTAL` wordmark, card titles. |
| `text.secondary` | One step down. What each key does, in the help. |
| `text.tertiary` | Mid-ramp. The names of sessions running a program or at a shell, the mark, place and age on the selected row and its box while you pick, a card's values while you're elsewhere in it, completed loading steps. |
| `text.muted` | Supporting detail, read at a glance. Paths, counts, ages, footer labels, a sleeping session, a hidden group, `▼ 14 more`, the box of a session you haven't picked. |
| `text.subtle` | De-emphasised but still readable. `+ add`, what a box to type in says while it's empty, loading steps not yet reached. |
| `text.faint` | Decorative only. Inactive page dots, a loading step's glyph before its turn. |
| `text.on-selection` | The name on the selected row, in the list (but not one you've picked), the cards and the theme picker, the order in use, and the notices drawn on the same tint. Choose it to read against `bg.selection`. |

`text.faint` never carries anything you must read, so pick something visible but
plainly receding. Portal's own themes keep it *below* the legibility threshold
every other text role has to clear.

### Accents and states

Accents keep meaning names rather than weight names, because choosing a value for
one means knowing what the colour signifies.

| Token | Role |
|---|---|
| `accent.primary` | The primary accent, and the most used. The bar after the `PORTAL` wordmark, the `?` key, group headings, the box and the name of a session picked, the title and footer rules while you pick, a focused field's label and box, the bar of a notice that warns of nothing, the active page dot, the loading bar. A picked name is drawn on the selected row too, in bold, so tune this value against `bg.selection` as well as `canvas`. |
| `accent.key` | The keys named in the footer, the help and the cards, but for `?`. |
| `accent.mode` | The preview's frame and its `◉ preview`, and something under way: a working session, the loading step in progress. |
| `accent.attention` | The warm one. A session asking you something, what you type to filter by and what matched, how many sessions are hidden, a warning's bar, the `⚠` warning glyph, a box being typed in. What matched is drawn on the selected row too, so tune this value against `bg.selection` as well as `canvas`. |
| `state.positive` | Live and done. The `●` of a session open in a terminal, a session waiting for your reply, a loading step ticked off. |
| `state.destructive` | Kill and delete, the `▲` marker, a loading step that failed, why the sessions you picked didn't open, `session gone` on the row of one that has. |

### Surfaces

Backgrounds, the one border role, and the text that sits on a tint.

| Token | Role |
|---|---|
| `canvas` | The backdrop Portal paints on every cell, window gutter included. This is the value that makes a theme light or dark, and every other role is chosen to read against it. |
| `bg.selection` | The tint behind the selected row, the order in use, and a notice that warns of nothing. It is what tells the selected row, so make it stand out from `canvas`. Where the two have a contrast under 1.20 as the terminal draws them, Portal puts a bar in `accent.primary` at the row's left too. A terminal of 256 colours rounds a theme's colours to the nearest it has, which can bring them that close. |
| `bg.attention` | The band behind a warning flash. |
| `bg.subtle` | A low neutral fill — the unfilled part of the loading bar. Nothing is drawn on top of it. |
| `border` | One role for every rule and frame: the title rule and the footer rule (but not while you pick sessions), modal panel frames, and edit-modal chips. |
| `text.on-attention` | The message inside a warning flash. Choose it to read against `bg.attention`, the tint it sits on. |

## Example theme

A complete theme — every key Portal requires, with a real value. Copy it and
change the colours. These are the values of `tokyo-night`.

```ini
# Tokyo Night — https://github.com/tokyo-night/tokyo-night-vscode-theme
#
# Portal's tokyo-night, reproduced here in full as a starting point.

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

`xctl doctor` names the offending line:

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
  checked. An unknown line costs nothing.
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

## Attribution

Every palette Portal ships was ported from other people's work, and keeps its own
name:

| Theme | Source | Licence |
|---|---|---|
| `tokyo-night`, `tokyo-night-day` | Tokyo Night — https://github.com/tokyo-night/tokyo-night-vscode-theme | MIT |
| `nord`, `nord-light` | Nord — https://www.nordtheme.com/ | MIT |
| `nord-wave`, `gitlab-dark-grey`, `gitlab-light`, `horizon`, and the canvas of `nord-light` | The terminal schemes of the same names in iTerm2-Color-Schemes — https://github.com/mbadolato/iTerm2-Color-Schemes (the set Ghostty ships) | MIT for the collection; each scheme's own licence is its author's |
| `catppuccin-mocha`, `catppuccin-latte` | Catppuccin — https://github.com/catppuccin/catppuccin | MIT |
| `gruvbox-dark`, `gruvbox-light` | gruvbox — https://github.com/morhetz/gruvbox | MIT |
| `rose-pine`, `rose-pine-dawn` | Rosé Pine — https://rosepinetheme.com/ and https://github.com/rose-pine/neovim | MIT |
| `github-dark`, `github-light` | GitHub's Primer — https://github.com/primer/primitives | MIT |

Each file carries the same credit in its header, so an exported copy travels with
it.

Attribution lives here and in the repository, and **nowhere in the interface** —
there is no credits screen and nothing in the theme picker.

### What isn't as published

A palette is made for an editor or a terminal, and Portal asks more of one: every colour
that says something has to be readable, on the canvas and mostly on the selected row too.

- **A colour that falls short is corrected**, made lighter or darker by as little as it
  takes, its hue kept. The light themes need the most, since palettes shared between
  dark and light are often too pale for text on white.
- **What a palette has nothing for is invented** from its own colours: steps between its
  greys, the selected row, the band behind a warning.

| Theme | Corrected |
|---|---|
| `tokyo-night-day` | `text.tertiary`, `text.muted`, `text.subtle`, `accent.key`, `accent.mode`, `state.positive`, `state.destructive` |
| `nord` | `state.positive`, `state.destructive` |
| `nord-light` | every accent and state but `accent.key`, which is invented |
| `nord-wave` | `state.destructive` |
| `gitlab-light` | `state.positive` |
| `catppuccin-latte` | `text.tertiary`, `text.muted`, `accent.key`, `accent.mode`, `accent.attention`, `state.positive` |
| `gruvbox-dark` | `state.destructive` |
| `gruvbox-light` | `text.muted`, `accent.primary`, `state.positive` |
| `rose-pine-dawn` | `text.muted`, `text.subtle`, every accent and state but `accent.primary`, `bg.subtle` |
| `github-light` | `state.positive` |

The rest have none corrected. Each correction and invention has its reason as a `#`
comment beside it, so `xctl theme export <slug>` prints them. `tokyo-night` alone has
values of Portal's own, its darker canvas among them, with no comment to say which.
