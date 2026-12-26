# Troubleshooting

This page shows where to look when Portal doesn't do what you expect: what each line of `xctl doctor` means, what `--fix` repairs, what Portal's messages as it starts mean, and how to read the logs. The command's flag and exit code are in [Commands](commands.md#xctl-doctor).

- [Where to start](#where-to-start)
- [`doctor`](#doctor)
- [`doctor --fix`](#doctor---fix)
- [Messages as Portal starts](#messages-as-portal-starts)
- [The logs](#the-logs)

## Where to start

- **How things stand:** run `xctl doctor`. It reads everything and changes nothing; see [`doctor`](#doctor).
- **A message as Portal starts, a warning or a stop:** see [Messages as Portal starts](#messages-as-portal-starts).
- **Sessions missing after a reboot:** search the logs; see [After a reboot](#after-a-reboot). [What comes back, and what doesn't](how-it-works.md#what-comes-back-and-what-doesnt) has the rules.
- **A resume command gone:** the log holds it; see [Getting a removed command back](#getting-a-removed-command-back).
- **Stale hooks or projects:** run `xctl doctor --fix`; see [`doctor --fix`](#doctor---fix). It deletes every log from before today, so search the logs for anything you've lost first.
- **Portal stops, naming two directories:** a state directory belongs to one zmx directory. See [The zmx directory](how-it-works.md#the-zmx-directory).
- **`Alt+D` types `∂` on macOS:** the terminal must send Option as Alt; see [macOS](sessions.md#macos).
- **A key you bound does nothing:** a refused or unparseable binding keeps its default, and doctor's `key config` line says why. See [Rebinding the attach keys](configuration.md#rebinding-the-attach-keys).
- **`m` in the picker says it isn't available, or a banner names an unsupported terminal:** see [Which terminals](picker.md#which-terminals) and [Custom terminals](custom-terminals.md).

## `doctor`

`xctl doctor` is a read-only health report across Portal's resurrection machinery. It starts nothing and signals nothing: a saver that isn't running is reported, not started.

It prints one line per check, marked `✓` when it passes, `✗` when it fails, `·` when it can't be judged, and with no mark when it only informs. A line that can't be judged never fails the report. Theme advisories (`⚠`) follow, then a last line counting the checks that passed and any advisories.

- [zmx](#zmx)
- [The saver and its daemon](#the-saver-and-its-daemon)
- [State](#state)
- [Stale hooks](#stale-hooks)
- [Stale projects](#stale-projects)
- [Key config](#key-config)
- [Lines that inform](#lines-that-inform)
- [Theme advisories](#theme-advisories)

### zmx

- **`zmx`:** the zmx on `PATH`, judged as Portal's start judges it: it must run, and be no release older than 1.0.0 (see [zmx](how-it-works.md#zmx)). It shows the path, or says why Portal can't use it.
- **`zmx dir`:** the directory `ZMX_DIR` names (see [The zmx directory](how-it-works.md#the-zmx-directory)). It passes when it can be read, or isn't made yet (`not created yet`: zmx makes it with its first session), and fails when it isn't an absolute path, can't be read or isn't a directory.
- **`sessions`:** every session answering, `_portal-saver` among them. It shows how many answer (or `no sessions`), and fails naming each session that doesn't, with why: `no answer`, `refuses connections`, or the protocol its daemon speaks when that isn't Portal's. It reads not evaluable when the sessions can't be listed.

### The saver and its daemon

- **`saver`:** `_portal-saver up` when the saver session runs.
- **`daemon`:** the save daemon in that session. It passes when `daemon.pid` names the process `_portal-saver` runs and that process is Portal's save daemon, recorded at this Portal's version. It fails when there is no `daemon.pid`, when `daemon.pid` names another process than the one `_portal-saver` runs, when that process has exited, or when it isn't Portal's save daemon.

A missing `_portal-saver` fails both lines while there is anything to save: a live session, or an entry in `sessions.json`. On an install with nothing to save yet, such as a fresh one, both lines state it instead (`nothing to save yet`) and the report stays healthy. If doctor can't list the sessions or read `sessions.json`, it can't show there is nothing to save, so a missing saver still fails rather than reading not evaluable.

A daemon still starting, not yet recorded in `daemon.pid`, is given the time Portal gives it to come up before it is judged. When this Portal's own build has no version to compare, the line informs rather than passes. A daemon recording another version still saves; its line reports it rather than failing, and the next `x` after an upgrade, or any other command that runs Portal's bootstrap, replaces it.

A `_portal-saver` that saves another state directory fails both lines, naming that state directory; see [The zmx directory](how-it-works.md#the-zmx-directory). A saver, `daemon.pid` or daemon process doctor can't read reads not evaluable, and says why.

### State

- **`state dir`:** the [state directory](configuration.md#state). It passes when it can be read, or isn't made yet, and fails when it can't be read or isn't a directory.
- **`state's zmx dir`:** the zmx directory the state directory belongs to, read as Portal's start reads it but recording nothing. It passes showing the recorded directory, or `not recorded yet`, since the next start records the one in use. It fails when the state belongs to another zmx directory, saying how to run against it or give Portal a state of its own, and when the record can't be read, naming the file: delete it, and Portal records the directory in use at its next start.
- **`sessions.json`:** the session index. It shows how many sessions are indexed (or `no sessions indexed yet`), and fails when the file is unreadable, corrupt, or from a version of Portal this one can't read, saying which.

A state directory doctor can't resolve fails all three lines (`unresolvable`), since nothing can be saved without one, and the lines that read the state directory read not evaluable.

### Stale hooks

**`stale hooks`** counts the hooks the daemon's hourly sweep would remove, and removes none. A hook is stale when its key names neither a session zmx lists nor one saved in `sessions.json` (see [Hooks and sessions](resume.md#hooks-and-sessions)). It passes with `no hooks` or `no stale hooks`, and fails with the count of stale entries, or when `hooks.json` can't be read or doesn't parse.

While the stale hooks can't be counted, the line reads not evaluable, never failing, and says why, as one of these:

- `restore in progress (not evaluable)`
- `could not read the restoring flag`
- `could not resolve the state directory`
- `could not list sessions`
- `could not read sessions.json` (unreadable, corrupt, or written by an older or newer Portal)
- `no sessions listed or saved (not evaluable)`
- `half or more of hooks.json's keys name no session listed or saved (not evaluable)`, only when that is three keys or more

### Stale projects

**`stale projects`** counts the remembered projects whose directory no longer exists. A directory that can't be read is not counted stale, nor is one on a disk under `/Volumes` that isn't mounted now. It fails with the count, which `--fix` prunes, or when Portal can't read `projects.json` or can't make sense of it: broken JSON, or a field that isn't what Portal expects there, such as a `tags` that isn't a list. The line then gives the reason. It reads not evaluable when doctor can't work out where `projects.json` is. Portal never writes over a `projects.json` it can't read: until it is mended, sessions open as usual, but no new project is remembered and no edit to one is kept.

### Key config

**`key config`** reads the bindings of the [attach keys](configuration.md#rebinding-the-attach-keys) as an attach reads them. It passes, marked `✓`, when every binding holds. It only informs, saying which and why, when:

- a binding falls back to its default;
- `keys` names an action Portal doesn't have, which it ignores;
- `keys` isn't an object, or `prefs.json` isn't valid JSON or a JSON object, so every key keeps its default.

It reads not evaluable when `prefs.json` can't be read. It never fails.

### Lines that inform

These state rather than judge, and none of them fails:

- **`asleep sessions`:** how many of your sessions are [asleep](sessions.md#sleeping-sessions). With no save daemon running, that is every saved session that isn't running. It reads not evaluable, saying why, when the `state's zmx dir` line fails, when the sessions can't be listed or `sessions.json` read, and when doctor can't use the zmx dir.
- **`reported states`:** how many of your running sessions have an [agent that says what it is doing](how-it-works.md#hearing-agents), out of all those running. A session with a plain shell isn't counted, nor is one whose agent has gone, unless it finished or was stopped by an error and you haven't looked since. It reads not evaluable, saying why, when the `state's zmx dir` line fails, and when the sessions can't be listed or `agents.json` read.
- **`resume commands`:** how many [resume hooks](resume.md) are stored, stale ones among them. It reads not evaluable when the `stale hooks` line fails.
- **`host terminal`:** the detected terminal's name and whether Portal supports it, or `unsupported` with why: a remote session, or a terminal Portal can't tell. On an unsupported terminal the picker's banner names its bundle id, the key to copy into [`terminals.json`](custom-terminals.md). It is left out when doctor can't bind the zmx dir.
- **`resume mode`:** the install's resume mode, `eager` or `lazy`; the shipped default `lazy` whenever `prefs.json` sets none.

### Theme advisories

After the checks, a `⚠` line names each theme file Portal can't use and why, a themes directory it can't read, and a theme `prefs.json` names that doesn't resolve, with what's wrong in its file. Advisories are counted on the last line, apart from the checks. [Themes](theming.md) has the rules they name.

## `doctor --fix`

`--fix` prints the report, does the three things below, then runs the diagnosis again and prints a second report:

- prune stale hooks;
- prune stale projects, naming each: `Pruned stale project: <name> (<path>)`;
- delete every log from before today, whatever `PORTAL_LOG_RETENTION_DAYS` says.

**The logs don't come back.** They hold the resume commands Portal has removed and the sessions it has dropped. If you're looking for either, [search the logs](#the-logs) before you run `--fix`.

The daemon prunes stale hooks and projects once an hour, so `doctor` usually reads healthy without you doing anything; `--fix` does it now. Left alone, the logs are kept for as many days as `PORTAL_LOG_RETENTION_DAYS` says, 30 unless you set it; see [Logging](configuration.md#logging). `--fix` ignores that setting.

When it prunes stale hooks, it names each hook it removed, one to a line:

```
Pruned 2 stale hooks:
  notes-x7Kd9a
  blog-drafts
```

When it can't, it removes nothing and prints `Skipped stale hook prune:` with one of the [stale hooks](#stale-hooks) reasons, without the ` (not evaluable)`, or with:

- `hooks.json is locked`, when another writer held it too long;
- `could not read hooks.json`;
- `hooks.json holds malformed JSON`;
- `the sweep could not complete`.

It repairs nothing at all in two cases. It prints the line below and stops, with no second report:

- when the state directory's `zmx-dir` record names another zmx directory, or can't be read: `Skipped every repair: state's zmx dir failed`;
- beside another state directory's `_portal-saver`: `Skipped every repair: _portal-saver saves the state in <other>, not this one`.

A state directory that can't be resolved also fails the `state's zmx dir` line, but refuses nothing: the repairs run, and each that needs the state directory skips, the hook prune saying `could not resolve the state directory`.

## Messages as Portal starts

The first command after a reboot, or any that finds the saver gone, starts the saver and brings back the sessions whose [resume hook is eager](resume.md#lazy-or-eager). The rest stay [asleep](sessions.md#sleeping-sessions) until you open them. A problem on the way is either a warning, and Portal carries on, or a stop. A command prints both on stderr. The picker shows a warning in a band above its list until you press `Esc`. On a short screen the band shows what fits and counts the rest. As the picker closes, it prints on stderr whatever you hadn't seen whole and dismissed. It shows a stop on its loading page, or on stderr if it hadn't opened yet.

A command that says `Waiting for another Portal to finish starting…` needs nothing from you: two started at once, and it takes its turn.

### Warnings

Each has a second line, sending you to `portal doctor` or the log. In the log, the `bootstrap:` lines saying `step failed` give the reason for most of them:

```bash
grep -h 'bootstrap: step failed' \
  ~/.config/portal/state/portal.log.*
```

Some of the remedies below end in restarting your computer. That ends everything running in your sessions, and Portal can bring back only what it had saved, so save your work first.

**Your sessions weren't all brought back.** What was saved is still there.

- **`Portal state file unusable — restoration skipped; it will try again on the next command.`** Portal couldn't read `sessions.json`. Fix the file: doctor's `sessions.json` line says what is wrong with it. Then run `x`. Until you do, nothing is saved, and Portal starts no saver if none is running.
- **`Portal couldn't restore <n> saved sessions — kept for the next restore.`** The log's `restore:` lines say which and why. Bring one back with `x <name>`, or all of them with `portal uninstall`, then `x`.
- **`Portal couldn't list zmx's sessions — restoration skipped; it will try again on the next command.`** Run `x` again. If it repeats, look at doctor's `zmx dir` and `sessions` lines.
- **`Portal couldn't check the folders of some sessions — they were left asleep; it will try again on the next command.`** Portal couldn't read `sessions.json` or `hooks.json` as it looked for where your sessions with an eager resume hook start, or one of them changed as it looked. Run `x` again. If it repeats, look at the log's `restore:` lines, which name each session and say why.
- **`Portal couldn't tell which protocol zmx speaks — restoration skipped; it will try again on the next command.`** The saver gave Portal no answer. If it repeats after you've upgraded zmx, the saver is still running on the old one. Run `zmx kill _portal-saver`, which ends the saver and none of your sessions, then `x`. If that doesn't end it, restart your computer.
- **`Portal couldn't record which sessions to restore — restoration skipped; it will try again on the next command.`** The log's `bootstrap:` line says why: zmx's sessions couldn't be listed, another Portal process held `sessions.json` too long, or Portal couldn't write to its [state directory](configuration.md#state). For the last, check the directory's permissions, and that the disk isn't full.

**The saver isn't right.** Your sessions run on, but may not be saved.

- **`Portal save daemon failed to start — sessions won't be captured.`** The next command tries again. If it repeats, look at doctor's `daemon` line and the log's `bootstrap:` and `daemon:` lines. Only `bootstrap:` has the reason when no daemon ran at all.
- **`Portal couldn't read its save daemon — sessions may not be captured.`** Doctor's `saver` and `daemon` lines say what it can't read.
- **`Portal couldn't replace its save daemon — the old one is still saving.`** This follows an upgrade of Portal. The next command tries again. If it repeats, run `zmx kill _portal-saver`, which ends the saver and none of your sessions, then `x`. If that doesn't end it, restart your computer.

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

- **`<file> holds the tmux version of Portal's saved sessions, which this version can't use; see "Coming from the tmux version" in Portal's README`:** see [that section](../README.md#coming-from-the-tmux-version).
- **`state directory <dir>:`** and a fault in `sessions.json`. `unsupported sessions.json version` means a newer Portal wrote it: upgrade this one, and leave the file alone. Otherwise the file is damaged. First copy everything Portal keeps:

  ```bash
  cp -RL ~/.config/portal ~/portal-backup
  ```

  `-L` copies the files your links point to, not the links. It can't copy the sockets in `state/runners/`, and may say so; nothing needs them. With `XDG_CONFIG_HOME` set, copy `$XDG_CONFIG_HOME/portal` instead. If you've moved any of it with a [`PORTAL_*` variable](configuration.md#where-portal-keeps-its-files), copy that too.

  Then mend the file, if you can. Moving it away is the last resort. It starts Portal afresh, with what is running now and nothing else: Portal forgets every label and every other saved session, and within an hour or so can remove those sessions' resume hooks. A session that has saved no scrollback since it came back, having run a full-screen program ever since, comes back without any if it ends first.

  You have 30 days to go back, counted from when Portal last ran with the old file: that is how long it keeps the scrollback of sessions it has lost. Run `portal uninstall` to stop the saver, put the mended file back in place of the new one, and run `x`. Register again any resume hook that went; your copy's `hooks.json` has them.

**Portal can't start.**

- **`Portal gave up waiting for another Portal to finish starting:`** and the lock's path. Another Portal has been starting for too long. Run the command again. If it repeats, ask which process has the lock, giving the path the message ends with:

  ```bash
  lsof ~/.config/portal/state/bootstrap.lock
  ```

  Any Portal still waiting its turn is listed too, so quit those first. End the one left with `kill <pid>`; the next start finishes what it had begun. Leave every other `portal` process alone. A healthy Portal runs many: the saver, and one for each window attached to a session.
- **`Portal failed to take bootstrap.lock:`**, **`Portal failed to remove the bootstrapped latch:`**, **`Portal failed to raise the restoring flag:`** or **`Portal failed to lower the restoring flag:`**, each saying why. Portal couldn't write to its state directory. Check its permissions, and that the disk isn't full.

## The logs

Portal's logs are in `~/.config/portal/state/`, a file for each day; with `PORTAL_STATE_DIR` set, look in that directory instead. `portal.log` is today's alone. To search every day Portal has kept, name them all:

```bash
grep -h 'daemon:' \
  ~/.config/portal/state/portal.log.*
```

Every line carries a `subsystem:` prefix, so that shows what the daemon did; `restore:`, `saver:`, `hydrate:`, `spawn:` and `resolve:` are others. [Logging](configuration.md#logging) covers rotation, retention and the level, `debug` among them for full detail while you investigate.

### After a reboot

This shows what the saver did to your saved state:

```bash
grep -hE 'session dropped|drops-held' \
  ~/.config/portal/state/portal.log.*
```

- `session dropped session=<name>` names each session the saver removed because it had ended (a relabel is not a drop).
- `drops-held` means many sessions went missing within seconds of each other, as in a crash or a zmx upgrade, and the saver kept every one of them, [asleep](sessions.md#sleeping-sessions). That takes three or more, and at least half of those running. Any that went missing within seconds of one kept is kept too, on a line of its own if it was found later.

### Getting a removed command back

Whenever a resume command is removed, Portal writes it to the log. Search for it before you run `doctor --fix`, which deletes every log from before today:

```bash
grep -hE 'op=(rm|discard|left|clean-stale) hook_key=' \
  ~/.config/portal/state/portal.log.*
```

On each line, `hook_key` is the session's name and `value` the command.

- `op=discard` is a command removed because its session was killed or ended.
- `op=left` is an agent's, removed because you left the agent and its session ran on, or was snoozed; see [An agent's conversations](resume.md#an-agents-conversations).
- `op=rm` is one you removed with `xctl hook rm`.
- `op=clean-stale` is a stale hook the hourly sweep or `doctor --fix` removed.

A command replaced by a later `xctl hook set` is on the line from when it was set: search for `op=(set|modify) hook_key=`.
