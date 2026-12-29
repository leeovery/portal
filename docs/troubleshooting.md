# Troubleshooting

This page shows where to look when Portal doesn't do what you expect. It starts with sessions that don't come back as you'd like, then covers `xctl doctor`, the messages Portal gives as it starts, and the logs.

- [Where to start](#where-to-start)
- [Nothing resumed after a restart](#nothing-resumed-after-a-restart)
- [A session won't wake](#a-session-wont-wake)
- [A session comes back at a shell](#a-session-comes-back-at-a-shell)
- [A mark is wrong or missing](#a-mark-is-wrong-or-missing)
- [`doctor`](#doctor)
- [`doctor --fix`](#doctor---fix)
- [Messages as Portal starts](#messages-as-portal-starts)
- [The logs](#the-logs)

## Where to start

- **How things stand:** run `xctl doctor`. It reads everything and changes nothing; see [`doctor`](#doctor).
- **Your sessions are asleep after a restart:** that is how they wait for you. See [Nothing resumed after a restart](#nothing-resumed-after-a-restart).
- **`Couldn't bring back <label>`:** see [A session won't wake](#a-session-wont-wake).
- **`Couldn't snooze <label>`, or a session `was left running`:** the line says why, and [Snoozing a session](sessions.md#snoozing-a-session) has what each reason means.
- **A message as Portal starts, a warning or a stop:** see [Messages as Portal starts](#messages-as-portal-starts).
- **Sessions missing after a reboot:** search the logs; see [After a reboot](#after-a-reboot). [What comes back, and what doesn't](how-it-works.md#what-comes-back-and-what-doesnt) has the rules.
- **`x /term` opens the picker though one session matches:** only its project or its group does, or Portal couldn't read your labels. See [Searching your sessions](sessions.md#searching-your-sessions).
- **A resume command gone:** the log holds it; see [Getting a removed command back](#getting-a-removed-command-back).
- **Claude Code's prompt scrolls away as you scroll:** it has left full screen; see [Claude Code leaves full screen](#claude-code-leaves-full-screen).
- **Stale hooks or projects:** run `xctl doctor --fix`; see [`doctor --fix`](#doctor---fix). It deletes every log from before today, so search the logs for anything you've lost first.
- **Portal stops, naming two directories:** a state directory belongs to one zmx directory. See [The zmx directory](how-it-works.md#the-zmx-directory).
- **`Alt+D` types `∂` on macOS:** the terminal must send Option as Alt; see [macOS](sessions.md#macos).
- **A key you bound does nothing:** a refused or unparseable binding keeps its default, and doctor's `key config` line says why. See [Rebinding the attach keys](configuration.md#rebinding-the-attach-keys).
- **`m` in the picker says it isn't available, or a banner names an unsupported terminal:** see [Which terminals](picker.md#which-terminals) and [Custom terminals](custom-terminals.md).

## Nothing resumed after a restart

Nothing is lost. After a restart a session is [asleep](sessions.md#sleeping-sessions), and nothing of it runs until you open it, unless its hook is [eager](resume.md#lazy-or-eager). Opening one puts back its scrollback and runs its [resume command](resume.md).

| If you want | Then |
|---|---|
| Several back at once | Pick them with `m` in the picker and press `Enter`, or match their names: `x 'api-*'` |
| One back in the background | `xctl start -s <name>` |
| One back by itself after every restart | Set its hook to `eager`, with `--resume-mode` |

If a session with an eager hook is asleep all the same, it is for one of these reasons:

- You snoozed it. A snoozed session waits for you, whatever its hook.
- Its folder is on a disk that wasn't connected; see [A session won't wake](#a-session-wont-wake).
- Portal couldn't make it again. A warning said so, and the log's `restore:` lines say why.

If sessions are missing from the list altogether, see [After a reboot](#after-a-reboot).

## A session won't wake

The line says why, and that the session is still asleep. Nothing saved for it is lost.

- **`Couldn't bring back <label>: its disk, <disk>, isn't connected.`** The folder it last worked in is on a disk or a share that isn't there now. Connect the disk, then open the session again. Portal won't start it anywhere else, since its command would run in the wrong folder.
- **`Couldn't bring back <label>: its disk, <disk>, isn't answering.`** The disk is there, but gave no answer within 2 seconds, as a network share can fail to. Open the session again once the disk answers. A folder on your own disk that doesn't answer is named instead.
- **`Couldn't bring back <label>: its folder, <folder>, isn't there, and Portal can't tell whether it has moved:`** and why. Portal [follows a folder that moves](how-it-works.md#when-a-folder-moves), but couldn't this time, so it won't take this one to have gone. Open the session again, and if it says the same, mend what the line names.
- **Any other reason:** try again, then look at doctor's `zmx` and `sessions` lines and the log's `restore:` lines.

Portal can tell that a disk is away only for those macOS mounts in `/Volumes`. A folder on a disk mounted anywhere else reads as gone while the disk is away. A session whose folder has gone still wakes, in the folder it was made in, or in your home directory. If its project's folder was only renamed or moved on its disk, the session wakes [where that is now](how-it-works.md#when-a-folder-moves). That goes for no folder renamed inside a project, nor for a worktree kept outside its repository.

If you no longer want the session, `k` in the picker or `xctl kill` deletes it.

## A session comes back at a shell

It had no resume command when it woke. `xctl hook list` shows the sessions that have one.

- **You never set one.** Set it by hand, or have your agent keep its own; see [Resume hooks](resume.md).
- **You had left the agent.** Its command goes once it has been gone for 2 minutes with the session still running, or as you snooze the session. The log has the command; see [Getting a removed command back](#getting-a-removed-command-back).
- **The agent's start hook stored nothing.** This says why, for every time:

  ```bash
  grep -h 'op=set-skipped' \
    ~/.config/portal/state/portal.log.*
  ```

  `not inside a Portal session` is for an agent started outside one, and needs nothing. For the rest, see [An agent's conversations](resume.md#an-agents-conversations).

If the command ran and ended at once, the session is at a shell too, with what the command said above it.

## Claude Code leaves full screen

Its prompt stays at the foot in full screen, and scrolls away with the rest in its classic renderer. It starts in the classic one after a start it takes for a crash. A session snoozed or killed within 10 seconds of Claude Code first drawing its screen counts as one, and after two in a row it stays in the classic renderer on this computer. [Its docs](https://code.claude.com/docs/en/fullscreen) say how it counts.

- **To get full screen back,** type `/tui fullscreen` in the session. Claude Code restarts and resumes the conversation.
- **To keep it,** set `CLAUDE_CODE_NO_FLICKER=1` in your shell's profile. Claude Code then always starts in full screen, in sessions you open from a new shell. If full screen itself ever fails, `/tui default` leaves it.

## A mark is wrong or missing

Portal shows what the agent itself [says it is doing](how-it-works.md#hearing-agents), in the escape sequence OSC 7501. It guesses at nothing else: with no word from one, it shows only the name of the program running.

**`›` and its name, though an agent is at work or asking.** Portal hasn't heard from it. An agent asks once, as it starts, whether anyone reads its reports, and stays silent if nobody says so. Start the agent again in a session you have open through Portal. It has gone unheard if:

- it was running already when you upgraded from 1.1.5, and not reporting;
- an [eager hook](resume.md#lazy-or-eager) started it, with nobody in the session;
- it started in a session you opened with a plain `zmx attach`;
- it never sends these reports, so it shows `›` for as long as it runs.

**`?`, though it has asked nothing.** An error stopped it. It needs you to go on, so it shows as asking.

**`⠋`, spinning, though it looks finished.** A part of it, such as an agent it started, says it is still working.

**`?`, `←` or a spinning `⠋`, though its agent has gone.** It ended somewhere Portal can't see it end: [over ssh or in a container](how-it-works.md#over-ssh-or-in-a-container), or [beside another program](how-it-works.md#more-than-one-program-in-a-session) that runs on. Opening the session doesn't clear it. The mark goes once you leave ssh or the container, or that program ends.

**`!`.** The session isn't answering Portal at all. Doctor's `sessions` line says why.

`xctl doctor` counts the sessions it has heard from, on its `reported states` line.

## `doctor`

`xctl doctor` reports whether everything Portal needs is well. It changes nothing and starts nothing: a save daemon that isn't running is reported, not started.

It prints one line per check. Theme advisories (`⚠`) follow, then a last line counting the checks that passed and any advisories.

| Mark | The check |
|---|---|
| `✓` | Passes |
| `✗` | Fails, and so does the report |
| `·` | Can't be judged now, and the line says why. This page calls that not evaluable |
| none | Only informs |

- [zmx](#zmx)
- [The save daemon](#the-save-daemon)
- [State](#state)
- [Stale hooks](#stale-hooks)
- [Stale projects](#stale-projects)
- [Key config](#key-config)
- [Lines that inform](#lines-that-inform)
- [Theme advisories](#theme-advisories)

### zmx

- **`zmx`:** the zmx on `PATH`, judged as Portal's start judges it: it must run, and be no release older than 1.0.0 (see [zmx](how-it-works.md#zmx)). It shows the path, or says why Portal can't use it.
- **`zmx dir`:** the directory `ZMX_DIR` names (see [The zmx directory](how-it-works.md#the-zmx-directory)). It passes when it can be read, or reads `not created yet`, since zmx makes it with its first session. It fails when it isn't an absolute path, can't be read or isn't a directory.
- **`sessions`:** whether every running session answers, `_portal-saver` among them. It shows how many do, or `no sessions`, and fails naming each that doesn't. It says why: `no answer`, `refuses connections`, or that its daemon speaks another protocol than Portal. It reads not evaluable when the sessions can't be listed.

### The save daemon

- **`saver`:** `_portal-saver up` when `_portal-saver`, the hidden session the daemon runs in, is there.
- **`daemon`:** the save daemon itself. It passes when the process `_portal-saver` runs is Portal's save daemon, of this version, and the one `daemon.pid` names. It fails when `daemon.pid` is missing or names another process, or when the process has exited or isn't the save daemon.

**Neither is running.** Both lines fail while there is anything to save: a running session, or an entry in `sessions.json`. Run `x`, which starts them. With nothing to save yet, as on a new install, both lines say `nothing to save yet` and don't fail.

**It is from another version of Portal.** The daemon still saves, so the line only informs. The next `x` after an upgrade replaces it.

**It is still starting.** Doctor waits for it, up to 10 seconds, before it judges.

A `_portal-saver` that saves another state directory fails both lines, naming that state directory; see [The zmx directory](how-it-works.md#the-zmx-directory). When doctor can't read the session, `daemon.pid` or the process, a line reads not evaluable, and says why.

### State

- **`state dir`:** the [state directory](configuration.md#state). It passes when it can be read, or isn't made yet, and fails when it can't be read or isn't a directory.
- **`state's zmx dir`:** the zmx directory the state directory belongs to. It passes showing the recorded directory, or `not recorded yet`, since the next start records the one in use. It fails when the state belongs to another zmx directory, and says how to put that right. It fails too when the record can't be read. Delete the file it names, and Portal records the directory in use at its next start.
- **`sessions.json`:** the session index. It shows how many sessions are indexed, or `no sessions indexed yet`. It fails when the file is unreadable, corrupt, or from a version of Portal this one can't read, saying which.

If doctor can't work out where the state directory is, all three lines fail as `unresolvable`, and the lines that read it read not evaluable.

### Stale hooks

**`stale hooks`** counts the hooks the daemon's hourly sweep would remove, and removes none. A hook is stale when its key names neither a session zmx lists nor one saved in `sessions.json` (see [Hooks and sessions](resume.md#hooks-and-sessions)). It passes with `no hooks` or `no stale hooks`. It fails with the count of stale entries, or when `hooks.json` can't be read or doesn't parse.

While the stale hooks can't be counted, the line reads not evaluable, never failing, and says why, as one of these:

- `restore in progress (not evaluable)`
- `could not read the restoring flag`
- `could not resolve the state directory`
- `could not list sessions`
- `could not read sessions.json` (unreadable, corrupt, or written by an older or newer Portal)
- `no sessions listed or saved (not evaluable)`
- `half or more of hooks.json's keys name no session listed or saved (not evaluable)`, only when that is three keys or more

### Stale projects

**`stale projects`** counts the remembered projects whose directory no longer exists, and fails if there are any. `--fix` prunes them. A directory that can't be read doesn't count, nor does one on a disk under `/Volumes` that isn't connected, nor one that has been renamed or moved: Portal [follows it](how-it-works.md#when-a-folder-moves).

It also fails, saying why, when Portal can't make sense of `projects.json`. The JSON is broken, or a field isn't what Portal expects, such as a `groups` that isn't a list, or the file is another version's. For 1.1.5's, which says no version, see [Coming from an older version](upgrading.md#from-115). Portal never writes over such a file. Until you mend it, sessions open as usual, but no new project is remembered and no change to one is kept.

It reads not evaluable when doctor can't work out where `projects.json` is.

### Key config

**`key config`** reads the bindings of the [attach keys](configuration.md#rebinding-the-attach-keys) as an attach reads them. It passes, marked `✓`, when every binding holds. It only informs, saying which and why, when:

- a binding falls back to its default;
- an action has no key, since you set its default for another;
- `keys` names an action Portal doesn't have, which it ignores;
- `keys` isn't an object, or `prefs.json` isn't valid JSON or a JSON object, so every key keeps its default.

It reads not evaluable when `prefs.json` can't be read. It never fails.

### Lines that inform

These state rather than judge, and none of them fails:

- **`asleep sessions`:** how many of your sessions are [asleep](sessions.md#sleeping-sessions). With no save daemon running, that is every saved session that isn't running. It reads not evaluable, saying why, when the `state's zmx dir` line fails, or when doctor can't list the sessions, read `sessions.json` or use the zmx dir.
- **`reported states`:** how many of your running sessions have an [agent that says what it is doing](how-it-works.md#hearing-agents), out of all those running. A session with a plain shell isn't counted; see [A mark is wrong or missing](#a-mark-is-wrong-or-missing). It reads not evaluable, saying why, when the `state's zmx dir` line fails, or when doctor can't list the sessions or read `agents.json`.
- **`resume commands`:** how many [resume hooks](resume.md) are stored, stale ones among them. It reads not evaluable when `hooks.json` can't be read or doesn't parse.
- **`host terminal`:** the detected terminal's name and whether Portal supports it, or `unsupported` with why: a remote session, or a terminal Portal can't tell. On an unsupported terminal the picker's banner names its bundle id, the key to copy into [`terminals.json`](custom-terminals.md). It is left out when doctor can't bind the zmx dir.
- **`resume mode`:** when a resume hook that names no mode of its own runs, `lazy` or `eager`. It is `lazy` unless `prefs.json` says otherwise; see [Lazy or eager](resume.md#lazy-or-eager).

### Theme advisories

After the checks, a `⚠` line names each theme file Portal can't use, and why. One names a themes directory it can't read, or a theme in `prefs.json` that it can't find or use. Advisories are counted on the last line, apart from the checks. [Themes](theming.md) has the rules they name.

## `doctor --fix`

`--fix` prints the report, does the three things below, then runs the diagnosis again and prints a second report:

- prune stale hooks;
- follow the projects whose folders [have moved](how-it-works.md#when-a-folder-moves), then prune the stale ones, naming each: `Pruned stale project: <name> (<path>)`;
- delete every log from before today, whatever `PORTAL_LOG_RETENTION_DAYS` says.

**The logs don't come back.** They hold the resume commands Portal has removed and the sessions it has dropped. If you're looking for either, [search the logs](#the-logs) before you run `--fix`.

The daemon prunes stale hooks and projects once an hour, so `doctor` usually reads healthy without you doing anything; `--fix` does it now. Left alone, the logs are kept for as many days as `PORTAL_LOG_RETENTION_DAYS` says, 30 unless you set it; see [Logging](configuration.md#logging). `--fix` ignores that setting.

When it prunes stale hooks, it names each hook it removed, one to a line:

```
Pruned 2 stale hooks:
  notes-x7Kd9a
  blog-drafts
```

When it can't, it removes nothing and prints `Skipped stale hook prune:` and why. The reason is one of those under [Stale hooks](#stale-hooks), or one of these:

- `hooks.json is locked`, when another writer held it too long;
- `could not read hooks.json`;
- `hooks.json holds malformed JSON`;
- `the sweep could not complete`.

It repairs nothing at all in two cases. It prints the line below and stops, with no second report:

- when the state directory's `zmx-dir` record names another zmx directory, or can't be read: `Skipped every repair: state's zmx dir failed`;
- when `_portal-saver` is another state directory's: `Skipped every repair: _portal-saver saves the state in <other>, not this one`.

If doctor can't work out where the state directory is, `--fix` still prunes stale projects. It skips the hooks and the logs.

## Messages as Portal starts

The first command after a reboot, or any that finds the save daemon gone, starts it. It brings back the sessions whose [resume hook is eager](resume.md#lazy-or-eager), and leaves the rest [asleep](sessions.md#sleeping-sessions). A problem on the way is either a warning, and Portal carries on, or a stop.

- **A command** prints both on standard error.
- **The picker** shows a warning in a band above its list until you press `Esc`. As it closes, it prints on standard error whatever you hadn't seen whole and dismissed. It shows a stop on its loading page.

A command that says `Waiting for another Portal to finish starting…` needs nothing from you: two started at once, and it takes its turn.

### Warnings

Each has a second line, sending you to `portal doctor` or the log. In the log, the `bootstrap:` lines saying `step failed` give the reason for most of them:

```bash
grep -h 'bootstrap: step failed' \
  ~/.config/portal/state/portal.log.*
```

Some of the remedies below end in restarting your computer. That ends everything running in your sessions, and Portal can bring back only what it had saved, so save your work first.

**Your sessions weren't all brought back.** What was saved is still there.

- **`Portal state file unusable — restoration skipped; it will try again on the next command.`** Portal couldn't read `sessions.json`. Fix the file: doctor's `sessions.json` line says what is wrong with it. Then run `x`. Until you do, nothing is saved, and Portal starts no save daemon if none is running.
- **`Portal couldn't restore <n> saved sessions — kept for the next restore.`** These are sessions with an eager hook, and they are asleep. The log's `restore:` lines say which and why. Bring one back with `x <name>`.
- **`Portal couldn't list zmx's sessions — restoration skipped; it will try again on the next command.`** Run `x` again. If it repeats, look at doctor's `zmx dir` and `sessions` lines.
- **`Portal couldn't check the folders of some sessions — they were left asleep; it will try again on the next command.`** Portal couldn't read `sessions.json` or `hooks.json` as it looked for where your sessions with an eager resume hook start, or one of them changed as it looked. Run `x` again. If it repeats, look at the log's `restore:` lines, which name each session and say why.
- **`Portal couldn't tell which protocol zmx speaks — restoration skipped; it will try again on the next command.`** `_portal-saver` gave no answer. If it repeats after you've upgraded zmx, it is still running on the old one. Run `zmx kill _portal-saver`, which ends the save daemon and none of your sessions, then `x`. If that doesn't end it, restart your computer.
- **`Portal couldn't record which sessions to restore — restoration skipped; it will try again on the next command.`** The log's `bootstrap:` line says why: zmx's sessions couldn't be listed, another Portal process held `sessions.json` too long, or Portal couldn't write to its [state directory](configuration.md#state). For the last, check the directory's permissions, and that the disk isn't full.

**The save daemon isn't right.** Your sessions run on, but may not be saved.

- **`Portal save daemon failed to start — sessions won't be captured.`** The next command tries again. If it repeats, look at doctor's `daemon` line and the log's `bootstrap:` and `daemon:` lines. Only `bootstrap:` has the reason when no daemon ran at all.
- **`Portal couldn't read its save daemon — sessions may not be captured.`** Doctor's `saver` and `daemon` lines say what it can't read.
- **`Portal couldn't replace its save daemon — the old one is still saving.`** This follows an upgrade of Portal. The next command tries again. If it repeats, run `zmx kill _portal-saver`, which ends the save daemon and none of your sessions, then `x`. If that doesn't end it, restart your computer.

**Portal will start in full again.** Nothing is lost, but each command is slower.

- **`Portal couldn't read this boot's id — it will start in full on every command.`** The log's `bootstrap:` line says why.
- **`Portal couldn't record that it has started — it will start in full again on the next command.`** Portal couldn't write to its state directory. Check its permissions, and that the disk isn't full.

### Stops

**zmx is missing, or one Portal can't use.** [zmx](how-it-works.md#zmx) says which it needs.

- **`zmx not found on PATH; Portal needs zmx 1.0.1 or later`:** install zmx, or put it on `PATH`.
- **`Portal can't use zmx <release> at <path>: it needs zmx 1.0.1 or later. Upgrade zmx.`** If you have upgraded it, an older one is first on `PATH`, at the path it names.
- **`zmx at <path> doesn't run:`** and why. Install zmx again.
- **`Portal can't use this zmx: its sessions speak protocol <n>, and Portal speaks 1. Upgrade Portal, or install the zmx release it supports.`** The same stop can read `the sessions it makes speak a protocol Portal doesn't`.
- **`Portal can't use the _portal-saver session left running on another zmx, and couldn't end it. End it with that zmx (zmx kill _portal-saver), or restart your computer.`** If the other zmx has gone, restarting is the way left. It ends everything running in your sessions, so save your work first.

**The state and zmx directories don't go together.** [The zmx directory](how-it-works.md#the-zmx-directory) explains both.

- **`Portal's state in <dir> belongs to the zmx sessions in <zmx dir>, but this Portal is using <other>. Run it with ZMX_DIR=<zmx dir>, or give it a state of its own with PORTAL_STATE_DIR.`** Usually `ZMX_DIR` has changed, or isn't set in this shell.
- **`The _portal-saver running in this zmx directory saves Portal's state in <other>, not this Portal's state in <this>.`** The message goes on to say what to do.
- **`Portal can't read <file>, which records the zmx directory its state belongs to: <why>. Delete it, and Portal records the directory in use at its next start.`** If it's only the file's permissions, mend those and keep it. Before you delete it, check that `ZMX_DIR` names the directory your sessions are in. With the wrong one recorded, Portal brings saved sessions back a second time there, and can then lose the scrollback and hooks of the first.
- **`Portal failed to record the zmx directory its state belongs to in <file>: <why>`:** Portal couldn't write to its state directory.

**The saved state can't be used.**

- **`state directory <dir>:`** and a fault in `sessions.json`. `unsupported sessions.json version` means another version of Portal wrote it, so leave the file alone. If the version it gives is above the current one, upgrade this Portal. Version 1 is the tmux version's: see [Coming from an older version](upgrading.md#from-the-tmux-version). Otherwise the file is damaged. First copy everything Portal keeps:

  ```bash
  cp -RL ~/.config/portal ~/portal-backup
  ```

  `-L` copies the files your links point to, not the links. It can't copy the sockets in `state/runners/`, and may say so; nothing needs them. With `XDG_CONFIG_HOME` set, copy `$XDG_CONFIG_HOME/portal` instead. If you've moved any of it with a [`PORTAL_*` variable](configuration.md#where-portal-keeps-its-files), copy that too.

  Then mend the file, if you can. Moving it away is the last resort. It starts Portal afresh, with what is running now and nothing else. Portal forgets every label and every sleeping session, and within an hour or so can remove the resume hooks they had. A session that has run a full-screen program ever since it came back can lose its earlier scrollback too.

  You have 30 days to go back, counted from when Portal last ran with the old file. That is how long it keeps the scrollback of sessions it has lost. Run `portal uninstall` to stop the save daemon, put the mended file back in place of the new one, and run `x`. Register again any resume hook that went; your copy's `hooks.json` has them.

**Portal can't start.**

- **`Portal gave up waiting for another Portal to finish starting:`** and the lock's path. Another Portal has been starting for too long. Run the command again. If it repeats, ask which process has the lock, giving the path the message ends with:

  ```bash
  lsof ~/.config/portal/state/bootstrap.lock
  ```

  Any Portal still waiting its turn is listed too, so quit those first. End the one left with `kill <pid>`; the next start finishes what it had begun. Leave every other `portal` process alone. A healthy Portal runs many: the save daemon, and one for each window attached to a session.
- **Portal couldn't write to its state directory** when it stops with one of these, each saying why. Check the directory's permissions, and that the disk isn't full.
  - `Portal failed to take bootstrap.lock:`
  - `Portal failed to remove the bootstrapped latch:`
  - `Portal failed to raise the restoring flag:`
  - `Portal failed to lower the restoring flag:`

## The logs

Portal's logs are in `~/.config/portal/state/`, a file for each day; with `PORTAL_STATE_DIR` set, look in that directory instead. `portal.log` is today's alone. To search every day Portal has kept, name them all:

```bash
grep -h 'daemon:' \
  ~/.config/portal/state/portal.log.*
```

Every line names the part of Portal it is from, so that shows what the daemon did. Others are `restore:`, `saver:`, `hydrate:`, `hooks:`, `attach:`, `spawn:` and `resolve:`. For full detail while you investigate, set `PORTAL_LOG_LEVEL=debug`; see [Logging](configuration.md#logging).

### After a reboot

This shows what the save daemon did to your saved state:

```bash
grep -hE 'session dropped|drops-held' \
  ~/.config/portal/state/portal.log.*
```

- `session dropped session=<name>` names each session it removed because it had ended (a relabel is not a drop).
- `drops-held` means many sessions went missing within seconds of each other, as in a crash or a zmx upgrade. The save daemon kept every one of them, [asleep](sessions.md#sleeping-sessions). That takes three or more, and at least half of those running. Any that went missing within seconds of one kept is kept too, on a line of its own if it was found later.

### Getting a removed command back

Whenever a resume command is removed, Portal writes it to the log. Search for it before you run `doctor --fix`, which deletes every log from before today:

```bash
grep -hE \
  'op=(rm|discard|left|clean-stale) hook_key=' \
  ~/.config/portal/state/portal.log.*
```

On each line, `hook_key` is the session's name and `value` the command.

- `op=discard` is a command removed because its session was killed or ended.
- `op=left` is an agent's, removed because you had left the agent; see [An agent's conversations](resume.md#an-agents-conversations).
- `op=rm` is one you removed with `xctl hook rm`.
- `op=clean-stale` is a stale hook the hourly sweep or `doctor --fix` removed.

A command replaced by a later `xctl hook set` is on the line from when it was set: search for `op=(set|modify) hook_key=`.
