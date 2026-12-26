# The picker

This page covers the TUI that `x` opens: its keys, the session list and its three orders, finding a session, snoozing and killing a session, starting a session, editing a project, groups, the scrollback preview, and multi-select with its new windows.

- [Keys](#keys)
- [Mouse and touch](#mouse-and-touch)
- [The session list](#the-session-list)
- [Finding a session](#finding-a-session)
- [Snoozing a session](#snoozing-a-session)
- [Killing a session](#killing-a-session)
- [Starting a session](#starting-a-session)
- [Editing a project](#editing-a-project)
- [Groups](#groups)
- [Scrollback preview](#scrollback-preview)
- [Multi-select and new windows](#multi-select-and-new-windows)
- [Themes](#themes)

The TUI is one page: the list of your sessions, with a scrollback preview that opens beside it, and cards over it to start a session or edit a project. It paints its own canvas in the colours of the active theme. Inside a session, the list leaves out the one you're in.

## Keys

The lists move with the **arrows only**, with no vim or page-jump aliases. Press **`?`** on the list, or on a preview that has the whole screen, for a help modal listing its keys. A card names its own along its foot.

| Key | Action |
|---|---|
| `↑` / `↓` | Move up / down |
| `Ctrl+↑` / `Ctrl+↓` | Move a screenful, in the preview while it's open |
| `Enter` | Attach to / open the highlighted session |
| `Space` | Open or close the [preview](#scrollback-preview) of the highlighted session |
| `Shift+↑` / `Shift+↓`, `Home` / `End` | Scroll the preview while it's open, or go to its top or foot |
| `/` | [Find a session](#finding-a-session) |
| `s` | Change the [order](#the-session-list): by state, by group, most recent (not while finding) |
| `→` | [By group](#by-group), fold or open the group, or its sleeping sessions |
| `h` | By group, hide the group |
| `g` | Open the [groups card](#the-groups-card): show one group alone, or hide, show, make, edit and delete them (not while finding) |
| `m` | Multi-select mode: enter marks the highlighted session, then toggle any row's mark |
| `t` | Open the theme picker |
| `r` | Rename session (sets its [label](sessions.md#labels)) |
| `z` | [Snooze](sessions.md#snoozing-a-session) the highlighted session |
| `k` | Kill session, after a confirmation |
| `e` | Edit the highlighted session's project: [name, aliases, group](#editing-a-project) |
| `n` | [Start a session](#starting-a-session) |
| `?` | Show the keys |
| `q` / `Esc` | Quit (`Esc` first clears what you're finding by, shows every group again after [one alone](#the-groups-card), or clears a [restart's band](#after-a-restart)) |

## Mouse and touch

The picker reads the mouse, so a wheel, a trackpad, or a swipe on a touch terminal moves the highlight through the sessions, the themes and the lists the cards have, and scrolls the preview when the pointer is over it. A scroll stays with what it began on: momentum still running as you close the preview or a panel doesn't carry into the list behind it.

Tapping a session opens it, as `Enter` would, and tapping a folder in the new-session card starts a session there; in multi-select a tap marks the row instead, as `m` would. In the groups card a tap highlights a group, and one on a folder offered to link links it, or, from another group, moves it on a second tap. Tapping a heading, or the preview beside the list, does nothing. Where the preview has the whole screen, tap a key its last line names to press it, `␣ back to the list` among them. Selecting text while the picker is open takes your terminal's mouse-override modifier, such as `Shift`-drag in Ghostty.

## The session list

One list, which scrolls. Each row is a session: a mark for what it is doing, its [label](sessions.md#labels), the group and project it lives in, a word for the mark, and how long it has been so, which for one with no agent in it is how long since you were last there. A narrow terminal leaves out the word, then the place. The top right counts what is running and what is asleep.

| Mark | The session |
|---|---|
| `?` | Its agent is asking you something |
| `✓` | Its agent has finished, and you haven't looked since |
| `…` | Its agent is working |
| `·` | Its agent is idle |
| `$` | Has no agent in it, as Portal [hears it](how-it-works.md#hearing-agents) |
| `z` | Is [asleep](sessions.md#sleeping-sessions): opening it brings it back |
| `!` | Isn't answering Portal |

Press **`s`** to change the order. Portal keeps the one in use, in [`prefs.json`](configuration.md#prefsjson):

- **By state**: what waits on you first. A heading for each state, asking, finished, working, idle, shell and asleep, and under it the sessions in it, the newest change first.
- **By group**: a heading for each [group](#groups), by name, then `no group`. See below.
- **Most recent**: one run of rows, the newest change first.

When more is below than the screen holds, `▼ 14 more` says how many sessions.

The list follows your sessions while it is open: a row changes its mark, and moves, as its session does. The highlight stays on the session it was on wherever that goes. If a row has just moved as you press a key or tap, you get the session you were looking at, wherever it has gone, or nothing: a key pressed as the highlight's own session ends does nothing, and works again within a third of a second.

Opening a session that sleeps brings it back, alone or among those marked with `m`. One that takes more than a moment says `Opening <label>…` above the list. Moving to another session, or `Esc` once it says so, drops the open: a session already on its way back still wakes, but the picker stays. If it can't be brought back, the list stays and says why. Opening one that isn't answering asks it again. If it still doesn't answer, nothing opens, and the picker says so.

### After a restart

After your Mac restarts, your sessions are [asleep](sessions.md#sleeping-sessions), and a band says when it restarted. The first session you open, in any picker, takes the band down for good. So does `Esc`.

By state then leads with **Running before the restart**: the sessions the restart stopped, those that were asking you something first, each saying what it was doing. Those asleep already are under **Asleep before that**. The headings go once you have opened, or killed, every session the restart stopped. Another restart begins again: those you hadn't opened by then are among the ones asleep before it. One that found nothing running leaves the list as it was, still saying what the restart before it stopped.

After a logout or a crash that ended your sessions, the band says when they stopped, and the heading is **Running before they stopped**.

### By group

A group's heading counts its sessions in each state. Its sleeping sessions are folded into one line under the others, `z 9 asleep`.

- **`→`** folds the group the highlight is in, or opens it again. On the asleep line it opens the sleeping sessions, and in among them it folds them away.
- **`h`** hides the group the highlight is in, in every order. While any is hidden, the list's last line names them, but not while [one group is shown alone](#the-groups-card), and **`g`** opens the [groups card](#the-groups-card), which shows them again.
- On a heading or an asleep line, `Enter`, `z` and `k` do nothing.

Portal remembers what you fold and hide. With no groups at all, everything is under `no group`, with a hint on making one.

## Finding a session

`/` on the list opens a box where the orders were, and the list narrows to the sessions that hold what you type, whatever its case, in their label, name, directory, project or group. The matches are one list in the order of by state, sleeping sessions and hidden groups' among them, each saying where it lives. The top right counts them, as `14 of 40`.

| Key | Action |
|---|---|
| `↑` / `↓`, `Ctrl+↑` / `Ctrl+↓` | Move over the matches, while the letters go on typing |
| `Enter` | Open the highlighted match |
| `Tab` | Hand the keys back to the list, so `Space`, `z`, `k` and the rest work on the matches; `/` goes back to the box |
| `Esc` | Clear it, back to the list as it was |
| `?` | Show the keys |

In [multi-select](#multi-select-and-new-windows) `Enter` hands the keys back too, for the matches to be marked. While nothing matches, the keys go on typing into the box, however you came to it. [`x /term`](sessions.md#searching-your-sessions) and `x -f <text>` open the picker finding by that text, the keys the list's.

## Snoozing a session

`z` on the list [snoozes](sessions.md#snoozing-a-session) the highlighted session: it ends now and is asleep until you open it. It asks first when the session's [agent says it is working](how-it-works.md#hearing-agents), or any part of it does, which a snooze would stop, and when Portal can't tell, as of a session that isn't answering: `y` snoozes it, and `Esc` leaves it running. Nothing saved is lost either way. The highlight moves to the next session, so pressing `z` again snoozes that one too. On a sleeping session `z` does nothing. Leave the picker straight after `z` and Portal sees the snooze through first, saying so when it takes a while.

## Killing a session

`k` on the list asks to confirm before it kills the highlighted session: `y` kills it, and `Esc` keeps it. On a sleeping session it asks the same way before it deletes what was saved. A kill is final, as [`xctl kill`](commands.md#xctl-kill) is: see [What comes back, and what doesn't](how-it-works.md#what-comes-back-and-what-doesnt). `Alt+Q` inside a session asks too, on a prompt with keys of its own; see [Keys in a session](sessions.md#keys-in-a-session).

## Starting a session

`n` opens a card to start a session in. It lists the folder you ran `x` from, then your projects, most recently used first, each with its group, its folder and how long ago you last started a session there. A project of a [hidden group](#by-group) shows only once you type for it.

Portal remembers a project as you start a session in it. One whose directory is gone, rather than on a disk that isn't mounted, is dropped as the picker opens; see [`projects.json`](configuration.md#projectsjson).

Type to narrow the list: what you type can be part of a project's name, alias, group or folder. Type a path, such as `~/Code/new`, and its folder is offered once Portal has found one there, with the folders you could go on to under it. A folder inside a git repository starts its session at the repository's root, as [`xctl open -p`](commands.md) does.

| Key | Action |
|---|---|
| `↑` / `↓` | Move up / down |
| `Ctrl+↑` / `Ctrl+↓` | Move a screenful |
| `Enter` | Start a session in the highlighted folder |
| `Tab` | Open the project's card; see [Editing a project](#editing-a-project) |
| `Esc` | Back to the list. While the card says it is starting a session, that session still starts, and shows in the list, but isn't opened |

`x -e "make dev"` or `x -- make dev`, with no target, opens the picker on this card, and the session you start runs the command. Add `-f api` to have `api` typed in it already. `Esc` goes back to the list, and `n` there opens the card again with the command still to run. A session you attach to instead never runs it.

## Editing a project

`e` on a session in the list opens its project's card, as `Tab` does on a project in the [new-session card](#starting-a-session). It has a **Name**, **Aliases** and a **Group**.

- `Tab` (or `↑`/`↓`) moves between the fields, and `←`/`→` along the aliases or the groups.
- To add an alias, land on `+ add`, press `Enter` (or `+`), type it, and press `Enter` to save.
- Press `x` on an alias to remove it. One you have since pointed at another directory is kept, and the card says so.
- An alias that already names another directory, or that [its line can't hold](configuration.md#aliases), such as one with `=` in it, isn't taken. Nor is any edit that can't be saved. The field goes back, but for a new group's name, which stays in its box for you to change, and a line above the card's keys says why. For an alias that lasts until your next key; for a name or a group, until it has been up three seconds and you have pressed a key that isn't typed into a field, or until the new group's name is saved after all. Close the card or quit before then and it is said over the list, in the next picker, or as Portal exits.
- A group chosen is set on this project alone, and saved as you leave the field; `Ctrl+C` before then drops it, as does an error that ends Portal. `+ new` makes one, or picks the one shown by the name you type. `f` goes back to its folder's group, and the line under the groups says which that is.
- `d` removes the project, after a prompt: Portal forgets its name and group. Its sessions, its aliases and your files stay, and so do the folders linked to its group.
- Every edit saves with no separate confirm step, and `Esc` never discards saved work: it backs out the current edit or closes the card. Quit while one is still saving, or while a session is starting, and Portal waits for it, for six seconds at most, and says so if it failed or was still going.

## Groups

A session is in its project, and its project may be in a group. The session list says both on each row, and one of its [orders](#the-session-list) is by group.

### Which project a session is in

A session's project is the repository its folder is in, or the folder itself outside one. A session in a git worktree is in the repository the worktree came from, wherever the worktree is. Portal records the project as it makes the session, so the session stays in it whatever becomes of the folder. One saved before Portal recorded projects gets its own the next time you open it, or when the save daemon next starts.

### Which group a project is in

A group is a name, such as a client's or a team's. A project is in one group at most, by one of two ways:

- **Its folder.** Link a folder to a group, and every project under it is in that group, those you open later included. With one linked folder inside another, the nearest wins.
- **Its own.** Set a project's own group, and it wins over its folder's.

The [groups card](#the-groups-card) links folders, a project's [card](#editing-a-project) sets its own group, and [`xctl group`](commands.md#xctl-group) does both:

```bash
xctl group link harbour ~/Code/harbour   # everything under ~/Code/harbour is in harbour
xctl group add personal blog             # the project blog is in personal, wherever it is
```

- A group's name is any printable text, with the spaces around it dropped. Names that differ only in case are one group: `Work` and `work` are the same.
- A linked folder that isn't there for now, such as one on a disk you've unplugged, keeps its link.
- Deleting a group deletes no project and no session.

### The groups card

`g` on the list opens a card of every group, on the one the highlight is in, or the one shown alone. Each has its folders, how many projects are in it, and how many of its sessions are in each state, those asleep left out. A hidden group says `hidden` in their place, even while one of its sessions is asking you something.

| Key | Action |
|---|---|
| `↑` / `↓` | Move up / down |
| `Enter` | Show only this group, or on `all groups`, every one but those hidden |
| `h` | Hide the group, or show it again. On `all groups`, show every hidden one |
| `n` | Make a group: type its name and press `Enter`, and its own card opens for its folders |
| `e` | Open the group's own card, for its name and its folders |
| `d` | Delete the group, after a confirmation |
| `Esc` | Back to the list |

**One group alone.** The list shows only that group's sessions, in any order, even where the group is hidden, and the top right counts those alone. A band says `Showing harbour only.` until `Esc` shows every group again. `no group` can be shown alone too. It lasts until you close the picker. [Finding](#finding-a-session) still looks in every group, and goes back to the one shown. Hide that group, and it goes off the list with the others back. Delete it, and every group is shown. So it is when another program renames or deletes it, and the picker says why. A session you start for another group is made, and waits off the list until every group is shown.

A group you had [folded](#by-group) opens as you show it alone.

A group's name is its own once it's saved. Until then Portal changes no group, and says it is still saving. A name another program has given a group meanwhile is refused, and stays in its box for you to change.

A group's own card has a **Name** and its **Folders**. `Tab` moves between the two, and `←`/`→` along the folders.

- To link a folder, land on `+ add` and press `Enter`, then type its path. The folder is offered once Portal has found it, with those you could go on to under it, and `Enter` links the highlighted one.
- A folder is linked to one group. One linked to another says so, and moves only when you press `Enter` again.
- `Enter` on a folder changes it for another, and `x` unlinks it. Its files are left alone.
- Each change saves as you make it, as [a project's](#editing-a-project) do. If the group is renamed or deleted elsewhere while its card is open, the card says it has gone and changes nothing.

**Groups took the place of tags.** Each tag you had is a group now, set on the projects that carried it. A project with several tags took the first; the log names the others.

## Scrollback preview

`Space` opens a preview of the highlighted session's screen and scrollback, read live from the session, so you can see where it has got to without attaching. It follows the highlight from session to session, and reads the one it shows again about once a second, holding the place you scrolled to. The preview is read-only: it changes nothing about the session, and doesn't count as looking at one that has finished.

- **From 100 columns wide it's a box beside the list**, which works as it does without it. `Space` closes it. Portal keeps whether you left it open, in [`prefs.json`](configuration.md#prefsjson), and the next picker opens the same way.
- **Narrower than that, it takes the whole screen**, and `Space` goes back to the list. The picker always opens on its list there.

| Key | Action |
|---|---|
| `Shift+↑` / `Shift+↓` | Scroll a line |
| `Ctrl+↑` / `Ctrl+↓` | Scroll a screenful |
| `Home` / `End` | Go to the top of the history, or the foot |

Over the whole screen it has these too, and the list's other keys do nothing until you're back on it:

| Key | Action |
|---|---|
| `↑` / `↓` | Previous / next session in the list (wraps) |
| `Enter` | Open this session |
| `z` | Snooze this session, and go on to the next |
| `Space` / `Esc` | Back to the list |

It shows the session's screen as its own terminal has it, from its left edge and its foot. A session at work in a wider terminal is cut at the edge of the box, never wrapped or scaled. Above the screen is up to 10,000 lines of history, all that zmx keeps. The box's title is the session's label, what it is doing, and how long it has been so.

A [sleeping session](sessions.md#sleeping-sessions) shows what was saved for it, and previewing it doesn't bring it back. For a full-screen program, such as an editor, that is its last screen: one screen, with no history above it. For anything else it is the saved scrollback.

- A sleeping session with nothing saved renders `(nothing saved to preview)`.
- A session still being read renders `(reading history…)`.
- A session that doesn't answer in time renders `(session not answering)`.
- One whose history can't be read renders `(history unavailable)`.
- One that has ended renders `(session gone)`.
- A group's heading, or a line of sleeping sessions, renders `(no session here)`.

Each stays only until there is something to show: the preview keeps reading, so a session that comes back to life shows in it, and a read that fails once the preview shows the session leaves what it shows as it was. A session that has ended is replaced, by `(session gone)`, and so is what was saved for a sleeping one as soon as it runs again, by its own screen or the line saying why there is none.

## Multi-select and new windows

Press **`m`** on the list to enter multi-select mode, which marks the highlighted session as your first selection. Press `m` again on any row to mark or unmark it. You can also sit in the mode with nothing selected: toggle the auto-marked row off, or enter while a filter matches no session.

Press **`Enter`** to open every marked session at once, each attached in its own host-terminal window. The picker reuses its own window for one of them, so there is never a leftover empty picker window. `Esc` cancels and clears the selection.

| Key | Action |
|---|---|
| `m` | Enter mode marking the highlighted session / toggle a row's mark |
| `↑` / `↓` | Move between sessions (marks persist) |
| `Space` | Open or close the preview |
| `/` | Filter (marks persist underneath) |
| `Enter` | Open every marked session (one marked → a plain attach in place; none → leave the mode) |
| `Esc` | Cancel and clear the selection |
| `z`, `r`, `k`, `n`, `e` | Nothing, until you leave the mode |

Marks are sticky across filtering, scrolling, reordering, hiding a group, [showing one alone](#the-groups-card), and the `Space`-preview round-trip, and `Enter` opens every one, shown or not. The top left says how many aren't, as `2 selected, 1 not shown`; a session killed elsewhere while you were in the mode drops out of the selection. While the windows are opening, `Esc` or `Ctrl+C` stops the rest.

Before any window opens, Portal asks each marked session whether it is there. If one has gone or isn't answering, nothing opens, and the line above the list names it. One that has gone loses its mark; one not answering keeps it, so `Enter` asks it again.

Each window has 8 seconds to start attaching before Portal counts it as failed. If one fails, the windows that did open stay, and so does the picker. Only the sessions that opened lose their marks. The failed ones stay marked, as does the one meant for the picker's own window, so pressing `Enter` again opens what's left. The command line's [several targets](sessions.md#several-sessions-at-once) treat a failure differently.

### Which terminals

Opening host windows needs a supported terminal. **Ghostty** works out of the box; other terminals are configured through [`terminals.json`](custom-terminals.md).

macOS must allow windows to be opened in Ghostty, under System Settings → Privacy & Security → Automation. Without that, the burst stops at the first window and Portal says `Ghostty needs permission to open new windows`, and where to grant it.

- On an unsupported terminal, Portal shows a banner naming the detected terminal and its bundle id, the key to copy into `terminals.json`.
- A remote or mosh client has no local window to name, and nor does a session when Portal can't tell which terminal it is shown in (several raw `zmx attach` windows on it, say), so there is no banner.

On any of these, pressing **`m`** does **not** open multi-select. Portal shows a brief note that it isn't available (`over a remote connection`, `can't tell which terminal Portal is running in`, or `on this terminal`) rather than letting you mark sessions for a burst that can never run, and `m` drops out of the `?` help there. Opening a single session with `Enter` still works: it attaches in the current window and needs no host-window support. Run `xctl doctor` to see what Portal detects.

## Themes

Press `t` for the theme picker. [Theme](configuration.md#theme) covers the built-ins, light and dark, pinning one and `NO_COLOR`; [Themes](theming.md) covers writing your own.
