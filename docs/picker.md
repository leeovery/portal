# The picker

This page covers the TUI that `x` opens: its keys, its list and orders, what each card does, the preview, and opening several sessions at once.

- [Keys](#keys)
- [Mouse and touch](#mouse-and-touch)
- [The session list](#the-session-list)
- [Finding a session](#finding-a-session)
- [Snoozing a session](#snoozing-a-session)
- [Waking a session](#waking-a-session)
- [Killing a session](#killing-a-session)
- [Starting a session](#starting-a-session)
- [Editing a project](#editing-a-project)
- [Groups](#groups)
- [Scrollback preview](#scrollback-preview)
- [Multi-select and new windows](#multi-select-and-new-windows)
- [Themes](#themes)

The TUI is one page: the list of your sessions. A scrollback preview opens beside it, and cards open over it to start a session, edit a project, see your groups or pick your themes. It paints its own canvas in the colours of the active theme. Inside a session, the list leaves out the one you're in, and names it at the top right, as `current: tidy the shell setup`.

## Keys

The lists move with the **arrows only**, with no vim or page-jump aliases. The bottom line names the keys that work on the line you're on. Press **`?`** on the list, or on a preview that has the whole screen, for a help modal listing its keys. Over that preview it leaves what's behind in view. A card names its own along its foot.

| Key | Action |
|---|---|
| `↑` / `↓` | Move up / down |
| `Ctrl+↑` / `Ctrl+↓` | Move a screenful, in the preview while it's open |
| `Enter` | Attach to / open the highlighted session, or [fold or open](#headings) the highlighted heading |
| `Space` | Open or close the [preview](#scrollback-preview) of the highlighted session, or [fold or open](#headings) the highlighted heading, as `Enter` does |
| `Shift+↑` / `Shift+↓`, `Home` / `End` | Scroll the preview while it's open, or go to its top or foot. [More keys](#scrollback-preview) page it |
| `/` | Filter the sessions, to [find one](#finding-a-session) |
| `s`, `Tab` | Change the [order](#the-session-list): all, by state, by group, most recent (not while finding, when `Tab` [does something else](#finding-a-session)) |
| `Shift+Tab` | Go back an order (not while finding) |
| `h` | [By group](#by-group), hide the group, or show a hidden one again |
| `g` | Open the [groups card](#the-groups-card), to show one group alone or change your groups (not while finding) |
| `m` | [Pick several](#multi-select-and-new-windows) to open, snooze, wake or kill, starting with the highlighted session, or with none from a heading |
| `t` | Open the theme picker |
| `r` | Rename session (sets its [label](sessions.md#labels)) |
| `z` | [Snooze](sessions.md#snoozing-a-session) the highlighted session, or [wake](#waking-a-session) one asleep |
| `k` | [Kill](#killing-a-session) the highlighted session, or delete one already killed |
| `e` | Edit the highlighted session's project: [name, aliases, group](#editing-a-project) |
| `n` | [Start a session](#starting-a-session) |
| `?` | Show the keys |
| `q` | Quit |
| `Esc` | Clear what you're typing to find by. Otherwise close the preview, and nothing else. With it closed: clear what you're finding by, show every group again after [one alone](#one-group-alone), or clear a [restart's band](#after-a-restart) or a line saying what failed; with none of those, quit |

## Mouse and touch

The picker reads the mouse, so a wheel, a trackpad, or a swipe on a touch terminal scrolls:

- the highlight, through the sessions, the themes or a card's list;
- the preview, when the pointer is over it.

A scroll stays with what it began on. Momentum still running as you close the preview or a panel doesn't carry into the list behind it.

| Tap | What it does |
|---|---|
| A session | Opens it, as `Enter` would. In [multi-select](#multi-select-and-new-windows) it picks the row, as `m` would |
| A folder in the [new-session card](#starting-a-session) | Starts a session there |
| An agent in the [list of them](#starting-an-agent) | Starts it |
| A group in the [groups card](#the-groups-card), or a theme in the [theme picker](#themes) | Highlights it |
| A folder offered to link to a group | Links it. One linked to another group moves on a second tap |
| An order's name, at the top | Puts the list in that order |
| A heading in the list | [Folds or opens](#headings) it, as `Enter` or `Space` would |
| The preview beside the list | Nothing |
| A key named on the last line of a preview that has the whole screen | Presses it, `␣ back` among them |

Selecting text while the picker is open takes your terminal's mouse-override modifier, such as `Shift`-drag in Ghostty.

## The session list

One list, which scrolls. Each row is a session:

- a mark for what it is doing;
- its [label](sessions.md#labels);
- the group and project it lives in;
- a word for the mark, or the program's name for `›`, and how long it has been so. For one with no agent heard in it, that is how long since you were last there. One you snoozed counts from the snooze, and one a restart or a crash ended counts as it did while it ran;
- a green `●` at the far right while the session is open in a terminal, `A` without colour. It comes and goes within a couple of seconds, or within half a minute for a terminal on zmx itself.

A narrow terminal leaves out the word, then the place. A session that isn't answering says so in words at any width.

The top right counts what is running and what is asleep. While a [group is hidden](#by-group), it says how many sessions are in it too, as `16 running · 24 asleep · 9 hidden`. In a terminal under 100 columns it says only `9 hidden`. Inside a session, the counts are the first thing to make room for that session's name.

| Mark | The session |
|---|---|
| `?` | Its agent can't go on without you: it is asking you something, or an error stopped it |
| `←` | Its agent has ended its turn, or has nothing under way: the next move is yours |
| `⠋`, spinning | Its agent is working |
| `›` | Runs a program that Portal [hears nothing from](how-it-works.md#programs-portal-cant-hear), such as `npm`, `vim`, or an agent that never says what it is doing |
| `$` | Is at its prompt, or runs something Portal can't name, as under `sudo` or `top` |
| `⏾` | Is [asleep](sessions.md#sleeping-sessions): opening it brings it back |
| `✕` | Was [killed](#what-youve-killed) in the last 30 days: opening it brings it back |
| `!` | Isn't answering Portal. It keeps its label and its place |

Press **`s`** or **`Tab`** to change the order, `Shift+Tab` to go back one, or tap an order's name at the top. Portal keeps the one in use, in [`prefs.json`](configuration.md#prefsjson):

- **All**: every session in one list, by name, whatever the case. A first picker opens in this order.
- **By state**: what needs you first. Each state has a heading: asking, waiting, working, running, shell and asleep. Under it are its sessions, by name.
- **By group**: a heading for each [group](#groups), by name, then one for the sessions in none. Under it are its sessions, by name. See [By group](#by-group).
- **Most recent**: one run of rows, the newest change first.

In every order, [what you've killed](#what-youve-killed) is at the foot of the list, under a heading of its own.

After you leave a session, the picker opens with the highlight on it, asleep or running, or on its heading where that is folded. So `Enter` goes back in, once the list has been up for a third of a second. If its [group is hidden](#by-group), by group the highlight is on the group's heading. The other orders leave the session out, so there it is on the first row.

When more is below than the screen holds, `▼ 14 more` says how many sessions.

The list follows your sessions while it is open: a row changes its mark as its session does. By state it goes under the new state's heading, and by most recent to the top. In the other orders it stays where it is. The highlight stays on the session it was on, wherever that goes. If the session goes under a folded heading, the highlight goes to the heading.

The list can move just as you press a key or tap. What you press still goes to the session you saw there, or to none at all. If that session has just ended, keys do nothing for a third of a second.

Opening a session that sleeps brings it back, alone or among those picked with `m`. To bring one back and stay in the picker, [wake it](#waking-a-session).

- **One that takes more than a moment** says `Opening <label>…` above the list. Moving to another session, pressing `m`, or `Esc` once it says so, drops the open. A session already on its way back is [woken](#waking-a-session) instead, and the picker stays.
- **One that isn't answering** is asked again before it is opened.
- **One that can't be brought back, or still doesn't answer,** leaves the list up. The reason stays until you've had time to read it and pressed a key. An `Esc` then only answers it: the next one quits.

### Headings

By state and by group, a heading says how many sessions are under it. `▼` marks one that is open and `▶` one folded. The highlight stops on headings as it does on sessions.

- **`Enter`, `Space` or a tap** folds the heading's sessions away, or opens them again. In [multi-select](#multi-select-and-new-windows) `Enter` opens what you've picked instead.
- **An open [preview](#scrollback-preview)** stays open as you fold. `Esc` closes it, and so does `Space` on a session.
- **A folded group** says how many of its sessions are asking or waiting, as `▶ HARBOUR  14   ? 1  ← 2`.
- **A [hidden group](#by-group)** says `hidden` instead, open or folded.
- **[Finding](#finding-a-session)** looks in folded headings too.
- **`z`, `k` and the other keys for a session** do nothing on a heading. `m` starts [picking several](#multi-select-and-new-windows), with none picked yet.

Portal remembers what you fold, in [`prefs.json`](configuration.md#prefsjson), but for [`KILLED`](#what-youve-killed) and hidden groups, which are folded each time a picker opens.

### After a restart

After your Mac restarts, your sessions are [asleep](sessions.md#sleeping-sessions), but for those whose [resume hook is eager](resume.md#lazy-or-eager), and a band says when it restarted. The first session you open, in any picker, takes the band down for good. So does `Esc`, once the preview is closed.

After a logout or a crash that ended your sessions, the band says when they stopped.

### By group

Each group has a [heading](#headings), its name in capitals whatever you typed. Under it are its sessions, by name, running and asleep alike.

- **`h`** hides the group the highlight is in, and `h` again shows it. The highlight goes to its heading.
- **A hidden group** is still here, in its place, folded and grey, as `▶ HARBOUR  14   hidden`. The other orders leave its sessions out, and the top right says how many are hidden.
- **To look in one**, press `Enter` or `Space` on its heading, or tap it. It stays hidden, and is folded again in the next picker.
- **`g`** opens the [groups card](#the-groups-card), which hides and shows groups too.

Portal remembers what you hide. With no groups at all, everything is under `NO GROUP`, and a line says there are none yet. Press `g`, then `n`, to make one.

## Finding a session

`/` on the list opens a box where the orders were. It is fuzzy: the letters you type can match scattered, in order and in any case, so `ptl` finds `portal`. It looks in a session's label, name, directory, group and project, together, so `fix portal` finds the session labelled `fix` in a `portal` directory.

The matches are one list. Those that have what you typed whole come first: names that start with it, then names that have it, then sessions that have it anywhere else, each in name order. Those with its letters scattered come last, the best first. The letters that matched stand out. Where a session matched by something its row doesn't show, such as its directory, that stands where its group and project would. Sleeping sessions and those of hidden groups are among them, and [killed ones](#what-youve-killed) aren't. The top right counts them, as `14 of 40`.

While you type, no match is highlighted, and every key that types goes in the box, `?` included. An open preview beside the list shows the first match.

| Key | Action |
|---|---|
| `Enter`, `Tab`, `↑` / `↓` | Browse the matches, from the first |
| `Esc` | Clear it, back to the list as it was. As you browse, `Esc` closes an open preview first |

Browsing, the list's own keys work on the matches: `Enter` opens one, and `Space`, `z`, `k` and the rest do as they always do. `/` goes back to the box, and `Esc` clears it, leaving the highlight on the session it was on.

While nothing matches, the keys go on typing. They go back to the box when the last match goes too, as when you kill it.

In [multi-select](#multi-select-and-new-windows) you can pick among the matches as you browse them. `Esc` then leaves multi-select and keeps what you typed, and a second `Esc` clears it. With the preview open, one more comes first, to close it.

[`x /term`](sessions.md#searching-your-sessions) and `x -f <text>` open the picker finding by that text, ready to browse, or in the box where nothing matches it. `-f` is fuzzy too. `x /term` finds only sessions that hold the term whole, until you change it. A picker opened by a search shows each session's folder in place of its group and project for as long as it is open, whatever you type.

## Snoozing a session

`z` on the list [snoozes](sessions.md#snoozing-a-session) the highlighted session. What runs in it ends now, and it is asleep until you open it or [wake it](#waking-a-session). It stays in the list, with the highlight on it still, and keeps its scrollback and its [resume hook](resume.md). With a hook, its command runs again as the session comes back; with none, it comes back at a shell. To snooze several at once, [pick them](#snoozing-or-killing-several) first.

It asks first when a snooze would end something: a program running there, which it names, or an [agent at work](how-it-works.md#hearing-agents). It asks too when Portal can't tell. A shell at its prompt goes at once, and so does an agent that is waiting or asking. [When it asks](sessions.md#snoozing-a-session) has the whole of it. `y` snoozes it, and `Esc` leaves it running. The question takes no key for a third of a second, in case one was already on its way. Nothing saved is lost either way.

Until the session is asleep, opening it or pressing `z` again only says that it is being snoozed. Quit straight after `z`, and Portal [sees it through](#quitting-straight-after) first.

After a snooze that didn't ask, or a [wake](#waking-a-session), a second `z` within 600 ms does nothing, and starts the wait again. So one pressed twice, or held down, doesn't undo what it has just done. Move the highlight yourself and it works at once, so `z`, `↓`, `z` snoozes two as fast as you can press them.

## Waking a session

`z` on a sleeping session wakes it, and leaves you in the picker with the highlight on it. The session comes back as it does when you open it: under its own name, in its last working directory, with its scrollback. Its [resume hook](resume.md) runs straight away. The last line says which `z` does, `z snooze` or `z wake`.

- **A coding agent is heard,** though nobody is in its session: Portal tells it as it starts that its reports are read, as [`xctl start`](commands.md#xctl-start) does. Nothing shows the session as open in a terminal meanwhile.
- **It never asks,** and says nothing once the session is back: its row shows that. One that can't be brought back stays asleep, and a line [says why](troubleshooting.md#a-session-wont-wake).
- **While it wakes,** `Enter` opens it, and `z` or `k` only says that it is being woken.
- **Quit straight after,** and Portal goes once the agent has been told. That is under a second for most, and [six at most](#quitting-straight-after) for a command that never asks.

`z` is for the session as the list showed it when you reached for the key. If it was running there and has gone to sleep since, `z` leaves it asleep, and if it was asleep and runs by now, `z` leaves it running.

A [killed session](#what-youve-killed) isn't asleep, and `z` does nothing on one.

## Killing a session

`k` on the list kills the highlighted session, running or asleep, at once. It goes from its place in the list to [`KILLED`](#what-youve-killed), at the foot. The highlight moves to the next session. Until the one killed has gone, a key on it only says that it is being killed.

After a kill that didn't ask, a second `k` within 600 ms does nothing, and starts the wait again. So a `k` pressed twice kills one session and no more, and so does one held down, as most keyboards repeat a held key sooner than that. Move the highlight yourself and it works at once, so `k`, `↓`, `k` is as quick as you are.

It asks first only when [a snooze would](sessions.md#snoozing-a-session): when a kill would end a program or stop an agent at work, or Portal can't tell. `y` kills it, and `Esc` keeps it. The question takes no key for a third of a second, in case one was already on its way.

`k` is for the session as the list showed it when you reached for the key. If it was asleep there and has been opened elsewhere since, `k` leaves it running, and the picker says so, even where the list has only this moment caught up. To kill several at once, [pick them](#snoozing-or-killing-several) first.

### What you've killed

A killed session is kept for 30 days, then goes for good. Until then it is under `KILLED`, the last heading in the list, which is there only while something is under it. It is folded each time a picker opens: `Enter`, `Space` or a tap opens it. The newest killed is first, and each says how long it has left, as `26d left`.

| Key | On a killed session |
|---|---|
| `Enter` | Bring it back, and open it: its name, label, folder, scrollback and [resume hook](resume.md) are as they were |
| `Space` | [Preview](#scrollback-preview) what was saved of it |
| `k` | Delete it now. Nothing brings it back after that, so this always asks. One you've brought back somewhere else meanwhile is left alone |

The other keys for a session do nothing on one.

Only opening one brings it back: from this heading, or from [the screen](sessions.md#when-a-session-leaves-your-terminal) left in a terminal that had it open. No restart, `x <name>` or eager resume hook does. Nothing else shows it either. It isn't counted at the top right, found by `/`, `x /term` or `-f`, or shown with [one group alone](#one-group-alone). Killed sessions of a [hidden group](#by-group) are here all the same.

A session that ends by itself, as when its shell exits, isn't killed, and isn't kept here. See [What comes back, and what doesn't](how-it-works.md#what-comes-back-and-what-doesnt).

`Alt+Q` inside a session kills it too, and `Alt+Shift+Q` kills it and goes to the shell; see [Keys in a session](sessions.md#keys-in-a-session).

### Quitting straight after

Quit straight after a kill, a snooze, a [wake](#waking-a-session) or a rename, or close the window, and Portal sees it through, for six seconds at most in all. After a second it says what it is waiting for, and it says if anything failed or it gave up. What worked it says nothing of. Open another session instead, and it goes on beside that. If it is still going when you're next in the picker, the picker says so and tells you if it fails.

## Starting a session

`n` opens a card to start a session in. It lists the folder you ran `x` from, then your projects, most recently used first. Each has its group, its folder, and how long ago you last started a session there. A project of a [hidden group](#by-group) shows only once you type for it.

Portal remembers a project as you start a session in it. One whose directory is gone, rather than on a disk that isn't mounted, is dropped as the picker opens; see [`projects.json`](configuration.md#projectsjson).

Type to narrow the list. A project's name and aliases are matched as [finding a session](#finding-a-session) matches, scattered letters too. Its group and its folder must hold what you type whole. The best match is first. Type a path, such as `~/Code/new`, and its folder is offered once Portal has found one there, with the folders you could go on to under it. A folder inside a git repository starts its session at the repository's root, as [`xctl open -p`](commands.md) does.

| Key | Action |
|---|---|
| `↑` / `↓` | Move up / down |
| `Ctrl+↑` / `Ctrl+↓` | Move a screenful |
| `Enter` | Start a session in the highlighted folder, with a shell |
| `Ctrl+Enter`, `Ctrl+O` | [Start an agent](#starting-an-agent) there, once you've listed one |
| `Tab` | Open the project's card; see [Editing a project](#editing-a-project) |
| `Esc` | Clear what you have typed, then back to the list. While the card says it is starting a session, that session still starts, and shows in the list, but isn't opened |

`x -e "make dev"` or `x -- make dev`, with no target, opens the picker on this card, and the session you start runs the command. Add `-f api` to have `api` typed in it already. `Esc` on that card clears what is typed, and the next leaves Portal, with no session started. If one was already starting, it still starts, though it isn't opened, and Portal says its name as it exits.

### Starting an agent

List your agents in [`config.json`](configuration.md#agents), and the card starts them too. `Ctrl+Enter` starts your agent in the highlighted folder. If you've listed several, it opens a list of them, the first highlighted:

| Key | Action |
|---|---|
| `↑` / `↓` | Move up / down |
| `Ctrl+↑` / `Ctrl+↓` | Move a screenful |
| `Enter` | Start the highlighted agent, in the folder that was highlighted on the card |
| `Esc` | Back to the card, as you left it |

`Ctrl+O` does the same as `Ctrl+Enter`, in any terminal. Some terminals send `Ctrl+Enter` as a plain `Enter`, which starts a shell. In those the card's bottom line names `^o` in place of `^⏎`.

The agent runs in a session of its own, and quitting it leaves you in a shell there. On the card that `x -e` opens, the session runs the command you gave, so neither key does anything.

## Editing a project

`e` on a session in the list opens its project's card, as `Tab` does on a project in the [new-session card](#starting-a-session). It has a **Name**, **Aliases** and a **Group**.

- `Tab` (or `↑`/`↓`) moves between the fields, and `←`/`→` along the aliases or the groups.
- To add an alias, land on `+ add`, press `Enter` (or `+`), type it, and press `Enter` to save.
- Press `x` on an alias to remove it. One you have since pointed at another directory is kept, and the card says so.
- A group chosen is set on this project alone, and saved as you leave the field. `Ctrl+C` before then drops it, as does an error that ends Portal.
- `+ new` makes a group, or picks the one there is by the name you type.
- A group another program has just renamed or deleted isn't made again: the card says it has gone.
- `f` goes back to its folder's group, and the line under the groups says which that is.
- `d` on the **Name** removes the project, after a prompt: Portal forgets its name and group. Its sessions, its aliases and your files stay, and so do the folders linked to its group.
- Every edit saves with no separate confirm step, and `Esc` never discards saved work: it backs out the current edit or closes the card.

**An edit Portal can't save** goes back to what it was, and a line above the card's keys says why. So does an alias that already names another directory, or one that [its line can't hold](configuration.md#aliases), such as a name with `=` in it. A new group's name stays in its box, for you to change.

The line stays until you press another key, and for a name or a group at least three seconds. Close the card before then, and you're told over the list, in the next picker, or as Portal exits.

**Quit while an edit is still saving**, or a session is still starting, and Portal waits for it, for six seconds at most. It says so if it failed or was still going.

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
# Everything under ~/Code/harbour is in harbour
xctl group link harbour ~/Code/harbour

# The project blog is in personal, wherever it is
xctl group add personal blog
```

- A group's name is any printable text, with the spaces around it dropped. Names that differ only in case are one group: `Work` and `work` are the same.
- A linked folder that isn't there for now, such as one on a disk you've unplugged, keeps its link.
- Deleting a group deletes no project and no session.

### The groups card

`g` on the list opens a card of every group, on the one the highlight is in, or the one shown alone. Each says its folders, how many projects are in it, and how many of its sessions are in each state, leaving out those asleep. A hidden group says `hidden` in place of those, even while one of its sessions is asking you something.

| Key | Action |
|---|---|
| `↑` / `↓` | Move up / down |
| `Ctrl+↑` / `Ctrl+↓` | Move a screenful |
| `Enter` | Show only this group. On `all groups`, show every one again. Hidden ones stay hidden |
| `h` | Hide the group, or show it again. On `all groups`, show every hidden one |
| `n` | Make a group: type its name and press `Enter`, and its own card opens for its folders |
| `e` | Open the group's own card, for its name and its folders |
| `d` | Delete the group, after a confirmation |
| `Esc` | Back to the list |

A new name counts once it's saved. Until then the card says it is still saving, and nothing else about your groups can be changed. If another program gives that name to a group meanwhile, yours is refused, and stays in its box for you to change.

### One group alone

`Enter` on a group shows only its sessions, in any order, even where the group is hidden. The top right counts those alone, and a group you had [folded](#by-group) opens. `no group` can be shown alone too.

- A band says `Showing harbour only.` until `Esc` shows every group again. With the preview open, `Esc` closes that first. Closing the picker ends it too.
- [Finding](#finding-a-session) still looks in every group, and goes back to the one shown.
- A session you start for another group is made, and waits off the list until every group is shown.
- Hide the group shown alone, and the others come back. A hidden one that you show stays alone. Delete it, and every group is shown.
- If another program renames or deletes it, every group is shown, and the picker says why.

### A group's own card

It has a **Name** and its **Folders**. `Tab` moves between the two, and `←`/`→` along the folders.

- To link a folder, land on `+ add` and press `Enter`, then type its path. The folder is offered once Portal has found it, with those you could go on to under it. `Enter` links the highlighted one.
- A folder is linked to one group. One linked to another says so, and moves only when you press `Enter` again.
- `Enter` on a folder changes it for another, and `x` unlinks it. Its files are left alone.
- Each change saves as you make it, as [a project's](#editing-a-project) do.
- If the group is renamed or deleted elsewhere while its card is open, the card says it has gone and changes nothing.

## Scrollback preview

`Space` on a session opens a preview of its screen and scrollback, read live from the session, so you can see where it has got to without attaching. It follows the highlight from session to session, and reads the one it shows again about once a second, holding the place you scrolled to.

The preview is read-only: it changes nothing about the session, and doesn't count as opening it.

- **In a terminal 100 columns wide or more,** it opens beside the list, and the list's keys all still work. `Esc` closes it, or `Space` on a session, and `Esc` does nothing else as it does: what you're finding by, what you've picked and one group shown alone stay as they were. Only what you're still typing in the find box, and a line saying what failed, have `Esc` first. Leave it open, and the next picker opens with it too.
- **In a narrower one,** it takes the whole screen, and `Space` or `Esc` goes back to the list. The picker always opens on its list there.

| Key | Action |
|---|---|
| `Shift+↑` / `Shift+↓` | Scroll a line |
| `Ctrl+↑` / `Ctrl+↓`, `PgUp` / `PgDn`, `b` / `f` | Scroll a page |
| `u` / `d`, with `Ctrl` or without | Scroll half a page |
| `Home` / `End` | Go to the top of the history, or the foot |

While you type what to find by, the letters, `Ctrl+U`, `Ctrl+D`, `Home` and `End` are for the text. The others scroll the preview still.

Over the whole screen it has these too, and the list's other keys do nothing until you're back on it:

| Key | Action |
|---|---|
| `↑` / `↓` | Previous / next session in the list (wraps) |
| `Enter` | Open this session, or in [multi-select](#multi-select-and-new-windows) every one you've picked |
| `z` | Snooze this session, or wake it if it's asleep. Not in multi-select |
| `Space` / `Esc` | Back to the list |

It shows the session's screen as its own terminal has it, from its left edge and its foot. A session at work in a wider terminal is cut at the edge of the box, never wrapped or scaled. Above the screen is up to 10,000 lines of history, all that zmx keeps. The box is drawn in a colour no other frame has. Its title is `◉ preview`, the session's label, what it is doing, and how long it has been so.

A [sleeping session](sessions.md#sleeping-sessions) shows what was saved for it, and previewing it doesn't bring it back, though `z` there does. For a full-screen program, such as an editor, that is its last screen: one screen, with no history above it. For anything else it is the saved scrollback.

- A sleeping session with nothing saved renders `(nothing saved to preview)`.
- A session still being read renders `(reading history…)`.
- A session that doesn't answer in time renders `(session not answering)`.
- One whose history can't be read renders `(history unavailable)`.
- One that has ended renders `(session gone)`.
- A heading renders `(no session here)`.

Each stays only until there is something to show. The preview keeps reading, so a session that comes back to life shows in it. A read that fails once the preview shows the session leaves what it shows as it was, with two exceptions:

- a session that has ended is replaced by `(session gone)`;
- what was saved for a sleeping one is replaced as soon as it runs again, by its own screen or the line saying why there is none.

## Multi-select and new windows

Press **`m`** on the list to pick several sessions, to open, snooze, wake or kill together. It starts with the highlighted one, or on a heading with none. Then `m` on any row picks it or unpicks it, and the top left counts them, as `2 selected`. It works in every terminal, over SSH too; only opening several needs [one Portal can open windows in](#which-terminals).

While you pick, every session has a box at its left: `■` once it is picked, its name in the same colour, and `□` until then. The lines under the header and over the footer take the colour of a picked one's. The footer leads with open, snooze and kill, each with how many sessions it would act on: with four picked and one of them asleep, `⏎ open 4 · z snooze 3 · k kill 4`. With only sleeping ones picked it is `z wake 4`. It leaves out any that would do nothing, as opening is while one of those picked is being killed.

Press **`Enter`** to open all you've picked at once, each in its own window. The picker's own window takes one of them, so no empty picker is left behind. `Esc` unpicks them all and leaves the mode.

| Key | Action |
|---|---|
| `m` | Pick the highlighted session, or unpick it |
| `↑` / `↓` | Move between sessions |
| `Space` | Open or close the preview, or [fold or open](#headings) a heading |
| `/` | [Find](#finding-a-session) |
| `Enter` | Open every session picked. One alone opens in this window, and with none you leave the mode |
| `z` | [Snooze every session picked](#snoozing-or-killing-several), or wake them where they're all asleep |
| `k` | [Kill every session picked](#snoozing-or-killing-several) |
| `Esc` | Close the preview, or with it closed, unpick them all and leave the mode |
| `r`, `n`, `e` | Nothing, until you leave the mode |

What you've picked stays picked as you find, scroll, reorder, hide a group, [show one alone](#one-group-alone) or open the preview. `Enter`, `z` and `k` are for every one, shown or not and wherever the highlight is, and the top left says how many aren't shown, as `2 selected, 1 not shown`. One killed elsewhere meanwhile is unpicked.

While the windows are opening, `Esc` or `Ctrl+C` stops the rest.

Before any window opens, Portal asks each session picked whether it is there. If one has gone or isn't answering, nothing opens, and the line above the list names it, by its label. One that has gone is unpicked; one not answering stays picked, so `Enter` asks it again.

Each window has 8 seconds to start attaching before Portal counts it as failed. If one fails, the windows that did open stay, and so does the picker. Only the sessions that opened are unpicked. The failed ones stay picked, as does the one meant for the picker's own window, so `Enter` again opens what's left.

The command line's [several targets](sessions.md#several-sessions-at-once) treat a failure differently.

### Snoozing or killing several

With several picked, `z` and `k` are for them all, and where a question is asked it is asked once, before anything ends. It lists the sessions by name, one to a bullet, and `↑` / `↓` scroll it where there are too many to show. `y` goes ahead and ends the pick. `Esc` goes back to it as it was.

- **`z`** snoozes those running, and always asks, even when nothing would be cut short. Beside each session it says what the snooze [would end](sessions.md#snoozing-a-session): `its agent is working`, `make is running`, or `can't tell`. It leaves out those asleep already.
- **`z` with every one of them asleep** [wakes](#waking-a-session) them all, asking nothing.
- **`k`** asks only when one of them is at work, or Portal can't tell. The question then names them all, saying which is at work and which are asleep.

Each leaves out a session already on its way out, or on its way back, and says so when that leaves none. One that was at rest as you pressed the key, and has begun something by the time its turn comes, is left running, and Portal says so. So is one that was asleep as you killed it and has been opened since.

A few are done at a time. Each that can't be done is named with why, and the rest go ahead. Quit meanwhile, and Portal [sees them through](#quitting-straight-after) for as long as it does one, and names any it hadn't begun, which it then leaves alone.

With one session picked, each does what it does on the highlighted session outside the mode, asking only what it would there. [Killed sessions](#what-youve-killed) have no box, and can't be picked.

### Which terminals

Opening windows needs a supported terminal. **Ghostty** works out of the box; other terminals are configured through [`terminals.json`](custom-terminals.md).

macOS must allow windows to be opened in Ghostty, under System Settings → Privacy & Security → Automation. Without that, Portal stops at the first window and says `Ghostty needs permission to open new windows`, and where to grant it.

- On an unsupported terminal, Portal shows a banner naming the detected terminal and its bundle id, the key to copy into `terminals.json`.
- No banner shows for a remote or mosh client, which has no local window to name. Nor does one for a session when Portal can't tell which terminal it is shown in, as with several raw `zmx attach` windows on it.

On any of these, **`m`** still picks, and `z` and `k` snooze, wake and kill what you've picked. `Enter` with two or more picked opens nothing, and the bottom line doesn't name it. Press it all the same, and Portal says nothing opened and why: `over a remote connection`, `can't tell which terminal Portal is running in`, or the terminal's name. Every session stays picked.

Opening a single session with `Enter`, picked or not, still works, since that takes the window you're in. Run `xctl doctor` to see what Portal detects.

## Themes

Press `t` for the theme picker, a card over the middle of the list. The list behind it is drawn in each theme as you reach it. [Themes](theming.md#choosing-a-theme) says how to pick one for dark and one for light, and covers writing your own.

The card [opens by itself](theming.md#when-it-opens-by-itself) the first time of all, to ask which you want.
