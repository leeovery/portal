# How it works

This page explains how Portal sits on zmx: how it opens sessions, how it saves them, how it brings them back after a reboot, which sessions it keeps and which it lets go, and how a state directory is tied to one zmx directory.

```
  OPEN    x                       ──▶  the picker
          x /term                 ──▶  search: one match attaches, more open the picker
          x <session | glob>      ──▶  attach, or switch inside a session
          x <path | alias | zox>  ──▶  new session at the git root

  SAVE    _portal-saver ──▶ save daemon ──▶ state/sessions.json + scrollback/
                            every 5 seconds, whatever changed

  REBOOT  first x ──▶ start the saver ──▶ rebuild sessions ─┬─▶ cwd · scrollback
                                                            └─▶ resume hooks wait on a panel
```

- [zmx](#zmx)
- [Opening](#opening)
- [Saving](#saving)
- [Bootstrap and restoration](#bootstrap-and-restoration)
- [What comes back, and what doesn't](#what-comes-back-and-what-doesnt)
- [The zmx directory](#the-zmx-directory)

## zmx

[zmx](https://github.com/neurosnap/zmx) keeps the sessions; Portal finds, opens, saves and restores them. It talks to zmx through zmx's socket protocol 1, and needs zmx 1.0.1 or later. 1.0.0 was the first release to speak protocol 1, but its macOS downloads don't resize a session.

- Portal refuses a zmx older than 1.0.0 before it makes anything.
- It lists a session whose daemon speaks another protocol as not answering.

## Opening

- **Portal runs `zmx attach` itself** and stays running while you're attached, watching for [its own keys](sessions.md#keys-in-a-session).
- **Inside a session it switches** the terminal you typed in, so sessions never nest.
- **Opening a session takes it** from any other terminal showing it, so it is drawn for yours from the first frame. See [One terminal at a time](sessions.md#one-terminal-at-a-time).
- **Leaving lands you where you worked.** As Portal exits it writes the directory of the last session it left, read then, to a file `x` handed it, and `x` changes to it once Portal has gone, as a program can't change its shell's directory itself.

How `x` decides what to open is in [Opening a session](sessions.md#opening-a-session).

## Saving

A daemon in a hidden `_portal-saver` session reads zmx's sessions every 5 seconds and writes what changed under `state/`: the sessions there are, each one's working directory and, at most once a minute, its ANSI scrollback. What `state/` holds is in [Configuration](configuration.md#state).

A session running a full-screen program, such as an editor, has no scrollback to read while the program is up. The daemon saves the program's last screen instead, beside the scrollback it already has. That screen is only for the picker's [preview](picker.md#scrollback-preview) of the session while it waits to resume, and goes once the program is seen closed.

A session whose screen and history come to more than 64 MB is too large to read. The scrollback already saved for it is kept but no longer updated, and the log says `capture too large`.

Saved scrollback goes with its session. Portal keeps what it has lost track of, as when a damaged `sessions.json` is moved away, for 30 days.

`_portal-saver` is a session you didn't make. It hosts the daemon, and shows in a raw `zmx list`; the picker and `xctl list` hide it.

## Bootstrap and restoration

Whenever you run a command that needs your sessions, Portal checks that its save daemon is running and brings it back if it is not. In the same step it re-creates the saved sessions that are not live: after a reboot every one, and after a logout or crash that ended your sessions along with the saver, those too.

- Each comes back under its own name, in its last working directory, with its scrollback (including ANSI colour) replayed. A full-screen program's saved last screen isn't put back in the session. If the last working directory has gone, the session starts in the one it was made in, or failing that your home directory.
- Each carrying a [resume hook](resume.md) comes back holding the resume panel, which runs the command when you answer it, or, when the hook's mode resolves `eager`, fires the command outright; see [Lazy or eager](resume.md#lazy-or-eager).
- While that runs, the picker shows its loading page.

## What comes back, and what doesn't

A kill in Portal is final at once. Killing a session with `k` in the picker, `Alt+Q` inside it or `xctl kill` removes its saved state, scrollback and resume hook for good, and `xctl kill` on a saved session that isn't running discards it the same way.

A session ended outside Portal, by `zmx kill` or by exiting its program, goes the same way once the save daemon has seen it gone for about two minutes. It waits that long because a shutdown can take a while to end every session, and none of those is one you ended. Five exceptions err towards keeping it:

- **Ended just before a shutdown.** A session that ends within about two minutes of the save daemon stopping, as at a shutdown, a reboot or a logout, comes back once.
- **Three or more sessions ending within seconds of each other,** when they are at least half of those running. The daemon takes that for a crash and keeps them all, with any that ends within seconds of one it kept. `xctl doctor` lists them as [kept sessions](sessions.md#kept-sessions), `x <name>` brings one back, and the next restore brings back the rest: after a reboot or an upgrade of Portal, or the next time the save daemon has to be started. `xctl kill <name>` ends one for good.
- **No save daemon running.** A session that ends then comes back with the next command.
- **Closed mid-restore.** A restored session closed before Portal finished restoring it comes back within the same start, or failing that at the next restore.
- **Scrollback that can't be replayed.** A restored session whose saved scrollback Portal couldn't replay (it says where the file is kept) is kept even once it ends, and comes back at every restore for as long as that file can't be replayed.

Detaching, logging out and shutting down or rebooting the machine all leave your sessions restorable, with nothing to run first.

## The zmx directory

zmx keeps its sessions in the directory `ZMX_DIR` names (unset, `$XDG_RUNTIME_DIR/zmx`, else `zmx-<uid>` under `$TMPDIR`, or under `/tmp` with that unset too), and Portal uses the same one.

A state directory belongs to one zmx directory: the first time Portal starts against it, it records the zmx directory in use in `state/zmx-dir`. A Portal run with another `ZMX_DIR` against that state stops before it records, saves or restores anything, naming both directories: run it with the recorded `ZMX_DIR`, or give it a state of its own with `PORTAL_STATE_DIR`.

A state directory whose zmx directory is already served by another state directory's `_portal-saver` is refused too, sending that saver nothing and changing nothing in its state, and Portal stops with:

```
The _portal-saver running in this zmx directory saves Portal's state in <other>, not this Portal's state in <this>. Run it with PORTAL_STATE_DIR=<other>, or give it a zmx directory of its own with ZMX_DIR. If the state in <other> is gone, end its saver with zmx kill _portal-saver.
```
