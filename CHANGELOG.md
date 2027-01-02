# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [2.13.0] - 2027-01-02

🔧 Changed

- Snoozing a session from inside it with Alt+Z now leaves you on its Snoozed screen rather than the session list, so you can reopen it with Enter once it's asleep, preview it with Space or press Esc for the list, and if the snooze fails you're told why.

## [2.12.0] - 2027-01-01

✨ Added
- Killed screen for a session killed from elsewhere — windows that had it open now show it, where Enter brings the session back and Space previews it.

## [2.11.0] - 2027-01-01

💥 Breaking
- The idle state is gone and agents that are idle now show as waiting, including after a snoozed session is woken, so update any script that looks for `idle` in `xctl list` output.

🔧 Changed
- Killed sessions are kept for 30 days instead of a week, giving you longer to open them again.

## [2.10.0] - 2026-12-31

Press z to wake a snoozed session without opening it.

✨ Added
- Wake snoozed sessions with `z` from the list or full-screen preview, including several picked at once, so their agents resume while you stay in the picker.

🔧 Changed
- The highlight now stays on a session you snooze instead of moving to the next one.
- Snoozing, killing and deleting sessions no longer show a confirmation message when they succeed.

🐛 Fixed
- Sessions started in the background no longer show as attached when only Portal itself is connected to them.
- Leaving the picker or backing out while a sleeping or killed session is still opening now lets its agent start up as though a terminal were there.
- Closing the terminal window while a session is being brought back can no longer leave Portal hanging.

## [2.9.0] - 2026-12-31

Hidden groups now stay in view when the list goes by group, so you can look inside them or show them again.

🔧 Changed
- Hidden groups now appear by group as grey, folded headings marked as hidden — press `h` to show one again, or press Enter or Space or tap to look inside for that picker only.

🐛 Fixed
- Folding or opening a heading that another picker has just changed now does what the list you saw implied, rather than the reverse.

## [2.8.1] - 2026-12-30

🔧 Changed

- Hidden groups are no longer listed by name within the session list, leaving the header alone to say what is hidden.

## [2.8.0] - 2026-12-30

Killed sessions are now kept for a week, so you can open one again if you want it back.

✨ Added
- Killed sessions, whether from the picker, a key or `xctl kill`, stay under Killed at the foot of the picker for a week — Enter reopens one, Space previews it and `k` deletes it for good after asking.
- Alt+Shift+Q (`kill_to_shell`) kills the session you're in and takes you to the shell, asking first if there's work it might cut short.

🔧 Changed
- `k` and Alt+Q now kill without asking unless something is at work or Portal can't tell.
- A session Portal could never restore is now left running when you try to kill it, and you're told to type `exit` in it instead.

🐛 Fixed
- A session reopened shortly after an interrupted snooze is no longer left asleep when you later close it.

## [2.7.0] - 2026-12-30

An open Portal picker now changes theme as your terminal switches between light and dark.

💥 Breaking
- The theme picker's `d` and `l` keys are gone and Enter no longer fixes a theme straight away — press Enter to use a theme for dark or light (whichever it suits), and Enter again to keep it fixed in both.

✨ Added
- Live light and dark switching — in terminals that report the change, an open picker moves to your other theme without a restart, unless you've fixed one.
- Portal asks you to pick a theme when none is set for your terminal's current light or dark mode — press Esc to keep the Tokyo Night defaults.
- Ten more built-in themes — Catppuccin, gruvbox, Rosé Pine and GitHub in dark and light, plus Nord Light and GitLab Light.

🔧 Changed
- The theme picker is now a card over the session list, with themes grouped into dark and light, and it opens even in small terminals.
- `doctor` now labels a fixed theme as `fixed` when it warns that the theme can't be loaded.

## [2.6.0] - 2026-12-30

💥 Breaking
- Your theme, resume mode, attach keys and agents are now read only from `config.json`, so move `theme`, `theme_light`, `theme_dark`, `resume_mode`, `keys` and `agents` there from `prefs.json` to keep them.

🐛 Fixed
- Saving from Portal no longer drops settings it doesn't recognise or reformats the rest of the file.

## [2.5.0] - 2026-12-30

Start a coding agent or other program straight from the new-session card.

✨ Added

- Start an agent from the new-session card — list each one's `name` and `run` command under `agents` in `prefs.json`, then press Control + Return (or Control + O, which works in any terminal) to start it in the highlighted folder, choosing which if you have several.
- `doctor` now checks your agent list — it reports how many are listed and which entries can't be used.

🔒 Security

- Logs no longer quote any of an unreadable `prefs.json` when reading key settings or saving a theme fails.

## [2.4.0] - 2026-12-29

Snooze or kill several sessions at once from the picker.

✨ Added
- Snooze or kill every picked session with `z` or `k` — several are confirmed in a single prompt that lists them.
- `portal open --resuming <word>` and `portal start --resuming <word>` open the session whose resume command contains that exact word, such as a conversation ID.

🔧 Changed
- Picking is easier to follow — every session gets a checkbox, picked names and page rules are highlighted, and the footer shows how many sessions open, snooze and kill would act on.
- `m` now lets you pick sessions on any terminal, and where Portal can't open new windows only opening two or more at once is refused.
- The highlighted row is shown by its background tint alone, keeping its left bar only without colour or where the tint would be too faint to see.

🐛 Fixed
- Confirming a kill in the picker for a sleeping session that has since woken now asks again instead of killing the running session.
- `portal start` now refuses an empty value for `-s`, `-p`, `-a` or `-z`, so `-p ""` no longer creates a session in the current folder.
- A picker left open no longer keeps using more memory as projects are read or saved.
- When the list empties while you're picking sessions, the footer now shows `Esc` to get out.

## [2.3.1] - 2026-12-29

🔧 Changed
- `Space` on a heading now folds or opens it, as `Enter` does, instead of opening the preview.
- `portal --help` now describes Portal as "The agent-aware session manager for your terminal".

🐛 Fixed
- The arrow on a folded heading now matches the open one, where many fonts drew it at half height.

## [2.3.0] - 2026-12-29

Sessions now show as waiting for your reply until the agent moves on, even after you've looked at them.

💥 Breaking
- The `finished` state is now `waiting`, marked with a green ←, and opening or leaving the session no longer turns it idle while the agent is still running — update any scripts that match `finished`.

🔧 Changed
- Working sessions now show an animated spinner in the list and preview title.
- Sleeping sessions are now marked ⏾ instead of `z`, which is still the key to snooze.

🐛 Fixed
- Agents with any part still running now show as working, rather than finished or idle.

## [2.2.0] - 2026-12-27

Find your sessions more easily, in a list ordered by name that shows what each one is running and has fuzzy search.

💥 Breaking
- `Enter` while typing a search now moves to the results instead of opening one — press `Enter` again to open.
- Snooze now protects running programs — `xctl snooze` leaves such a session alone unless you add `--force`, and the picker asks first.
- `→` no longer folds groups — move to a heading and press `Enter`, or tap it.
- If upgrading straight from 1.1.5, answer any session waiting on the old resume panel first, as it can otherwise end and not come back.
- Files in 1.1.5's formats are no longer converted, including its tags and `appearance` setting — move an old `projects.json` aside so Portal can start a new one.

✨ Added
- An "all" order lists every session by name, and is now the default if you haven't chosen one.
- Sessions running a program now show its name, including in a new last column of `xctl list --long`.
- A green dot marks sessions that are open in a terminal.
- `Alt+Shift+Z` snoozes the session you're in and returns you to the shell, and can be rebound as `snooze_to_shell`.
- The by-state headings can now be folded, like groups.
- Page the preview with `PgUp`/`PgDn` or `b`/`f`, and move half a page with `u`/`d`.
- When run inside a session, the picker's header names the current one.

🔧 Changed
- Search is now fuzzy and highlights what matched, with whole matches listed first.
- Sessions under state and group headings are sorted by name, and sleeping ones are no longer tucked into a separate fold in each group.
- The picker opens with the session you just left highlighted, so `Enter` takes you back in.
- A session snoozed from elsewhere now leaves you on a screen saying so instead of at the shell, and that screen and the taken-over one keep up with where the session goes.
- `x /term` now attaches directly only on a single label, name or folder match, leaving project and group matches to the picker.
- `Esc` now closes the preview beside the list instead of quitting.
- On the new-session card, `Esc` first clears what you've typed, and on a card opened to run a command it then exits Portal.

🗑️ Removed
- The list no longer groups sleeping sessions by what was running before a restart or stop.

🐛 Fixed
- A key you bind yourself now wins over another action's default, instead of falling back to your action's default.
- Quitting after snoozing from inside a session now leaves your shell in the folder the session was working in.
- After a restart, sleeping sessions with no agent activity now show their age from when you were last in them.

## [2.1.0] - 2026-12-27

✨ Added

- Switch the session list's order by clicking or tapping its name in the header, or step through the orders with Tab and back with Shift+Tab.

## [2.0.0] - 2026-12-26

One list of all your sessions, running or asleep, shows what each is doing and lets you snooze them until you need them.

💥 Breaking

- After a restart only sessions with an eager resume command come back by themselves, and the rest stay asleep until opened, which now runs their command straight away — the resume panel is gone, so drop a command without running it with `xctl hook rm --on-resume --key <name>`.
- The Projects page and its `x` key are gone — `n` now asks where to start a session instead of starting one straight away in the current folder (press `n` then `Enter` for the current folder), and `e` edits the highlighted session's project.
- Tags are now groups and a project can be in only one, so a project with several tags keeps its first, and the others become groups without it (noted in Portal's log).
- The list's flat, by-project and by-tag views are gone and `s` now switches between state, group and most recent — to see one project's sessions, find it by name with `/`.
- Finding with `/` is no longer fuzzy — type a run of characters exactly as it appears (case aside) in a session's label, name, folder, project or group.
- The preview now opens beside the list, or over the whole screen in terminals under 100 columns — `Space` opens and closes it, `Shift+↑/↓` scrolls it instead of `j`/`k` (`k` asks to kill), and `Esc` quits when it's beside the list.
- `Alt+Z` now snoozes the session you're in instead of reaching the program there — bind `snooze` to another key if you need `Alt+Z`.
- `xctl list` now includes sleeping sessions after running ones and its long form has new columns, so check any script that reads it.
- `projects.json` is rewritten in a format version 1.1.5 can't read — copy it first if you may go back.
- Builds that aren't releases now refuse to run against your real Portal data — use a release, or run a source checkout with `scripts/scratch-portal`.

✨ Added

- The list marks each session as asking, finished, working, idle, shell or asleep, with how long it has been so, puts those waiting on you first and keeps itself up to date while open.
- Snooze sessions with `z` in the list or `xctl snooze` — what's running ends, while the session keeps its place, scrollback and resume command until you open it, and the list asks you to confirm if its agent is working or Portal can't tell.
- After a restart, logout or crash, the list tells you when your sessions stopped, which were running beforehand and what they were doing.
- Link folders to groups, make, edit and delete groups, and hide one or show it alone, from `g` in the list or with `xctl group`.
- `xctl start` gets sessions running in the background, optionally with a command and label, without moving your terminal.
- `xctl hook set --from-hook` lets a coding agent's start hook keep the session's resume command on its current conversation.
- `portal setup` and `portal agent` print guides a coding agent can follow to set Portal up and run it for you.
- Type a folder path when choosing where to work, with matching folders offered as you go.
- Fold parts of the list with `→`.
- The header shows how many sessions are running and how many are asleep.

🔧 Changed

- Globs and searches such as `x 'api-*'` and `x /api` now include sleeping sessions and bring them back.
- Press `Enter` while still typing a filter to open the highlighted match.
- Sessions started in a git worktree now belong to the repository's project instead of becoming a project of their own.
- Quitting while something is still being saved or started now waits for it and reports any failure.
- `xctl doctor` now reports asleep sessions, the states running sessions report and the number of stored resume commands.

🐛 Fixed

- A session now comes back in the directory you were last working in, even if you moved there after last opening it.
- A session whose folder is on a disconnected disk stays asleep instead of starting somewhere else.
- Projects on a disconnected disk are no longer removed as stale.
- Picker keys now work with Caps Lock or Num Lock on.
- Changes to your projects made at the same moment no longer overwrite each other.
- The zsh shell integration no longer fails when loaded without `compinit`.
- Printing a shell completion script no longer starts Portal up or restores sessions first.
- `xctl list` with a stray argument, or an unknown subcommand such as a mistyped `xctl alias` one, now reports an error instead of succeeding.
- An alias path beginning with `~` now opens correctly.
- Replacing the save daemon no longer fails just because its old session is still shutting down.
- The quit hint on the startup error screen is now readable on every built-in theme.
- Names and text containing keycap emoji such as 1️⃣ are now cut and wrapped correctly.

🔒 Security

- Portal's logs no longer record the arguments of commands you pass after `--`.
- A program in a session can no longer slip terminal control characters into the folder Portal shows for it.

## [1.1.5] - 2026-12-23

🔧 Changed

- The picker uses no CPU while idle and draws changes sooner.
- Start-up warnings stay in the picker until you press Esc, instead of clearing on their own.
- Logs are easier to read — frequently run commands such as `current` and `hook list` log their start and exit only on failure, failed commands record their error, and removed hooks record their command.
- Mistyped commands, flags and arguments now exit with code 2 as usage errors, before anything runs.

🗑️ Removed

- The `scripts/install.sh` installer is gone — install with `brew install leeovery/tools/portal`.

🐛 Fixed

- Sessions are no longer lost when a shutdown stalls or signals the background saver twice — it now waits two minutes before forgetting a missing session and keeps what it has saved.
- After a crash takes many sessions down at once, the next start restores them without needing a reboot.
- An unreadable `sessions.json` no longer risks your saved sessions — Portal warns you and tries the restore again on the next command.
- Saved scrollback that loses its session record is now kept for 30 days rather than deleted right away, unless you closed the session or a newer save replaced it.
- A `projects.json` or aliases file that Portal can't read is no longer overwritten, and `doctor` and the picker tell you what's wrong with your projects.
- Renamed projects keep their name when you start a new session in them.
- Attaching to a session that has just ended no longer creates an empty one in its place.
- A terminal that stalls while detaching no longer delays later attaches.
- The picker's cursor stays with its session through refreshes, kills and filtering, and late-loading data no longer moves you once you've started using it.
- Failed project, alias and tag edits now say why, and a failed tag or alias change no longer loses the old value.
- Dead sessions are no longer listed as running.
- Opening several sessions at once now tells a session that isn't answering apart from one that's gone, and opens nothing in either case.
- Session names and alias keys containing pattern characters such as `*` or `[` now match exactly before being treated as patterns.
- A session restored on demand is no longer left unsaved because it was once waiting at its resume panel.
- Previews no longer crash on unusually long text styling.
- Prompts, warnings, empty screens and `doctor` are more accurate, including the right log path, the zmx version you need, and what deleting a project keeps.

## [1.1.4] - 2026-12-23

Previewing a session that's waiting to resume now shows what was saved from it, never the resume panel.

✨ Added
- Waiting sessions preview the last screen of their full-screen program — failing that, their saved scrollback or a note that nothing was saved, but never the resume panel.

🐛 Fixed
- A blank screen no longer overwrites a session's saved scrollback.

## [1.1.3] - 2026-11-28

Leaving Portal through `x` now leaves your shell in the directory of the last session you left.

✨ Added

- Leaving Portal through `x` changes your shell to the directory the last session's work was running in — your home directory if that is gone, and no change if you attached nothing; run `portal init` again in a new shell to pick it up.
- Each attach now tells the session which directory its work runs in, so every attached client, and later restores, start from where the work actually ran, such as a Claude worktree.

🔧 Changed

- `portal init --cmd portal` is now refused, since a function of that name would hide the portal binary.

## [1.1.2] - 2026-11-22

🔧 Changed

- Opening a session the picker listed as not answering now re-checks it first — a session that answers again opens instead of being refused on a stale listing.
- A session's row in the picker updates once the taken screen's re-read finds it answering — rows caught not answering right after a take no longer stay marked that way.

🐛 Fixed

- Sessions caught not answering right after a take can now be opened and no longer stay marked as not answering.

## [1.1.1] - 2026-11-09

✨ Added
- The "taken" screen now rechecks its session every couple of seconds and says "Session ended" once the session is killed or its shell exits — Enter or Esc goes to the picker, `q` quits to the shell.

🔧 Changed
- The taken screen keeps its session's label current while it is open or being watched.
- Pressing Esc on the taken screen now re-reads the session list before going to the picker, so a session ended elsewhere no longer lingers.

## [1.1.0] - 2026-11-08

Portal no longer migrates from the tmux version, so its saved state is now unsupported.

💥 Breaking
- `portal migrate` is removed, and the tmux version's saved sessions and resume hooks can no longer be moved across — Portal now stops with a pointer to "Coming from the tmux version" in the README.
- `xctl hook rm --pane-key` is renamed `--key` — update scripts that use the old flag.

✨ Added
- The keypad's Enter now works like Return in the picker and on the resume panel.
- A glob given to `x` now attaches the live sessions it matches, each in its own window when there are several.

🔧 Changed
- Portal now refuses a zmx older than 1.0.0 up front, and `xctl doctor`'s zmx line shows the zmx's path or why Portal can't use it.
- The resume panel now asks whether a terminal is attached the same way opening a session does, so a reader such as a preview no longer counts as one.
- Setting a light or dark theme slot over a pinned theme now applies at once, without the `y/n` confirmation.
- The loading bar's empty track uses a distinct glyph under `NO_COLOR`, so it can be told from the fill.
- The README is reorganised and the user guide is split into pages under `docs/`.

🗑️ Removed
- The tmux-version compatibility hold on hooks, and the `xctl doctor` and hook-sweep checks tied to a migration cut short, are gone.

🐛 Fixed
- A failed window burst that opened nothing no longer logs a batch summary.

## [1.0.2] - 2026-11-08

One terminal at a time: opening a session now takes it from any other terminal showing it, so it is drawn for yours from the first frame.

✨ Added
- Opening a session takes it from other terminals showing it — nothing is killed or typed into the session, and Portal's own `_` sessions are never taken.
- "Open on another device" screen when your session is taken elsewhere — Enter takes it back, Space watches it, Esc goes to the picker.
- Scrollback preview stays live while open — it re-reads the session about once a second and holds the place you scrolled to.

🔧 Changed
- A session that doesn't answer in the preview, or whose history can't be read, no longer blanks what you were already viewing — the preview keeps reading until the session responds.

🐛 Fixed
- Scrolling the mouse wheel after a momentum swipe no longer lands on a modal, preview or filter that opened meanwhile.
- Keys typed while a resume panel is first drawn are no longer misread as answers to it.
- Late terminal background-colour replies no longer leak into resumed sessions as stray keystrokes.
- Resume panels are no longer drawn with a background-colour query on sessions no terminal is showing.

## [1.0.1] - 2026-11-07

💥 Breaking
- On the kill-from-inside prompt, `Esc` now keeps the session and attaches it again and `d` keeps it and stays in the picker — `Enter` no longer attaches, so use `Esc` instead.

✨ Added
- Previewing a session waiting on its resume panel now shows the transcript it was restored from — instead of the panel alone.

## [1.0.0] - 2026-11-07

Portal now runs on zmx instead of tmux, so sessions persist and restore without a tmux server.

💥 Breaking
- Portal now requires zmx 1.0.1 or later instead of tmux — install zmx (Homebrew does it for you) and run `portal migrate` once before anything else.
- Linux is no longer supported — release builds and the installer are macOS only.
- Resume hooks are keyed by session name rather than tmux pane token — `portal migrate` moves your existing hooks and removes old pane-keyed entries.
- Renaming a session now sets a display label and leaves the session name alone — `hook`, `kill` and `x <name>` keep addressing it by its original name, and an empty label or the original name resets it.
- `xctl list --long` now shows name, label, attached state and directory instead of window count.
- Session preview no longer shows tmux windows and panes — `←`/`→` and `Tab` no longer cycle them, and `↑`/`↓` step between sessions.

✨ Added
- `portal migrate` moves the tmux version's saved sessions and resume hooks to this version, backs up `hooks.json`, and prints a report of every session, renamed name and hook moved or removed.
- Keys inside a session — `Alt+D` detaches to the picker, `Alt+Shift+D` to the shell, `Alt+Q` asks to kill the session — rebindable through `keys` in `prefs.json`.
- `x <name>` brings back a saved session that isn't running, with its scrollback and resume hook, then attaches it.
- Session labels, set with `portal rename` and printed with `portal current`, appear in rows, titles, previews and search.
- Scrollback preview reads the session's live screen and up to 10,000 lines of history without attaching.
- `xctl doctor` checks zmx, session responsiveness, the saver and its daemon, the zmx directory, kept sessions, pending resumes and key config.
- Sessions that don't respond show a "not answering" badge and refuse to open, with a message explaining why.
- Opening a session from the picker uses a Portal-run attach that detects the terminal, so multi-window opens work from inside a session.
- The kill prompt can be opened for a session from inside it, with Enter to attach instead.
- Help and other modals scroll with `↑`/`↓` and show "↑ more / ↓ more" hints when they don't fit the terminal.
- The loading page shows a waiting note while another Portal finishes starting.
- Hooks and state are guarded against a mismatched `ZMX_DIR` or state directory, with clear errors telling you how to proceed.
- Relative paths in Portal's config environment variables (e.g. `XDG_CONFIG_HOME`) are resolved to absolute, so child processes see the same files.

🔧 Changed
- Preview loads in the background with a one-second limit, so a stuck session no longer freezes the picker.
- The save daemon polls every 5 seconds and saves scrollback at most once a minute.
- Stale hooks are removed by session name, with safeguards that hold the sweep back when many would be removed at once.
- `portal uninstall` stops the save daemon with SIGTERM, then SIGKILL if needed, and leaves your files alone.
- New session names are made zmx-compatible, and names zmx refuses get a compatible name on migration, with the reason in the report.
- Spawned windows carry Portal's path, state and logging environment.
- Pending-resume dots and the discard prompt now refer to sessions rather than panes.
- Failed row actions (kill, label) now flash the error and refresh the list instead of dropping you out of the picker.
- Long resume commands wrap only at spaces, so flags like `--model` are no longer split at a hyphen.
- Multi-select on an undetected terminal now says the terminal couldn't be identified.

🗑️ Removed
- tmux integration: tmux hooks, the `state notify`, `commit-now` and `signal-hydrate` commands, and tmux-resurrect style restoration.

🐛 Fixed
- Concurrent Portal starts no longer restore a session twice — a lock makes later ones wait for the first.
- Restore retries sessions that fail for a transient reason instead of giving up.
- Session list pagination no longer pushes the footer off screen after a resize, filter or item change.
- A failed session listing after the first one keeps the existing rows instead of closing the picker.
- A mint failing with an unsupported backend protocol now shows a clear error, and other mint failures flash a message instead of failing silently.
- Long current-session names in the title no longer push the filter hint off the row.

## [0.12.6] - 2026-11-03

🐛 Fixed

- The first swipe or scroll in terminals that read mouse state only when the screen changes (such as Rootshell on iOS) is no longer dropped — mouse input is now enabled as the app enters the alternate screen.

## [0.12.5] - 2026-11-02

✨ Added
- Press `Esc` on the resume panel to go back to the session picker — the pane keeps waiting and the panel is there next time you open the session, with a new `esc back` hint on the panel.

🔧 Changed
- Resume panels repaint when you attach to or switch to a session — a panel drawn days earlier at restore now shows the current theme, including the light or dark half of a pair.

## [0.12.4] - 2026-11-01

💥 Breaking
- In the session preview, ↑/↓ no longer scroll the content — use j/k to scroll line by line (^↑/↓ still pages).

✨ Added
- Step between sessions inside the preview with ↑/↓ — the list cursor follows, wraps around, and skips sessions that can no longer be previewed.

## [0.12.3] - 2026-11-01

✨ Added
- Mouse and touch support in the picker — wheel, trackpad or swipe moves the highlight through sessions, projects and themes and scrolls the preview, and tapping a row opens it (marks it in multi-select).
- Three new built-in themes: Nord Wave, GitLab Dark Grey and Horizon — pick them with `t` or pin one in `prefs.json`.

🐛 Fixed
- Config files that are symlinks (such as into a dotfiles repository) are no longer replaced by regular files when Portal writes to them — the link now survives and the target file is updated.

## [0.12.2] - 2026-10-08

🔧 Changed
- Killing a session is now final — its saved state, scrollback and resume hooks are removed and it does not return after a reboot, while detach, `tmux kill-server` and shutdown/reboot leave sessions restorable.
- Saves now commit only when tmux's own server confirms it is still answering — a save in flight as tmux shuts down writes nothing and leaves the previous save intact.
- An empty scrollback capture no longer overwrites a non-empty saved transcript unless tmux confirms it is still answering.
- Waiting resume panes now survive a shutdown SIGTERM and are saved still waiting, instead of being recovered while tmux is going down.
- Resume hook commands now run in a shell that survives SIGTERM, so the pane outlasts a shutdown until tmux itself exits.
- Restored panes saved without a token now get one minted and tied to their saved record, so their scrollback and hooks are found wherever restore places them.
- `portal.log` now records each session removed from saved state (`session dropped session=<name>`) and logs a cycle that stood down as `backed off: tmux stopped answering`.
- Scrollback transcripts are now re-filed by hard link only, so an interrupted save never leaves `sessions.json` naming a missing file.
- README reorganized with a "Why Portal?" intro, Quick Start, How It Works overview and a dedicated Resume panel section; theming docs now cover the resume panel's theme resolution.

🐛 Fixed
- Killing all sessions, or a shutdown racing a save, no longer wipes saved restore state.
- A failed `list-sessions` read during a save is no longer mistaken for "no sessions", which could commit an empty index and delete saved transcripts.
- A scrollback file shared by two panes' records is no longer overwritten by the wrong pane's capture.

## [0.12.1] - 2026-10-01

✨ Added
- Lazy resume panel — a restored pane with a resume hook now comes back showing a "Resume session" panel with the command; press Enter to run it or `d` to discard it.
- Resume mode setting — choose `eager` (run the command as the pane is restored) or `lazy` (wait on the panel) install-wide with `resume_mode` in `prefs.json`, with lazy as the default.
- Per-hook resume mode — pin a hook with `portal hook set --resume-mode eager|lazy`.
- `portal hook list` gains a fifth column showing each registration's resume mode.
- Pending-resume indicator — sessions with a pane waiting on the panel show an extra `●` in the picker, explained in the `?` help legend.
- `portal doctor` reports the number of panes waiting to resume and the install's resume mode.
- Preview and capture tooling — resume panel screens and the pending-resume picker states are available in the capture tool.

🔧 Changed
- `hooks.json` entries can now be either a plain command string or an object holding the command plus its resume mode — both forms stay valid.
- Saving state is serialised under a commit lock, so concurrent saves can no longer overwrite each other or delete a pane's transcript.
- Scrollback of panes waiting on the panel is protected from being overwritten and stays visible in the preview.
- A save request made during a save is no longer lost, and a failed save retries on the next tick.
- Theme guidance notes that the pending dot must be tuned against the selection background as well as the canvas.

🐛 Fixed
- Lock failures on `hooks.json` are now reported distinctly from contention.
- Long messages and commands wrap correctly instead of overflowing frames.

## [0.12.0] - 2026-09-16

✨ Added
- Session search — `x /term` attaches directly when exactly one live session matches, or opens the picker pre-filtered when several or none do; `x /` opens the picker with an empty, ready-to-type filter.
- Tab completion for the session-opening function (`x <TAB>`) now offers live session names, and completes `/term` searches too, once you've re-sourced `portal init` output.
- The search-opened picker shows each session's directory beside its name so you can tell apart sessions with similar names.

🔧 Changed
- A single-segment absolute path typed without a trailing slash (`x /tmp`) is now read as a search term rather than a directory to mint — use `x -p /tmp` to mint there.
- Bootstrap warnings are now delivered at teardown rather than only after the loading page dismisses, so they're no longer lost on routes that skip the loading page (e.g. a direct session-search attach).
- A pick made in the picker while startup is still finishing in the background is now queued and run once startup completes, instead of being silently dropped.

🐛 Fixed
- `portal doctor --fix` no longer under-reports stale-hook pruning when the hooks store can't be opened, and `doctor` no longer reports "not evaluable" when there are simply no hooks to check.
- A `hooks.json` file that fails to parse is now treated as empty for reads (so a resume hook isn't silently lost) while a mutation now refuses to write over it (preventing accidental loss of every other entry).
- Fixed a case where `hook list` could show the wrong location for a token shared by a window linked across sessions.
- Session-to-directory grouping guesses (for legacy sessions with no recorded directory) are now kept separate from the session's actual recorded directory, preventing a guess from ever being mistaken for real data.

## [0.11.1] - 2026-09-09

✨ Added
- `hook list` now shows a fourth column with each hook's live pane location, blank when no pane currently carries that hook's key.
- Three unaddressable session-name patterns are now refused by rename (a leading `$`, a leading `-`, or any `:`), with a clear on-screen explanation instead of a silent tmux failure.

🔧 Changed
- Resume hooks are now keyed by a stable per-pane token stamped directly on the pane, instead of the old session-based key — hooks survive session renames and pane rearrangement more reliably.
- `hook rm` now exits non-zero whenever it removes nothing, so scripts can tell a real removal from a no-op.
- `hooks.json` is now protected by a lock file, preventing concurrent writers from corrupting it.
- Stale hook cleanup is more conservative: entries in the old key format are never guessed at and are kept forever unless removed by hand, and a cleanup pass that can't safely judge staleness (e.g. during a restore, or on a read failure) now stands down instead of risking mass deletion.
- `portal doctor --fix` reports more specific reasons when it skips pruning stale hooks (e.g. restore in progress, lock timeout, unreadable store).
- Restored panes now re-exec the same Portal binary that performed the restore, rather than whatever `portal` happens to be on `PATH`, avoiding mismatched-binary restore failures.
- The Homebrew tap update now runs as a separate CI job from the main release, so a failure there no longer marks an otherwise-successful release as failed.
- `golangci-lint run` now also covers integration-tagged test files in a single invocation.

🐛 Fixed
- Sessions with no project-name fragment (e.g. a leading `$` or `-`) no longer mint invalid tmux session names.
- `portal uninstall` no longer misclassifies certain tmux errors when the saver session is already gone.
- Fixed a filter-footer layout issue where the keymap hints could disappear entirely at certain terminal widths instead of truncating gracefully.
- Fixed the theme side-panel's header alignment drifting out of sync with the page behind it when a notice band appeared or cleared while the panel was open.

## [0.11.0] - 2026-08-12

✨ Added
- Themes. Every colour Portal draws now resolves through 19 named roles, so one palette restyles every screen. Three ship: `tokyo-night` (dark), `tokyo-night-day` (light), and `nord` (dark).
- Theme picker — press `t` on the Sessions or Projects page. Moving the cursor previews a theme live; `⏎` pins it whatever the terminal looks like, `d` and `l` assign it to the dark or light slot, `Esc` closes.
- Drop-in themes. A `.theme` file in `~/.config/portal/themes/` (or `PORTAL_THEMES_DIR`) is read by the same parser as the built-ins — same keys, same rules, no privileges withheld. The directory is re-read every time the picker opens, so the edit-and-look loop needs no restart.
- `portal theme export <slug>` prints a theme's file to stdout, comments and all — the way to start your own from a built-in. It resolves your own themes too, so it doubles as "what did Portal actually read?".
- The theme setting in `prefs.json` is hand-editable: `"theme"` pins one theme, or the `"theme_light"` / `"theme_dark"` pair lets detection choose between them.
- `portal doctor` reports a themes directory that exists but can't be read, and the theme picker pins a `⚠ dir unreadable` row above the list. An absent directory stays silent — having no drop-ins isn't a problem to report.
- `docs/theming.md` documents the 19 roles, the file format, the naming rules, and how the light/dark pair is set.

🔧 Changed
- The `appearance` preference is replaced by the theme setting, and translates itself once on first launch: `"dark"` becomes a pinned `tokyo-night`, `"light"` becomes `tokyo-night-day`, and `"auto"` becomes the shipped light/dark pair — the same behaviour you had either way. Your `appearance` value is left in the file untouched.
- Light and dark are still decided by asking the terminal its background colour over OSC 11 at launch, but the answer now picks between two *themes* rather than switching a canvas mode. A terminal that doesn't answer still resolves to dark, and a pinned theme skips detection entirely.
- `NO_COLOR` is unchanged — a colourless render on your terminal's native colours. With no colour to theme, `t` is unavailable there.

## [0.10.5] - 2026-07-27

🔧 Changed
- The filter input's Modern Vivid styling (orange prompt, cursor, live query text) now applies to the Projects list too, not just Sessions — both pages render identically when filtering.

## [0.10.4] - 2026-07-24

✨ Added
- Custom-terminal setup guide moved to a dedicated page (`docs/custom-terminals.md`) covering recipe formats, identity keys, matching precedence, and troubleshooting.
- The "see docs" link in the unsupported-terminal banner is now a clickable hyperlink to the custom-terminal setup guide.

## [0.10.3] - 2026-07-23

🐛 Fixed

- Fixed multi-window spawn opening new terminal windows on the wrong machine when a remote client shared a tmux session with a local one — Portal now identifies the client that actually triggered the burst and drives from that machine, not just any local client attached to the session.

## [0.10.2] - 2026-07-22

✨ Added
- New `sessions-unsupported-null` capture fixture — pins the "remote client with no local terminal" screen state for visual regression checks.

🔧 Changed
- Unsupported-terminal messaging now speaks plainly — "can't open new windows over a remote connection" / "can't open new windows in `<name>` · `<bundleID>`" — instead of the old "no host-local terminal" / "unsupported terminal" phrasing.
- The unsupported-terminal banner now shows only for a named terminal (e.g. Terminal.app); a remote/mosh connection with no local terminal keeps the normal `Sessions ··· N` header instead of a banner with nothing actionable in it.
- Pressing `m` for multi-select on an unsupported terminal now shows a clear "isn't available" message and refuses to enter the mode, instead of letting you mark sessions for a burst that can never open — the `m` entry also drops out of the `?` help in that state.

## [0.10.1] - 2026-07-21

🐛 Fixed

- Ghostty windows spawned from a multi-window open no longer dead-end on "Process exited. Press any key to close the terminal." — they now drop into your interactive login shell when the session command finishes.

## [0.10.0] - 2026-07-20

✨ Added
- `x work api db` opens several targets at once, each in its own host-terminal window, in one command.
- Domain-pinning flags on `x`/`portal open`: `-s/--session`, `-p/--path`, `-a/--alias`, `-z/--zoxide` force resolution into one specific domain, and `-f/--filter` skips resolution to open the picker pre-filtered.
- `portal doctor` gives a scriptable health report (daemon, saver, hooks, state dir, sessions.json, stale entries, host terminal); `portal doctor --fix` applies the low-stakes repairs and re-checks.
- Tab completion for session names (on `open`/`kill`) and alias keys (on `open --alias`).
- Exact session names and glob patterns (e.g. `x 'api-*'`) now attach directly through `x`/`portal open` instead of always minting a new session.

🔧 Changed
- `x`/`portal open` now hard-fails with a clear message when a target resolves to nothing, instead of silently falling back to the picker.
- `xctl hooks` is renamed to `xctl hook` (singular); `hooks` is kept as a permanent, silent alias so existing scripts keep working.
- `portal uninstall` replaces `portal state cleanup`: it only stops the save daemon and removes global tmux hooks, and never touches any files — saved sessions and config always survive.
- Stale project entries are now pruned automatically in the background by the save daemon, in addition to the manual `doctor --fix` sweep.
- The `portal state` command tree is now hidden from `--help` and shell completion (it's internal plumbing, still fully usable).

🗑️ Removed
- `portal attach` is retired — the picker's spawned burst windows and manual attaches now go through `portal open --session <name>`.
- `portal spawn` is retired — multi-window opening is now built into `x`/`portal open` (multi-target) and the picker's multi-select.
- `portal clean` is retired — stale-project/hook pruning and log sweeping now live under `portal doctor --fix`.
- `portal state status` is retired — replaced by `portal doctor`.
- `portal state cleanup --purge` is retired along with the rest of `state cleanup`; `portal uninstall` no longer offers a data-wiping option.

## [0.9.2] - 2026-07-17

🐛 Fixed

- Spawning a session in Ghostty no longer opens zero windows — the AppleScript now uses the terminal's actual scripting API.
- Session names or paths containing spaces are no longer shredded into separate words when spawning a new terminal window.
- The "failed to open" message after a spawn failure now says "nothing opened" when no windows opened at all, instead of incorrectly claiming others were left open.
- Failed spawn windows are now logged as warnings instead of being silently buried at debug level.

## [0.9.1] - 2026-07-15

✨ Added
- Multi-window spawn — mark several sessions with `m` in the picker and press `Enter` to open each in its own host-terminal window, rebuilding a full window layout in one action.
- `xctl spawn` command — the CLI form of multi-select, with a `--detect` flag to print the host terminal Portal detects (useful for writing `terminals.json` recipes).
- `terminals.json` config — teach Portal how to spawn windows on terminals other than Ghostty via a user-authored recipe file.

🔧 Changed
- Entering multi-select mode with `m` now marks the currently-highlighted session immediately, so opening just that one session takes a single press instead of two.

## [0.9.0] - 2026-07-14

✨ Added
- `portal spawn` opens multiple restored sessions in separate host-terminal windows on supported terminals, with `--detect` to check what's supported.
- Multi-select mode on the sessions list (`m` to mark rows, `Enter` to open) lets you launch several sessions at once, spawning extras in new host windows and attaching the last one in place.
- Ghostty is natively supported for host-window spawning, with a `terminals.json` escape hatch to configure custom recipes for other terminals.
- A proactive banner warns when the host terminal doesn't support spawning extra windows, before you try to use it.

🔧 Changed
- `portal attach` gained an internal `--spawn-ack` flag used by spawned windows to confirm they came up.

🐛 Fixed
- A spawn burst that partially fails now leaves already-opened windows alone and keeps the failed sessions marked so you can retry, instead of losing track of them.
- Canceling a spawn in progress (Ctrl-C/Esc) now reliably returns you to the picker instead of occasionally locking up input.

## [0.8.5] - 2026-07-12

🐛 Fixed
- Fixed a rare startup deadlock where the daemon could hang the first time the log rolled over to a new day.

## [0.8.4] - 2026-07-05

🔧 Changed
- Once a server has fully bootstrapped, later commands (open, attach, etc.) now take a fast path that just checks the background saver is alive instead of re-running full startup — noticeably quicker warm-command startup.
- Stale resume-hook entries are now pruned by the background daemon every ~10 seconds instead of during every command's startup sequence.

## [0.8.3] - 2026-07-01

✨ Added
- Renaming a session — from the picker's `r` modal or an external `tmux rename-session` — no longer orphans its resume hooks, so hooks keep firing on reboot recovery.

🐛 Fixed
- Sessions freshly created during restore no longer lose their stable identity after a single capture cycle, which previously risked misfiring or dropping resume hooks.

## [0.8.2] - 2026-06-26

🐛 Fixed

- Cold-boot restore now lands on the Projects page correctly — the session list was being evaluated against a stale pre-restore snapshot, causing the picker to open on Projects even when restored sessions existed.

## [0.8.1] - 2026-06-25

🔧 Changed

- Go module updated to Go 1.26, enabling use of modern standard library idioms throughout the codebase.
- Multiple string-splitting hot paths migrated to `strings.SplitSeq` and `strings.FieldsSeq` — avoids allocating intermediate string slices when iterating lines.
- Slice containment checks, map copies, and backward iteration replaced with `slices.Contains`, `maps.Copy`, and `slices.Backward` from the standard library.
- Clamped width and count calculations replaced with `min`/`max` builtins, removing repetitive if-guards across rendering code.

✨ Added

- `golangci-lint` configuration added (`.golangci.yml`), enabling the `modernize` linter alongside the standard set — run locally or from the release step to catch idiom drift.
- README hero image updated to show the animated cold-boot sequence, and a new feature-tour animation added to the Screenshots section.

## [0.8.0] - 2026-06-25

✨ Added

- Automatic light and dark canvas. Portal detects the terminal background via OSC 11 on first paint and matches it. A new `appearance` preference (`auto`, `light`, `dark`) in `prefs.json` overrides detection, and `NO_COLOR` disables colour entirely.
- An honest loading screen on cold start. When the tmux server is not already running, bootstrap now runs concurrently with the UI behind a real loading view (block `PORTAL` wordmark, progress bar, and a live step list) instead of a blank pause.

🔧 Changed

- The session and project picker has been fully reskinned to the new Modern Vivid theme: a Tokyo Night inspired palette over an owned, mode matched canvas (dark `#0b0c14`, light `#e1e2e7`) that fills the terminal gutter.
- Keymap revision: navigation is now arrow keys only (vim and page-jump aliases removed), `x` toggles between Sessions and Projects in both directions, `s` cycles session grouping (Flat, By Project, By Tag), `k` kills a session, `d` deletes a project, and `?` opens a per-page help modal.
- The terminal background is now restored when Portal exits, with a guard that prevents terminals which echo the canvas colour back (such as Ghostty) from being left tinted.
- The README has been restructured with screenshots of the new interface.
## [0.7.7] - 2026-06-17

🔧 Changed

- Bumped CI release workflow to use latest major versions of `actions/checkout`, `actions/setup-go`, and `goreleaser/goreleaser-action`.

## [0.7.6] - 2026-06-17

🔧 Changed

- The `release` script now delegates to the `mint` CLI — install `mint` via `brew install leeovery/tools/mint` to continue using it.
- GoReleaser is set to `keep-existing` release mode so manually authored release notes and bodies are preserved when binaries are uploaded.

🗑️ Removed

- Deleted the in-repo bug report for resume hooks lost on server restart — no longer needed as a tracking file.

## [0.7.5] - 2026-06-10

🗑️ Removed

- The file browser view has been removed from the TUI — the picker now has three views (session list, project picker, scrollback preview) instead of four.

## [0.7.4] - 2026-06-09

🐛 Fixed

- `KillSession` and `RenameSession` now use tmux's exact-match target syntax (`=name`) — prevents prefix collisions from silently operating on the wrong session when a session name is a prefix of another live session's name.

## [0.7.3] - 2026-06-09

🐛 Fixed

- `portal state status` recent-warnings display was broken — the log parser used a legacy pipe-delimited format that no longer matched the actual log output, so warnings were silently missed and the last-warning line showed raw log text instead of a clean summary.
- The "Recent warnings" last-entry display now shows `<LEVEL> <component>: <message>` instead of the full raw log line with timestamp and internal attributes.

## [0.7.2] - 2026-06-08

🔧 Changed

- Tags are now case-sensitive and stored exactly as typed — "Work" and "work" are distinct tags rather than being folded to lowercase.
- Grouped session rows are visually indented under their group headings, making the hierarchy clearer in By Project and By Tag views.

## [0.7.1] - 2026-06-08

🐛 Fixed

- Group headings in the sessions list are now real list rows, eliminating the bug where the title bar and cursor scrolled off the top of the terminal when many grouped sessions were displayed.
- Switching between Flat / By Project / By Tag views now resets to the first page and lands the cursor on the first session row rather than leaving it on a stale offset or a non-selectable header.
- Cursor navigation (up, down, g, G) no longer stops on group header rows — the selection always lands on a session.

🔧 Changed

- Tags added or removed in the project edit modal are now written to disk immediately on each keystroke (`Enter` to add, `x` to remove), so closing the modal with `Esc` never silently discards a tag change.
- New sessions opened with `portal open <path>` are now stamped with their origin directory at creation time, so the session stays correctly grouped even after the pane `cd`s elsewhere.
- The lazy directory fallback for ungrouped legacy sessions now caches the derived path in memory rather than writing it back to tmux, preventing permanent mis-grouping when a pane's working directory has drifted.

## [0.7.0] - 2026-06-08

✨ Added

- Session list groups — press `s` on the sessions page to cycle between Flat, By Project, and By Tag views; the last-used mode is remembered across launches in `prefs.json`.
- Directory tags — open the projects editor, focus the new Tags field with `Tab`, and type a tag then `Enter` to add it; `x` removes a highlighted tag. Every session opened in that directory inherits its tags.
- `prefs.json` config file — stores UI preferences (currently the session-list grouping mode); supports `PORTAL_PREFS_FILE` override and migrates from the legacy macOS path like other config files.
- `Session.Dir` field — `ListSessions` now reads `#{@portal-dir}` so each session carries its stamped directory, enabling O(1) project lookups without pane reads in grouped modes.
- `ActivePaneCurrentPath` tmux method — reads a session's active pane cwd via `display-message` for the lazy directory-resolution fallback used in grouped renders.

🔧 Changed

- New sessions are stamped with `@portal-dir` (the resolved git root) at creation time, so grouped renders take a fast map-lookup path rather than reading active pane cwd on every render.
- The projects-to-sessions transition (`s`/`x` on the projects page) now dispatches a session-list refresh so tag edits are reflected immediately on return.
- The edit-project modal Tab cycle now visits three fields — Name → Aliases → Tags → Name — instead of two.
- `ListSessions` format string extended to a four-field pipe-delimited format; the directory field is last so embedded pipes in paths are preserved via an unbounded `SplitN` slot.

🐛 Fixed

- Sessions opened with the `QuickStart` (exec-handoff) path were missing `@portal-dir` stamps, causing them to always land in the Unknown bucket in grouped modes — they now self-correct on the first grouped render via the lazy stamp-on-render fallback.
- In a persisted grouped mode, sessions arriving before projects were loaded always fell into the Unknown/Untagged catch-all; `ProjectsLoadedMsg` now triggers a re-group so sessions are placed under the correct heading once project data arrives.
- The `WithInsideTmux` construction path now routes through the mode-aware rebuild chokepoint, so an already-populated grouped list is grouped correctly and the current-session decoration composes with the mode title rather than overwriting it.

## [0.6.5] - 2026-06-04

🐛 Fixed

- Integration tests that spawned subprocesses (e.g. `portal list`) could silently wipe a developer's real `~/.config/portal/hooks.json` and `projects.json` — the symptom fixture now isolates all per-file config env vars alongside the state directory.

## [0.6.4] - 2026-06-04

🐛 Fixed

- Test isolation for `portal state` subcommands — each subtest now uses its own temp state dir, preventing `cleanup` and `cleanup --purge` cases from mutating the developer's real config directory.

## [0.6.3] - 2026-06-04

🔧 Changed

- The kill-barrier timeout ceiling is now a single exported constant (`KillBarrierTimeoutCeiling`) shared between production code and integration tests — eliminating the risk of the two silently drifting apart if the value changes.
- Integration tests that run on hardware where tmux `capture-pane` is too fast to exercise the cancellation path now skip cleanly instead of logging a non-fatal warning and continuing.

## [0.6.2] - 2026-06-03

🔧 Changed

- The `p` and `s` navigation hints in the TUI footer now show `p/x` and `s/x` to reflect that `x` is an additional keybinding for switching between the sessions and projects pages.

## [0.6.1] - 2026-06-03

🔧 Changed

- Hook registration now reads each tmux event individually via `show-hooks -g <event>` instead of a single global enumeration — fixing silent hook accumulation on `pane-focus-out` and `window-layout-changed`, which tmux 3.6b omits from the no-arg global read.
- Bootstrap step 2 converges each managed event to exactly one Portal entry per run, collapsing any pre-existing duplicate stack in place rather than appending blindly — installations with hundreds of stacked hooks self-heal on the next `portal open`.
- `portal hooks reset` (unregister) now also reads per-event, so it correctly removes Portal hooks from the previously-blind events and continues tearing down remaining events when a single event's read fails.
- The `session-closed` hook now evicts stale `portal state notify` entries using substring matching rather than exact-string matching, converging them to `commit-now` as an ordinary side effect of bootstrap.

🐛 Fixed

- Duplicate `portal state notify` hooks stacking unbounded on `pane-focus-out` and `window-layout-changed` across repeated bootstraps — each tmux event that fires a managed hook now spawns exactly one `portal state notify` process instead of N.
- `portal hooks reset` left converged `session-closed commit-now` entries installed because the teardown fingerprint set omitted `portal state commit-now`; the fingerprint set is now derived from the registration table so no registered category can be un-reapable.

## [0.5.13] - 2026-05-28

🐛 Fixed

- Added a negative-control integration test for the eager-signal hydrate step — a regression that silently wired the no-op signaler would now be caught before reaching users.

## [0.5.12] - 2026-05-27

🐛 Fixed

- Stale hook cleanup no longer wipes `hooks.json` when `list-panes -a` returns an empty result — a mass-deletion hazard guard now defers the cleanup rather than treating an empty live-pane set as authoritative.
- `ListAllPanes` now propagates errors from tmux instead of silently returning an empty slice, letting callers distinguish a genuine tmux failure from a server with no panes.

🔧 Changed

- Stale hook cleanup logic is unified into a single shared helper (`runHookStaleCleanup`) consumed by both bootstrap step 11 and `portal clean`, so log format strings and failure-mode behaviour are identical at both call sites.
- `portal clean` hook cleanup now emits an auditable log breadcrumb to `portal.log` on every invocation, including a debug line when there are no hooks to clean.
- `bootstrap.NoopLogger` is now exported so adapter packages can reference it directly instead of declaring local no-op stand-ins.
- The canonical tmux structural-key format string (`#{session_name}:#{window_index}.#{pane_index}`) is now a single exported constant (`tmux.StructuralKeyFormat`) shared across all pane-enumeration and key-resolution call sites.

## [0.5.11] - 2026-05-26

🔧 Changed

- `portal hooks` commands (`list`, `set`, `rm`) no longer trigger the full tmux bootstrap orchestrator — they run as lightweight config-file operations, eliminating spurious ENOENT errors when hooks fire at session start.

## [0.5.10] - 2026-05-26

🐛 Fixed

- Session names containing whitespace, shell metacharacters (`$`, backtick, `;`), or other special bytes no longer break pane restore — the hydrate command arguments are now single-quoted so they survive word-splitting in the shell.
- Session name sanitization now replaces all non-alphanumeric, non-`._-` bytes (not just `/`, `\`, and NUL) with `_`, preventing shell-unsafe characters from leaking into pane keys, FIFO paths, and scrollback filenames.

## [0.5.9] - 2026-05-26

🔧 Changed

- `hooks rm --on-resume` accepts a `--pane-key <key>` flag to remove a hook for any pane by structural key — works outside tmux and allows pruning entries for panes that no longer exist.

## [0.5.7] - 2026-05-22

🔧 Changed

- The sessions and projects keymap footers are now rendered as a fixed three-column layout beneath each page — disabling the built-in bubbles/list help renderer in favour of a manually composed footer that stays visible and correctly sized at all terminal dimensions.

## [0.5.6] - 2026-05-22

✨ Added

- New `portal state commit-now` command writes `sessions.json` synchronously from live tmux state — invoked by the `session-closed` hook so killed sessions are removed before the next bootstrap can resurrect them.

🔧 Changed

- The `session-closed` tmux hook now fires `portal state commit-now` instead of `portal state notify` — closing the window where a killed session could be resurrected by the next portal bootstrap within the daemon's 1-second tick interval.
- `TouchSaveRequested` extracted as a shared function in `internal/state` — the dirty-flag touch sequence is now a single canonical implementation used by both `state notify` and the new `commit-now` failure/short-circuit paths.
- Silent-exit error detection replaced brittle empty-string comparison with `cmd.IsSilentExitError` — compile-time-linked across `cmd` and `main` so neither side can drift; `ErrStatusUnhealthy` now carries a descriptive message instead of an empty one.
- When `@portal-restoring` is set during a `session-closed` hook, `commit-now` skips the structural commit and touches `save.requested` so the daemon's first post-restoration tick commits promptly without waiting for the gap rule.

## [0.5.5] - 2026-05-21

🐛 Fixed

- Killing a session while a filter is active no longer clears the filtered list — the sessions view stays filtered with the killed entry removed.
- Pressing Space on the scrollback preview now dismisses it, matching the behaviour of Esc.

## [0.5.4] - 2026-05-20

✨ Added

- New `internal/portalbintest` package consolidates binary-build and PATH-staging helpers for integration tests, usable by daemon, saver, and restore tests without pulling in restore-specific scaffolding.
- `PollUntil` helper in `internal/tmuxtest` provides a reusable, deadline-bounded polling primitive for integration tests.
- `WriteVersionFile` now emits a DEBUG breadcrumb (`daemon.version write:`) to `portal.log` on every call, including the bootstrap-side defensive write, giving a single grep anchor for version-file lifecycle investigations.

🔧 Changed

- Bootstrap no longer kills the `_portal-saver` session when the daemon is alive but `daemon.version` is missing — it repairs the file defensively instead, eliminating unnecessary kill-respawn cycles on healthy systems.
- The daemon's `captureAndCommit` loop checks for context cancellation at three points (entry, post-enumeration, and between per-pane iterations) so a SIGHUP mid-tick exits within one pane's capture time rather than grinding through the rest of the loop.
- `EnsurePortalSaverVersion` consults daemon aliveness before the version-mismatch predicate — a dead daemon no longer triggers the kill barrier regardless of version state.

🐛 Fixed

- Daemon shutdown flush after SIGHUP now uses a non-cancellable context so the final state save completes rather than being aborted by the already-cancelled signal context.

## [0.5.3] - 2026-05-19

🔧 Changed

- `tmux attach-session` no longer passes `-A` — attaching to an existing session uses exact-match target resolution only, removing the implicit create-or-attach fallback.

🐛 Fixed

- Release note generation strips null bytes from the git diff before passing it to Claude, preventing silent truncation or prompt corruption on binary-adjacent diffs.

## [0.5.2] - 2026-05-18

✨ Added

- Press Enter in the scrollback preview to attach to the previewed session, with optional window and pane pre-selection via `]` / `[` / `Tab` before committing.
- Preview frame now renders with a styled rounded border, adaptive border colour, and a cascading chrome line that shows window/pane counters, window name, and keymap hints — compressing gracefully at narrow terminal widths.
- When a previewed session is killed externally and Enter is pressed, Portal returns to the sessions list and shows a brief inline flash (`session "<name>" no longer exists`) that auto-clears after ~3 seconds or on the next keypress.
- New `SelectWindow` tmux client method for pre-selecting a window before attaching.
- New `HasSessionProbe` tmux client method that discriminates a genuine missing-session exit from an OS-layer fault, enabling the externally-killed bail path.

🔧 Changed

- All tmux target resolution (`has-session`, `switch-client`, `select-pane`, `resize-pane -Z`, `attach-session`) now uses the `=` exact-match prefix, preventing silent prefix-collision matches (e.g. a killed `foo` matching live `foo-2`).
- Attach-session now passes `-A` so tmux creates the session atomically if absent rather than failing — the residual fallback for the TOCTOU window between existence check and handoff.
- The connector handoff runs after the TUI exits rather than inside the live event loop, preventing an orphan portal process that would keep running after `switch-client` moved the terminal away.

## [0.5.1] - 2026-05-14

✨ Added

- Space bar opens the scrollback preview from the sessions list — the key hint now appears in the help bar.

🔧 Changed

- Preview chrome bar labels are expanded to spell out each navigation key (`next win`, `prev win`, `tab next pane`, `esc back`) and prefixes the window name with `win:` for clarity.

## [0.5.0] - 2026-05-14

✨ Added

- Eager hydration signaling at bootstrap — all restored sessions now receive their scrollback replay signal immediately at startup, eliminating the bug where only the attached session recovered while N-1 sessions' helpers timed out and leaked their `@portal-skeleton-*` markers.
- Stale `@portal-skeleton-*` marker cleanup as a new bootstrap step — markers whose pane no longer exists are unset each boot, unblocking the daemon's scrollback-save loop for any pane previously stuck behind a leaked marker.
- On-resume hooks now fire on every restored pane including non-attached sessions — the timeout recovery path was unified with the success and file-missing paths so hooks always execute.
- Daemon singleton lock (`daemon.lock`) — a `flock`-based advisory lock prevents more than one `portal state daemon` from running against the same state directory, eliminating duplicate-daemon races during rapid restarts.
- Kill barrier before saver-session respawn — portal now waits for the prior daemon to fully exit before spawning a replacement, making the recycle path silent on the happy path.
- `tmux.CommandError` type — tmux command failures now carry the child's stderr for precise absence-vs-transport-fault discrimination, fixing cases where a lost-server error was silently treated as "option not found."

🔧 Changed

- Restored panes are now launched with a bare `portal state hydrate` invocation instead of a `sh -c '...; exec $SHELL'` wrapper, so typing `exit` once in a restored pane closes it immediately with no orphan shell parent.
- The hydrate helper's timeout path now unsets the `@portal-skeleton-*` marker and fires on-resume hooks instead of leaving the marker set and skipping hooks.
- FIFO-write retry logic moved from `cmd/state_signal_hydrate` to `internal/state` as `WriteFIFOSignal` / `SendHydrateSignal` / `DefaultFIFOSignaler`, giving both the bootstrap eager-signal step and the `client-attached` hook a shared, tested implementation.
- The daemon's merge filter now rejects stale skeleton markers pointing at killed sessions, windows, or panes — preventing killed sessions from being resurrected into `sessions.json` on the next capture tick.
- `WaitForSkeletonMarkersCleared` now requires an explicit poll-tick argument so call sites are unambiguous about their cadence.
- `golang.org/x/sys` promoted from an indirect to a direct dependency.

🐛 Fixed

- Sessions other than the one the user attached to no longer have their scrollback silently skipped forever after a reboot — the eager-signal step delivers the FIFO byte to every restored pane without requiring a client attach.
- Typing `exit` in a restored pane now closes the pane on the first invocation instead of requiring two exits due to the former outer `sh -c` wrapper.
- Transport errors from tmux (lost server, socket connect failure) are no longer misclassified as "option not found," allowing the daemon's restoring-marker check to correctly skip captures during transient tmux failures.
- Multiple daemons could accumulate after rapid saver-session recycles; the flock singleton and kill barrier together enforce at most one daemon per state directory.

## [0.4.0] - 2026-05-08

✨ Added

- Press `Space` on any session in the picker to open a read-only scrollback preview — browse saved terminal output across windows and panes without attaching to the session.
- Cycle windows with `]`/`[` and panes with `Tab` inside the preview; scroll the loaded buffer with arrow keys, `j`/`k`, `PgUp`/`PgDn`, `Home`, and `End`; dismiss with `Esc`.
- The sessions list automatically refreshes when preview is dismissed, so a session killed externally while you were previewing disappears from the list immediately.
- Panes with no saved content yet (brand-new session or daemon hasn't ticked) render `(no saved content)` rather than an empty screen.

## [0.3.1] - 2026-05-01

🐛 Fixed

- Session names beginning with `-` (e.g. from projects whose directory starts with `.`) no longer cause the hydration hook to exit silently — a `--` end-of-flags separator in the registered tmux hook command prevents cobra/pflag from misreading the session name as a flag cluster.
- Stale hook entries from older Portal installs that lack the `--` separator are automatically evicted at bootstrap startup, leaving exactly one correct entry per hydration event.
- The tmux server's bootstrap session is now created with an explicit reserved name (`_portal-bootstrap`) and is filtered out of all user-facing session listings alongside `_portal-saver`, so it never appears in the TUI picker or `portal list`.
- A spurious per-pane warning comparing predicted vs. live pane keys (which fired incorrectly when tmux was configured with non-zero `base-index` or `pane-base-index`) has been removed.

## [0.2.5] - 2026-04-07

🔧 Changed

- Server startup now creates a detached bootstrap session instead of calling `start-server` directly — prevents tmux's `exit-empty` from terminating the server before plugins like tmux-continuum can restore saved sessions.

## [0.2.4] - 2026-04-03

🐛 Fixed

- On-resume hooks are no longer silently deleted when the tmux server is killed and restarted — hooks are now keyed by stable structural position (`session:window.pane`) instead of ephemeral pane IDs (`%N`) that reset on every server restart.
- Stale-hook cleanup is now skipped when no live panes are found, preventing all stored hooks from being wiped on the first open after a server restart.

## [0.2.3] - 2026-03-30

Maintenance release — no notable source changes
## [0.2.2] - 2026-03-30

🐛 Fixed

- Config migration no longer overwrites files when a permission error prevents checking the destination path — previously a non-"not found" stat error could trigger an unsafe migration.

## [0.2.1] - 2026-03-28

🔧 Changed

- Config files now resolve using XDG conventions — `$XDG_CONFIG_HOME/portal/` when set, falling back to `~/.config/portal/`, so Portal behaves correctly on Linux and with custom XDG setups.
- On first run after upgrading, config files are automatically moved from the old macOS location (`~/Library/Application Support/portal/`) to the XDG path — no manual migration needed.

## [0.2.0] - 2026-03-28

✨ Added

- `portal hooks` command — register per-pane on-resume commands that re-execute automatically when a session is attached after a reboot.
- Resume hooks fire via `tmux send-keys` on `open` and `attach`; a volatile tmux server-option marker prevents duplicate execution within the same boot cycle.
- `portal clean` now prunes hook entries for panes that no longer exist, in addition to stale projects.
- hooks are stored in `~/.config/portal/hooks.json` (overridable via `PORTAL_HOOKS_FILE`).

🔧 Changed

- Atomic file writes extracted into a shared `fileutil.AtomicWrite` helper — previously inlined only in the project store, now used by both the project and hooks stores.

## [0.1.0] - 2026-03-21

✨ Added

- Portal automatically starts the tmux server on any command that needs it, eliminating the need for LaunchAgents or other workarounds after a reboot.
- The TUI shows a "Starting tmux server..." loading screen while waiting for sessions to restore, exiting as soon as sessions appear or after a 6-second maximum.
- CLI commands (`list`, `attach`, `kill`) print "Starting tmux server..." to stderr and wait briefly for sessions before proceeding.

## [0.0.3] - 2026-03-01

✨ Added

- The help bar is now always fully expanded on the sessions and projects pages — all key bindings are visible at a glance without pressing `?`.
- List navigation now wraps around — pressing down past the last item jumps to the first, and pressing up past the first jumps to the last.

🔧 Changed

- Secondary text (session details, project paths, help bar labels) uses lighter, more readable colours.

## [0.0.2] - 2026-03-01

✨ Added

- Sessions and projects now appear together in one unified full-screen list — switch between them with `s`/`p`/`x` without leaving the picker.
- Kill (`k`), rename (`r`), and delete project (`d`) actions now open centered modal overlays with border styling instead of inline text prompts.
- Project edit modal supports renaming and managing aliases in-place — `Tab` switches fields, `x` removes an alias, `Enter` saves immediately.
- Built-in `bubbles/list` filtering replaces the custom filter mode — press `/` to filter and `Esc` to clear, consistent across both pages.
- Help bar updates dynamically per page, showing context-appropriate keybindings (attach, rename, kill, projects, new in cwd, filter, quit).
- New `n` key creates a session in the current working directory from any page.
- Command-pending mode (`portal open --command`) locks the picker to the Projects page and shows a `Select project to run: <cmd>` status line; `s`, `x`, `e`, and `d` keys are suppressed in this mode.
- The picker auto-selects the default page on load: Sessions when sessions exist, Projects otherwise.

🔧 Changed

- Kill shortcut changed from uppercase `K` to lowercase `k`; rename shortcut changed from `R` to `r`.
- Session list title now shows `Sessions (current: <name>)` when inside tmux instead of a separate header line above the list.
- Command-pending banner changed from `Command: <cmd>` to `Select project to run: <cmd>`, inserted after the list title line.
- `Esc` is now progressive: dismisses an open modal first, then clears an applied filter, then quits — rather than quitting immediately from any state.
- The standalone `internal/ui/projectpicker.go` component is removed; project-picking logic is now part of the main TUI model.
- `ProjectStore`, `ProjectEditor`, and `AliasEditor` interfaces moved from `internal/ui` to `internal/tui`; callers updated accordingly.

## [0.0.1] - 2026-02-26

Initial release.
