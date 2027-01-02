# Sessions

This page covers getting into a session, by name, by folder or by search, and what you can do once you're in one. It also covers sessions that sleep, those a restart stopped and those you snooze, and how to kill one. Every flag is in [Commands](commands.md#x-open).

- [Opening a session](#opening-a-session)
- [Searching your sessions](#searching-your-sessions)
- [Aliases](#aliases)
- [zoxide](#zoxide)
- [Several sessions at once](#several-sessions-at-once)
- [Snoozing a session](#snoozing-a-session)
- [Killing a session](#killing-a-session)
- [Inside a session](#inside-a-session)
- [Labels](#labels)
- [Keys in a session](#keys-in-a-session)
- [One terminal at a time](#one-terminal-at-a-time)

## Opening a session

`x` with no arguments opens the [picker](picker.md). Given a target, it tries these in turn, and the first match wins:

**exact session name → sleeping session → glob → path → alias → zoxide query.**

- **An exact session name** attaches that existing session.
- **A sleeping session's name** brings it back and attaches it. See [Sleeping sessions](#sleeping-sessions).
- **A glob**, a target holding `*`, `?` or `[`, matches the names of your sessions, running and asleep, as the shell matches files. Quote it from the shell: `x 'api-*'`. One match is attached, and several open [one window each](#several-sessions-at-once). One that is asleep is brought back as it opens. A glob that matches nothing never goes on to the steps after it.
- **A path, alias or zoxide match** makes a new session there. New sessions start at the root of the git repository the directory is in, or in the directory itself outside one.
- **A target is read as a path** when it holds a `/` or starts with `.` or `~`. So `x src` doesn't look for a folder `src` here: type `x ./src`. A [search](#searching-your-sessions), such as `x /port`, is the exception.
- **Nothing:** a target that resolves to nothing fails, and the error names each that missed. The picker doesn't open. A path that isn't there says `Directory not found`, as does an alias or zoxide match whose directory has gone.

### Sleeping sessions

A session Portal has saved that isn't running is asleep. One you [snooze](#snoozing-a-session) is. So is every session after a reboot, or after a logout or crash that ended them, but for those whose [resume hook is eager](resume.md#lazy-or-eager), which come back by themselves.

Nothing of a sleeping session runs, so it isn't in `zmx list`. It stays, however long it sleeps and however often you reboot, until you open it, [wake it](picker.md#waking-a-session) with `z` in the picker, bring it back with [`xctl start`](commands.md#xctl-start) or [kill it](#killing-a-session).

It is in the picker, dimmed and marked `⏾`, and in `xctl list` after the running ones. You open it as you open any session. It is made again under its own name, in its last working directory, with its scrollback put back. Its [resume hook](resume.md) runs once your terminal is attached.

- `k` in the picker and `xctl kill` kill one, as they do a running session: it is [kept for 30 days](#killing-a-session).
- If its folder is on a disk that isn't connected, it stays asleep, and a line names the disk. Connect the disk, then open the session again. A disk that takes more than 2 seconds to answer counts as not connected. This holds for a session with an eager hook too.
- One that can't be brought back stays asleep, and one line says why; see [A session won't wake](troubleshooting.md#a-session-wont-wake).
- While another Portal is starting, bringing a session back waits for it.

### New sessions, and the flags

A new session is named after its project, with a short random ending, such as `api-Rf4TmZ`. So `x api` isn't the way back to it: `x api-Rf4TmZ`, `x 'api-*'` and `x /api` are. A project takes its directory's name until you give it another on its [card in the picker](picker.md#editing-a-project).

A directory always gets a new session, even one with a session running in it already.

To have a session running with no terminal on it, make it or bring it back with [`xctl start`](commands.md#xctl-start).

A flag says which kind of target you mean, and nothing else is tried: `-s` a session, `-p` a path, `-a` an alias, `-z` a zoxide query, and `--resuming` a session by a word of its resume command. One that finds nothing fails, and the picker doesn't open. A command given with `-e` or after `--` runs only in a new session: for one that's there already, it's refused. The table is in [Commands](commands.md#x-open).

## Searching your sessions

`x /port` searches your sessions for `port`, and takes you straight in when only one matches:

| Matches | What `x` does |
|---|---|
| One | Opens that session, bringing it back first if it's asleep |
| Several | Opens the picker finding by the term, on the first match |
| None | Opens the picker on the term, for you to change it or press `Esc` to see your sessions |

It looks for the term, whatever its case, in the label, name and directory of every session but the one you're in, running or asleep. The directory is the one Portal made the session in, with your home written `~`, so a session made outside Portal has none.

The picker it opens finds sessions by their project and group too, and each row shows its session's folder for as long as it is open. So it opens on a session that only its project or its group matches, for you to choose. It opens as well when Portal can't read your labels.

**`x /`**, with no term, opens the picker with its finding box empty and ready.

**What counts as a search.** A target that starts with `/` and holds no other `/`. Any other target with a slash is a path: `x ./port`, `x ~/port`, `x /tmp/`. So `x /tmp` searches. For a session in that folder, type `x -p /tmp`.

**A search goes alone.** A second target, a command or any of `x`'s flags on the same line is refused.

**`-f` or `/term`?** `-f` always opens the picker, so use it in a script or a keybinding that must land in the same place every time.

## Aliases

An alias names a directory, so `x work` makes a session there. `x -a <key>` looks among the aliases alone, and takes a glob too. A key that itself holds glob characters is that key, not a glob.

```bash
# Make or change one, then start a session there
xctl alias set work ~/Code/work
x work

# Remove it, then list them all
xctl alias rm work
xctl alias list
```

They are kept in the [`aliases` file](configuration.md#aliases). You can change a project's aliases on its [card in the picker](picker.md#editing-a-project) too.

## zoxide

When nothing else matches, Portal asks [zoxide](https://github.com/ajeetdsouza/zoxide) for the folder you most likely mean, and makes a session there. `x -z <query>` asks zoxide alone, and fails if it isn't installed.

## Several sessions at once

Give `x` several targets, or a glob that matches several sessions, and each opens in a window of its own. This terminal takes the first, so three targets fill three windows. Targets with a flag and without mix, as in `x 'api-*' -p ~/Code/new`, and a command runs only in the new sessions. The extra windows need a supported terminal; see [Which terminals](picker.md#which-terminals).

If any target resolves to nothing, or is a session that has gone or isn't answering, none opens, and the error names it. If a window fails to open, an error names what failed, and nothing is retried. The windows that did open stay, and this terminal still opens the first target.

The picker's [multi-select](picker.md#multi-select-and-new-windows) opens several from the list. When a window fails there, the picker stays open for you to try again.

## Snoozing a session

Snooze a session to end it now and come back to it later:

| Where you are | How |
|---|---|
| In the picker | `z`, on the highlighted session, or on [several you've picked](picker.md#snoozing-or-killing-several) |
| In the session | `Alt+Z`, which leaves you on [the Snoozed screen](#when-a-session-leaves-your-terminal), or `Alt+Shift+Z`, which lands you in the shell |
| Anywhere else | [`xctl snooze`](commands.md#xctl-snooze) and its name |

It ends there and then, freeing what it ran, and is [asleep](#sleeping-sessions) until you open it, [wake it](picker.md#waking-a-session) with `z` again, or bring it back with [`xctl start`](commands.md#xctl-start). It keeps its name, its label, its scrollback, the directory it was working in and its [resume hook](resume.md). Nothing else wakes it, a restart included, even when that hook is [eager](resume.md#lazy-or-eager).

What runs in the session ends as it does when you close a terminal window. Only the scrollback and the resume hook bring anything of it back.

**After `Alt+Z`** Portal stays on a screen for that session. `Enter` opens it again, `Space` shows what was saved of it, and `Esc` goes to the picker, from where `Esc` goes to the shell.

**When it asks.** Asked to snooze several, the picker always asks, once for them all. For one, it asks before it ends anything at work, going by what the session runs as you press the key:

- a program has the terminal, such as a build, an editor or an agent Portal can't hear, and it is named;
- a program is suspended at the prompt, as `Ctrl+Z` leaves an editor;
- the session's [agent says it is working](how-it-works.md#hearing-agents), or anything it has started does, or it runs on in the background;
- Portal can't tell, as of `top` on macOS or anything under `sudo`, or of a session that isn't answering.

A shell at its prompt is snoozed at once. So is an agent that is waiting or asking, or was stopped by an error, where nothing else runs beside it.

`y` snoozes it, and `Esc` leaves it running, and goes back into it if you came by `Alt+Z` or `Alt+Shift+Z`. The command can't ask, so it leaves the session running and says why, unless you give it `--force`.

**What it doesn't ask about.** The snooze ends these unasked:

- a job of the shell's own that runs on in the background, as with `make &`. A prompt's own helpers look just the same, and a prompt with nothing running would have you asked each time;
- what the shell does itself, in a subshell too, such as a loop between two commands;
- `top` on macOS, or anything under `sudo`, that you suspended;
- in zsh, a `$(…)` whose program reads something other than the terminal, as with `x=$(ssh -n …)`. It looks just as a plugin's helper does;
- after `set +m`, a program that doesn't read the terminal. The shell then gives it no process group of its own to know it by;
- what an agent at rest started itself, such as a dev server.

**It can ask at a bare prompt too.** In bash, a pipeline or a `<(…)` that your startup files leave running keeps hold of the terminal, so it counts as a program there for as long as it runs. A pipeline whose first program is given `</dev/null` doesn't.

**When it can't.** The session runs on, and a line says why:

- it isn't answering;
- another terminal is opening it at that moment;
- it is so new that Portal hasn't saved it yet;
- it asked you nothing, and a program has started there since.

One that was told to end and hasn't may still go to sleep, and one that stops answering may have ended by itself. The line says which.

**What else to know:**

- If you had already left the [agent](resume.md#an-agents-conversations) its resume hook was for, the hook goes. The session comes back at a shell, in the directory you were in.
- A session open in another terminal is snoozed all the same, and the Portal attached there [says so](#when-a-session-leaves-your-terminal), ready to open it again.
- If you quit Portal straight after `z` or `Alt+Z`, close its window, or press `Alt+Shift+Z`, Portal sees the snooze through first, for six seconds at most. It says so if the snooze failed, or if it gave up waiting. Open another session instead, and the snooze goes on beside it. The next picker tells you if it fails, or Portal as it exits.
- If you open a session by name as it is being snoozed, Portal waits for it to end, then brings it back.

To be done with a session, [kill it](#killing-a-session).

## Killing a session

Kill a session when you're done with it:

| Where you are | How |
|---|---|
| In the picker | `k`, on the highlighted session, or on [several you've picked](picker.md#snoozing-or-killing-several) |
| In the session | `Alt+Q`, which lands you in the picker, or `Alt+Shift+Q`, which lands you in the shell |
| Anywhere else | [`xctl kill`](commands.md#xctl-kill) and its name |

It ends there and then, and leaves your list. A stray kill loses only what was running: for 30 days the session is under [`KILLED`](picker.md#what-youve-killed), at the foot of the picker's list, where opening it brings it back as a [sleeping one](#sleeping-sessions) comes back. After that it goes for good.

A session open in another terminal is killed all the same, and the Portal attached there [says so](#when-a-session-leaves-your-terminal), ready to open it again.

The keys ask first only when [a snooze would](#snoozing-a-session), and in the same way. `y` kills it, and `Esc` leaves it running, and goes back into it if you came by `Alt+Q` or `Alt+Shift+Q`. `xctl kill` never asks.

## Inside a session

Portal runs `zmx attach` itself and stays running while you're attached, watching for [its own keys](#keys-in-a-session). Inside a session, Portal switches the terminal you typed in rather than attaching within it, so sessions never nest. Keys you type while it switches are dropped: they reach neither session. When the session itself ends, Portal exits to the shell as plain `zmx attach` would.

## Labels

A session's name is zmx's and never changes. What the picker shows is its label, which starts as the name. Set it with `r` in the picker, or with [`xctl rename`](commands.md#xctl-rename) inside the session. A relabelled session keeps its [resume hook](resume.md), which is keyed by the name.

A label takes any printable text, less any space around it. Empty text, or the session's own name, resets it to the name. One holding a control or formatting character is refused, and the session keeps the label it had. Both the picker and the command say:

```text
label refused: it holds a control or formatting character, such as a newline, tab or escape
```

## Keys in a session

Portal stays running while you're attached, watching for six keys of its own. Everything else reaches the session untouched.

| Key | Action |
|---|---|
| `Alt+D` | Detach, back to the picker, with the session highlighted |
| `Alt+Shift+D` | Detach, straight to the shell |
| `Alt+Q` | [Kill](#killing-a-session) the session, and go to the picker, with the next session highlighted |
| `Alt+Shift+Q` | Kill the session, and go to the shell. The picker opens only if it [has to ask first](#killing-a-session) |
| `Alt+Z` | [Snooze](#snoozing-a-session) the session, and stay on [a screen that opens it again](#when-a-session-leaves-your-terminal) |
| `Alt+Shift+Z` | Snooze the session, and go to the shell. The picker opens only if it [has to ask first](#snoozing-a-session) |

If you typed `zmx attach` inside the session, Portal can't be sure which session the terminal shows. For a kill or a snooze the picker then opens with nothing killed or snoozed, and says why.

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

- **Caps Lock adds Shift.** `Alt+D` arrives as `Alt+Shift+D`, and detaches to the shell. `Alt+Q` arrives as `Alt+Shift+Q`, and kills to the shell. `Alt+Z` arrives as `Alt+Shift+Z`, and snoozes to the shell.
- **Escape then a letter can count as Alt.** `Alt+<key>` is sent as Escape then the key, and over a slow link the two you type can look the same. Escape then `q` kills the session, Escape then `z` snoozes it, and a capital does the same and goes to the shell. In vim, that is Escape then `ZZ` or `ZQ`. It asks first with an editor there, and a session killed is kept for 30 days. If it catches you, [bind those actions to other keys](configuration.md#rebinding-the-attach-keys).

### Portal over ssh from a Portal session

These keys act on the local session: your own Portal catches them before ssh sees them. Nothing is lost, since a detach only detaches, a snoozed session comes back as you open it, and a killed one is [kept for 30 days](#killing-a-session). To drive the Portal on the other machine, bind other keys in its `config.json`, and yours passes them through.

## One terminal at a time

Opening a session takes it from every other terminal showing it, so it is sized and drawn for yours from the first frame. That holds however you open it.

- Nothing is killed, and nothing is typed into the session.
- If two terminals open one session at once, the later one has it.
- If the session ends while it's being taken, Portal says `No session found: <name>`, and makes no empty one in its place.

A plain `zmx attach` on the session is detached to its shell. A Portal attached there lands on [a screen that says where the session went](#when-a-session-leaves-your-terminal).

## When a session leaves your terminal

Another terminal can open the session you're in, snooze it or kill it. Portal then shows where it is, in place of the shell. It does the same once you snooze the session yourself with `Alt+Z`.

**Opened somewhere else:**

```
⇄ Open on another device

release checklist

Taken by SSH from 192.168.1.20.

⏎ take it back   space watch   esc picker
```

It names where the session went as closely as Portal can tell:

- `SSH from <address>`, if it was taken over ssh;
- `<App> on this Mac`, such as `Ghostty on this Mac`, if the terminal names its app;
- `another terminal on this Mac`, if not.

**Snoozed**, by `Alt+Z`, by another picker or by `xctl snooze`:

```
⏾ Snoozed

release checklist

Snoozed 14 hours ago.

⏎ open   space preview   esc picker
```

After `Alt+Z` the title is `Snoozing` until the session is asleep, and `Enter` only says that it is being snoozed. If it can't be snoozed, the title is `Running in the background`, and the screen says why.

**Killed from somewhere else**, by another picker or by `xctl kill`:

```
✕ Killed

release checklist

Killed 5 minutes ago.

⏎ open   space preview   esc picker
```

Portal [keeps it for 30 days](#killing-a-session), and `Enter` brings it back here as it was.

You see neither screen where you ended the session yourself with `Alt+Shift+Z`, `Alt+Q` or `Alt+Shift+Q`. You do if you ran `xctl snooze` or `xctl kill` inside the session, since Portal can't tell whether you typed that or an agent ran it.

| Key | Action |
|---|---|
| `Enter` | Open the session here: take it back, or bring it back once it was snoozed or killed |
| `Space` | Look at it in the [preview](picker.md#scrollback-preview): live and read-only while it runs, else what was saved of it. `Esc` comes back to this screen |
| `Esc` | Go to the picker, its cursor on the session. A killed one is under [`KILLED`](picker.md#what-youve-killed), and the cursor is on another session |

If Portal can't open it, the screen stays and says why, until the session goes somewhere else. If the session is lost only as Portal attaches to it, the screen has gone by then, and the picker says why instead. Press `Esc` while a session is still coming back, and Portal stops waiting for it: once back, it runs in the background.

The screen follows the session for as long as you leave it up. Open a snoozed session on another device, and the screen says it's there. Snooze it again, or kill it, and it says so. If it's running with no terminal on it, as [waking it](picker.md#waking-a-session) or [`xctl start`](commands.md#xctl-start) leaves it, the title is `Running in the background`.

It takes no key for a moment after it appears or its title changes, so an `Enter` you were typing into the session doesn't open it again. After `Alt+Z`, `Esc` works from the start, and no key has to wait as the title turns from `Snoozing`.

If something else detaches you while another terminal has the session, you land on this screen without the line saying where. If no terminal has it, as when you type `zmx detach` in it, Portal exits to the shell. It does too if you had typed `zmx attach` inside the session, since Portal can't then be sure which session you were in.

If the session ends by itself while the screen is open, as when its shell exits, or a killed one is deleted, the screen says so:

```
✕ Session ended

release checklist

Ended after it was taken by SSH from 192.168.1.20.

⏎ picker   q quit
```

Portal can't tell where a session was ended, so the line names where it had gone. If Portal doesn't know that, it reads `It has ended.`

| Key | Action |
|---|---|
| `Enter` or `Esc` | Go to the picker |
| `q` | Quit to the shell |
