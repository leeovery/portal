# Sessions

This page covers getting into a session: how `x` resolves what you type, the search form, aliases and zoxide, labels, the keys Portal watches while you're attached, and how a session is shown in one terminal at a time. Every flag is in [Commands](commands.md#x-open).

- [Opening a session](#opening-a-session)
- [Searching your sessions](#searching-your-sessions)
- [Aliases](#aliases)
- [zoxide](#zoxide)
- [Several sessions at once](#several-sessions-at-once)
- [Snoozing a session](#snoozing-a-session)
- [Inside a session](#inside-a-session)
- [Labels](#labels)
- [Keys in a session](#keys-in-a-session)
- [One terminal at a time](#one-terminal-at-a-time)

## Opening a session

`x` with no arguments opens the [picker](picker.md). Given a target, it runs the precedence chain, and the first match wins:

**exact session name → sleeping session → glob → path → alias → zoxide query.**

- **An exact session name** attaches that existing session.
- **A sleeping session's name** brings it back and attaches it. See [Sleeping sessions](#sleeping-sessions).
- **A glob**, a target holding `*`, `?` or `[` (quote it from the shell, as in `x 'api-*'`), matches the names of your sessions, running and asleep, shell-style; Portal's own sessions are never among them. One match attaches it; several open [one window each](#several-sessions-at-once); one that is asleep is brought back as it opens; none is a miss. A glob never goes on to the path, alias or zoxide steps. A target that is itself a session's exact name, running or asleep, is that session, not a glob.
- **A path, alias or zoxide match** mints a brand-new session there. New sessions start at the root of the git repository the directory is in, or in the directory itself outside one.
- **A target is read as a path** when it holds a `/` or starts with `.` or `~`. So `x src` doesn't look for a folder `src` here: type `x ./src`. A [search](#searching-your-sessions), such as `x /port`, is the exception.
- **Nothing:** a target that resolves to nothing is a hard failure. There is no fallback to the picker on a miss. A single target's error points you at `-f`, and several targets' error names each one that missed. A path that isn't there says `Directory not found`, as does an alias or zoxide match whose directory has gone.

### Sleeping sessions

A session Portal has saved that isn't running is asleep. After a reboot, or a logout or crash that ended your sessions, that is all of them, but for those whose [resume hook is eager](resume.md#lazy-or-eager), which come back by themselves. One you [snooze](#snoozing-a-session) is asleep too. A sleeping session stays, however long it sleeps and however often you reboot, until you open it, bring it back with [`xctl start`](commands.md#xctl-start) or kill it. Nothing of it runs, so it isn't in `zmx list`.

It is in the picker, dimmed and marked `z`, and in `xctl list` after the running ones. `x <name>`, `-s <name>`, a glob, a [search](#searching-your-sessions) and the picker open it as they open any session. It is made again under its own name, in its last working directory, its scrollback is put back, and its [resume hook](resume.md) runs once your terminal is attached.

- `k` in the picker and `xctl kill` delete one for good.
- One whose folder is on a disk that isn't connected stays asleep, and the line names the disk: connect it, then open the session again. The same goes for a disk that is there but doesn't answer within 2 seconds. An eager hook leaves such a session asleep too.
- One that can't be brought back stays asleep, and one line says why. In the picker the list stays, as it does for a search made while Portal is still starting.

While another Portal is starting, bringing a session back waits for it as a start does, and a wait that runs out fails with the same error a start gives.

### Minting, and pinning a domain

A new session is named after its project, with a short random ending, such as `api-Rf4TmZ`. A project takes its directory's name until you give it another on its [card in the picker](picker.md#editing-a-project).

Directory targets always create. There is no find-or-create, so `x api` mints even while an `api-*` session runs; reach the existing one with the name, a glob, or `-s`.

To have a session running with no terminal on it, make it or bring it back with [`xctl start`](commands.md#xctl-start).

A domain pin (`-s`, `-p`, `-a`, `-z`) skips the chain and forces one domain, and a pin that misses hard-fails without popping the picker. A command given with `-e` or after `--` runs only in a freshly minted session, never in one attached. The table is in [Commands](commands.md#x-open).

## Searching your sessions

A positional beginning with `/` and containing no further `/` is a search across your sessions rather than a target to resolve: `x /port`. The rule tests the shape of the argument alone and never asks the filesystem anything, so the same command line means the same thing on every machine. Any other argument holding a slash resolves as a target: `x ./port`, `x ~/port`, `x /Users/me/Code/portal` and `x /tmp/` are paths (in the last, the trailing slash is the second one).

The term is matched **case-folded, as a contiguous run**, against the label, name, directory, project and group of each session, running or asleep, but the one you're in: what the picker's [finding box](picker.md#finding-a-session) finds by, so a term opens a session outright only where the picker would show that one alone. The directory is the one Portal recorded when it made the session, so a session made outside Portal has none. It is matched home-abbreviated, as `~/Code/portal`. What happens depends on how many sessions match:

| Matches | Outcome |
|---|---|
| exactly one | that session is attached outright, brought back first if it is asleep, no picker |
| several | the picker opens pre-filtered by the term, cursor on the first match |
| none | the picker opens on the term with nothing surviving it, the text still yours to edit: a filter result, not an error, so `Esc` shows your sessions |

One match opens the picker too when a folder of one of your sessions, such as one on a drive that has gone, hasn't answered within 2 seconds, since its answer could change what matches.

A session list zmx can't give is not a zero match: the search reports the error and exits non-zero rather than opening an empty picker that would suggest your sessions are gone.

`x /`, the slash with no term, opens the picker with its [finding box](picker.md#finding-a-session) open, empty and ready to type. It is not an error, and it does not mean "mint at root".

**The cost.** A single-segment absolute directory typed without a trailing slash, such as `x /tmp` or `x /opt`, searches rather than minting. Mint there with the pin that exists for it: `x -p /tmp`.

**It stands alone.** A search composes with nothing: a second target, a trailing command, `-f`, or any domain pin on the same line is a usage error. Recognition stops at a `--` separator, so the words after it stay the trailing command's own (`x ~/Code/api -- ls /tmp` is unaffected).

**`-f` or `/term`?** They differ by outcome. `-f` always opens the picker, which makes it the form for a script or a keybinding that must land in the same place every time. `/term` takes you straight to the session when only one matches, which makes it the interactive form.

## Aliases

An alias names a directory, so `x work` mints a session there. Aliases come after paths in the chain, and `-a <key>` pins the alias domain, taking a key or a key glob. A key that itself holds glob characters is that key, not a glob.

```bash
xctl alias set work ~/Code/work      # create alias
x work                               # mint a new session there
xctl alias rm work                   # remove alias
xctl alias list                      # list all aliases
```

They are kept in the `aliases` file, one `key=value` to a line; see [Configuration](configuration.md#where-portal-keeps-its-files). A project's aliases can also be edited in the picker's [edit modal](picker.md#editing-a-project).

## zoxide

The last step of the chain asks [zoxide](https://github.com/ajeetdsouza/zoxide) for its best match, and mints a session there. `-z <query>` pins the zoxide domain, and errors if zoxide isn't installed.

## Several sessions at once

Two or more targets, or one glob expanding to several sessions, open a portal to each: this terminal becomes the first and the rest open in their own host-terminal windows, **N windows for N targets**. Pins and bare targets mix freely (`x -s api -p ~/Code/new blog`), and a command rides only the minted sessions. The extra windows need a supported terminal; see [Which terminals](picker.md#which-terminals).

If any target resolves to nothing, or is a session that has gone or isn't answering, none opens, and the error names it. If a window fails to open, an error names what failed, and nothing is retried. The windows that did open stay, and this terminal still opens the first target.

The picker's [multi-select](picker.md#multi-select-and-new-windows) opens several from the list. When a window fails there, the picker stays open for you to try again.

## Snoozing a session

Snooze a session to end it now and come back to it later. `z` in the picker snoozes the highlighted session, and `Alt+Z` the one you're in, landing you in the picker. [`xctl snooze`](commands.md#xctl-snooze) snoozes the ones you name. It ends there and then, freeing what it ran, and is [asleep](#sleeping-sessions) until you open it or bring it back with [`xctl start`](commands.md#xctl-start): under its own name and label, in the directory it was working in, with its scrollback and its [resume hook](resume.md). Nothing else wakes it, a restart included, even when its resume hook is [eager](resume.md#lazy-or-eager).

- In the picker the highlight moves to the next session, and a line says it is done: `Snoozed api-x7Kd9a. Open it to bring it back.`
- If the session's [agent says it is working](how-it-works.md#hearing-agents), or any part of it does, the picker asks first, and so it does when Portal can't tell: `y` snoozes it, and `Esc` leaves it running, going back into it if you came by `Alt+Z`. The command can't ask, so it leaves the session running and says so, unless you give it `--force`.
- What runs in the session ends as it does when a terminal window is closed, by a hangup. Only its scrollback and its resume hook bring anything of it back.
- If you had already left the [agent](resume.md#an-agents-conversations) its resume hook was for, the hook goes, and the session comes back as a shell in the directory you were in.
- A session open in another terminal is snoozed all the same, and the Portal attached there exits to the shell, as when any session ends.
- One that can't be snoozed runs on, and a line says why: it isn't answering, another terminal is opening it at that moment, or it is so new that Portal hasn't saved it yet.
- One that was told to end and hasn't may still go to sleep, and the line says that instead.
- One that stops answering before Portal has told it to end may have ended by itself, and the line says Portal couldn't tell.
- Leave the picker straight after `z`, and Portal sees the snooze through before it goes on. One that failed by then is said as Portal exits, or in the picker when you're next back in it.
- Opening a session as it is being snoozed waits for it to end, then brings it back.

To end a session for good, kill it.

## Inside a session

Portal runs `zmx attach` itself and stays running while you're attached, watching for [its own keys](#keys-in-a-session). Inside a session, Portal switches the terminal you typed in rather than attaching within it, so sessions never nest. Keys you type while it switches are dropped: they reach neither session. When the session itself ends, Portal exits to the shell as plain `zmx attach` would.

## Labels

A session's name is zmx's and never changes. What the picker shows is its label, which starts as the name. Set it from the picker's `r` modal, or with [`xctl rename`](commands.md#xctl-rename) inside the session. A relabelled session keeps its [resume hook](resume.md), which is keyed by the name.

A label takes any printable text, less any space around it. Only a label holding a control or formatting character, such as a newline, tab or escape, is refused, by the picker's `r` modal and `xctl rename` alike: `label refused: it holds a control or formatting character, such as a newline, tab or escape`. The picker says exactly that and the session keeps its label; a hook registered against it is untouched. Empty text, or the session's own name, resets the label to the name.

## Keys in a session

Portal stays running while you're attached, watching for four keys of its own. Everything else reaches the session untouched.

| Key | Action |
|---|---|
| `Alt+D` | Detach, back to the picker |
| `Alt+Shift+D` | Detach, straight to the shell |
| `Alt+Q` | Ask to kill the session: the picker opens on its kill prompt |
| `Alt+Z` | [Snooze](#snoozing-a-session) the session, and go to the picker |

On that prompt `y` kills the session and stays in the picker, `d` keeps it and stays in the picker, and `Esc` keeps it and goes back into it, so a stray `Alt+Q` costs a key, never a session. When Portal can't be sure the terminal still shows the session (a `zmx attach` typed inside it switched it), the picker opens without the prompt, or without snoozing anything for `Alt+Z`, and says why.

zmx's own `Ctrl+\` detaches too, and always to the shell. Portal detaches zmx through that key, so under Portal it can't be turned off: `ZMX_NO_DETACH_KEY` isn't honoured.

To bind other keys, or turn one off, see [Rebinding the attach keys](configuration.md#rebinding-the-attach-keys).

### macOS

The terminal must send Option as Alt, or `Option+D` types `∂`:

| Terminal | Setting |
|---|---|
| Ghostty | `macos-option-as-alt` |
| kitty | `macos_option_as_alt` |
| iTerm2 | Esc+ for the Option key |
| Terminal | "Use Option as Meta key" |
| Blink | Option-as-Meta |

### Two quirks

On terminals that send keys the older way, without the newer keyboard encoding:

- With Caps Lock on, `Alt+D` arrives as `Alt+Shift+D` and detaches to the shell, and `Alt+Q` and `Alt+Z` arrive as `Alt+Shift+Q` and `Alt+Shift+Z` and reach the session.
- `Alt+<key>` is sent as Escape then the key. Over a slow link, an Escape typed just before a bound letter can arrive the same way and count as the Alt key: Escape then `q` opens the kill prompt, and Escape then `z` snoozes the session. If that catches you in an editor, [bind snooze to another key](configuration.md#rebinding-the-attach-keys).

### Portal over ssh from a Portal session

These keys act on the local session: the Portal you attached through catches them before ssh sees them, so a Portal on the remote machine gets none. Nothing is lost, since a detach only detaches, `Alt+Q` only asks, and a session snoozed comes back as you open it. To drive the remote Portal's keys, bind other ones in the remote machine's `prefs.json`; the local Portal passes them through.

## One terminal at a time

Opening a session takes it from every other terminal showing it, before Portal attaches, so the session is sized and drawn for the terminal you opened it in from its first frame. Every attach Portal makes does it: `x <name>`, a pick in the picker, a switch typed inside a Portal attach, and going back in from the kill prompt or the screen below.

- Nothing is killed and nothing is typed into the session.
- Portal's own `_` sessions are never taken.
- Only terminals are taken. What reads a session without one, such as Portal's saver or a preview, never makes Portal take it, though a take does close a read under way at that moment, which then reads again (a preview keeps what it shows meanwhile).
- Two terminals opening one session at once end with the later one attached.
- A session that ends while it's being taken isn't opened, and no empty one is made in its place: Portal says `No session found: <name>`, in the picker when you came from there.

### The taken screen

A plain `zmx attach` on the session is detached to its shell. A Portal attached there lands on a screen saying where the session went:

```
⇄ Open on another device

release checklist

Taken by SSH from 192.168.1.20.

⏎ take it back   space watch   esc picker
```

The last line of the message reads `SSH from <address>` when the session was taken over ssh, `<App> on this Mac` when the taking terminal names its app, such as `Ghostty on this Mac`, and `another terminal on this Mac` otherwise.

| Key | Action |
|---|---|
| `Enter` | Take the session back |
| `Space` | Watch it in the [preview](picker.md#scrollback-preview), live and read-only; `Esc` comes back to this screen |
| `Esc` | Go to the picker, its cursor on the session |

It takes no key for a moment after it appears, so an `Enter` you were typing into the session doesn't take it back.

A detach from anywhere else lands on the same screen, without the line saying where, only while another terminal has the session. One that leaves no terminal on it, such as `zmx detach` typed in the session, exits to the shell.

The screen keeps checking the session, every couple of seconds, while it's open or you're watching it, and keeps its label current. If the session ends meanwhile, whether it was killed or its shell exited, the screen says so:

```
✕ Session ended

release checklist

Ended after it was taken by SSH from 192.168.1.20.

⏎ picker   q quit
```

Portal can't tell where a session was ended, only that it ended after it was taken, so the line names where it went; without that, it reads `It has ended.`

| Key | Action |
|---|---|
| `Enter` or `Esc` | Go to the picker |
| `q` | Quit to the shell |
