# Coming from an older version

- [From 2.12.0 or earlier](#from-2120-or-earlier)
- [From 2.6.0 or earlier](#from-260-or-earlier)
- [From 2.5.0 or earlier](#from-250-or-earlier)
- [From 1.1.5](#from-115)
- [From the tmux version](#from-the-tmux-version)

## From 2.12.0 or earlier

`Alt+Z` leaves you on a [screen that says the session is snoozed](sessions.md#when-a-session-leaves-your-terminal), where it used to go to the picker. `Enter` there opens the session again, `Space` previews it, and `Esc` goes to the picker, with the session highlighted. `Alt+Shift+Z` still goes to the shell, and `z` in the picker stays in the picker.

## From 2.6.0 or earlier

Portal has ten more themes of its own, so their names are taken: `nord-light`, `gitlab-light`, `catppuccin-mocha`, `catppuccin-latte`, `gruvbox-dark`, `gruvbox-light`, `rose-pine`, `rose-pine-dawn`, `github-dark` and `github-light`. A theme file of yours by one of them is refused as a `reserved name`, and if it's the theme you have set, Portal draws its own of that name instead. To keep yours, rename the file, say to `gruvbox-dark-mine.theme`, and the name in [`config.json`](configuration.md#configjson) with it.

## From 2.5.0 or earlier

Your settings have a file of their own now, [`config.json`](configuration.md#configjson), and Portal no longer reads them from [`prefs.json`](configuration.md#prefsjson). Nothing copies them for you. Until you do, Portal has its default attach keys and resume mode, no agents to start, and it asks you to pick your themes.

Make `config.json` beside your `prefs.json`, [where Portal keeps its files](configuration.md#where-portal-keeps-its-files). If you set `PORTAL_PREFS_FILE`, set `PORTAL_CONFIG_FILE` to the new file too, or Portal looks for it in its config directory. Copy into it whichever of these your `prefs.json` has, each as it is written there: `theme`, `theme_light`, `theme_dark`, `resume_mode`, `keys` and `agents`. For example:

```json
{
  "theme": "nord",
  "resume_mode": "eager",
  "keys": {
    "detach": ["alt+d", "ctrl+o"]
  },
  "agents": [
    { "name": "claude", "run": "claude --name \"$(portal current)\"" }
  ]
}
```

Copy them rather than move them: a Portal left open from before still reads them from `prefs.json`, and what stays there does no harm. If you kept `prefs.json` in your dotfiles, `config.json` is the one to keep there now.

## From 1.1.5

Your running sessions, labels, aliases, theme files and resume hooks all carry on. Your settings don't, until you [copy them to `config.json`](#from-250-or-earlier).

**Before you upgrade,** answer any session still waiting on the old resume panel. This version doesn't know the panel, so one left waiting can end as you open it, and not come back.

**Once you've upgraded,** press `Alt+Shift+D` in each terminal that has Portal open and run `x` again, since it keeps the old version until you leave it. Then move 1.1.5's `projects.json` aside. This version can't read it, and starts a new one:

```bash
mv ~/.config/portal/projects.json \
  ~/.config/portal/projects.json.1.1.5
```

What you'll meet:

- **Nothing resumes until you open it.** The resume panel has gone. After a restart your sessions are [asleep](sessions.md), and opening one runs its resume command straight away.
- **The panel's discard has gone with it.** To drop a sleeping session's command without running it, use `xctl hook rm --on-resume --key <name>`.
- **`lazy` now means asleep until you open it.** It is still the default, in `resume_mode` and for a hook of its own, and [`eager`](resume.md) still runs the command by itself.
- **The list has new orders,** and by project and by tag aren't among them. `s` steps through every session by name, as before, then by state, by group and most recent, and `Tab` does too. By state and by group, the sessions under each heading are by name. To see one project's sessions, find it by name with `/`.
- **The highlight stops on headings,** which it used to pass over. `Enter`, `Space` or a tap on one folds its sessions away, and opens them again.
- **Finding looks in more.** It is fuzzy as before, and still looks in the label, the name and the directory. Now it looks in the project and the group too, and in sleeping sessions. What you typed whole comes first, in name order, and the letters that matched stand out.
- **Each row starts with [a mark](picker.md)** for what its session is doing. The green dot still says that a session is open in a terminal. The other one, for a session waiting on the resume panel, went with the panel. An agent already running may show `›` and its name, as any other program does, until you start it again.
- **Groups take the place of tags.** Your projects' names and tags stay behind in the old `projects.json`. A project is remembered again as you start a session in it, and you make your [groups](picker.md#groups) afresh.
- **The Projects page has gone.** `n` opens a card to start a session in any project, so a new one in this folder is `n`, then `Enter`. `e` edits the highlighted session's project, and `d` on its card deletes the project. `x` does nothing on the list. With no sessions, Portal opens on the empty list.
- **A glob or a search finds sleeping sessions too.** `x 'api-*'` and `x /api` looked only at running ones, and now bring back those asleep.
- **Detach from a session, and the picker opens on it.** The highlight used to start on the first row. If the session's group is hidden, by group it starts on the group's heading, and in the other orders on the first row.
- **`Alt+Z` snoozes the session you're in,** and leaves you on a [screen that opens it again](sessions.md#when-a-session-leaves-your-terminal). `Alt+Shift+Z` snoozes it too, and goes to the shell. Neither reaches the program there any more. If you had bound one to another action, it stays that action's, and you can [give `snooze` or `snooze_to_shell`](configuration.md) a key of its own.
- **A kill no longer asks, unless something is at work.** `k` in the picker and `Alt+Q` in a session kill at once, and what you kill is [kept for 30 days](picker.md#what-youve-killed) at the foot of the list, where opening it brings it back. `Alt+Shift+Q` kills and goes to the shell. It too no longer reaches the program there, unless you'd bound it to another action. If you had turned `kill` off, `kill_to_shell` is on until you [turn that off](configuration.md#rebinding-the-attach-keys) too.
- **A resume script of your own gives way to one line.** If your agent runs a script that hands Portal its conversation, take the script out of the agent's settings and put [Portal's own line](resume.md) there. Leave both in, and whichever runs last wins.
- **`xctl list` prints sleeping sessions too,** after the running ones, so check any script that reads it. `--long` has new columns after the old ones.

### The preview's keys

On a session, `Space` opens the [preview](picker.md) beside the list, whose own keys still work, and closes it.

| Key | In 1.1.5 | Now |
|---|---|---|
| `j` / `k` | Scroll the preview | `Shift+↓` / `Shift+↑` do. `j` does nothing, and `k` kills the session |

In a terminal under 100 columns wide the preview takes the whole screen, as it did. `Esc` closes it either way, as it did. Over the whole screen `k` does nothing.

## From the tmux version

This version is incompatible with its saved state: ask your agent to migrate it.
