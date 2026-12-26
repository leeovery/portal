# How it works

This page explains how Portal sits on zmx: how it opens sessions, how it saves them, how it brings them back after a reboot, which sessions it keeps and which it lets go, and how a state directory is tied to one zmx directory.

```
  OPEN    x                       ──▶  the picker
          x /term                 ──▶  search: one sure match attaches, else the picker
          x <session | glob>      ──▶  attach, or switch inside a session
          x <path | alias | zox>  ──▶  new session at the git root

  SAVE    _portal-saver ──▶ save daemon ──▶ state/sessions.json + scrollback/
                            every 5 seconds, whatever changed

  REBOOT  first x ──▶ start the saver ──▶ every session asleep, in the list
          open one ──▶ made again ──▶ cwd · scrollback · resume hook
```

- [zmx](#zmx)
- [Opening](#opening)
- [Saving](#saving)
- [Hearing agents](#hearing-agents)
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

A session running a full-screen program, such as an editor, has no scrollback to read while the program is up. The daemon saves the program's last screen instead, beside the scrollback it already has. That screen is only for the picker's [preview](picker.md#scrollback-preview) of the session while it is asleep, and goes once the program is seen closed.

A session whose screen and history come to more than 64 MB is too large to read. The scrollback already saved for it is kept but no longer updated, and the log says `capture too large`.

Saved scrollback goes with its session. Portal keeps what it has lost track of, as when a damaged `sessions.json` is moved away, for 30 days.

`_portal-saver` is a session you didn't make. It hosts the daemon, and shows in a raw `zmx list`; the picker and `xctl list` hide it.

## Hearing agents

A coding agent can report what it is doing to its terminal, in the escape sequence OSC 7501: working, asking you something, stopped by an error, done or idle. The daemon listens to each session's output for these reports, whether or not you are attached, and keeps the latest in `state/agents.json`. [Snoozing](sessions.md#snoozing-a-session) a session asks first while its agent is working, and [`xctl list --long`](commands.md#xctl-list) says what each is doing.

- **An agent asks first whether anyone reads its reports.** While you are attached Portal answers that itself, so it works in any terminal. The question goes no further, and the reports still reach your terminal. [`xctl start`](commands.md#xctl-start) answers it for an agent started with nobody there.
- **Portal keeps only which of those it was, and when.** Whatever an agent says with a report is never kept, shown or logged. An agent can report on parts of its work too, and Portal keeps their names hashed.
- **An agent stopped by an error shows as asking**, since it can't go on without you, until it says something else.
- **A part with a question for you shows first**, then what the agent says of itself: a part stopped by an error doesn't show while the agent goes on. With no word from the agent itself, the part that most needs you shows.
- **An agent that has gone is doing nothing**, unless how it ended is news to you: one that finished stays finished, and one stopped by an error goes on asking, until you open its session or leave it. Previewing it doesn't count. Each time it says it is done, or stopped by an error, that is news again.
- **An agent that shares the terminal** with another program, as in `agent | tee log` or a script that starts a helper beside it, can't be told from it. What it says counts until they have all ended or run on in the background, so its mark can outlast it. Among more than 16 programs at once, Portal can't tell at all: only that the agent has finished, or met an error, shows.
- **An agent you suspend with `Ctrl+Z`** keeps what it said. Run another meanwhile, and the session shows what that one says. The first agent's mark is back once you bring it back with `fg`, or once the second has gone, though a finish or an error of the second's that you haven't seen can still show over it.
- **An agent you put in the background with `bg`** may be at work whatever it said last, so snoozing its session asks first. What it says there may not show until it has the terminal back and says it again.
- **Over ssh or in a container**, Portal sees the `ssh` or the container's command, never the agent itself. So an agent that ends there without saying so can go on showing as asking or working, and opening its session doesn't clear that. It clears once you leave ssh or the container. An agent started there since replaces what the first said of itself once it reports for itself, but not a question that a part of the first was asking: that shows until you leave, unless a report clears it. In the same way, a part of the first left working makes a snooze ask until you leave.
- **A report made as the daemon is replaced isn't heard**, as in the moment after an upgrade. The session shows what its agent said before that, until it reports again.
- **An agent already running when you upgrade** is heard once you start it again.
- **The daemon is a client of every session**, and a raw `zmx list` counts it. It never leads one, types or resizes, and Portal leaves it out of what it calls attached.

## Bootstrap and restoration

Whenever you run a command that needs your sessions, Portal checks that its save daemon is running and brings it back if it is not. Sessions a reboot ended, or a logout or crash that ended the saver with them, are then [asleep](sessions.md#sleeping-sessions): in the list, with nothing of them running, until you open them. The picker says when that was, and [which of them were running](picker.md#after-a-restart).

- An opened session comes back under its own name, in its last working directory, with its scrollback (including ANSI colour) replayed. A full-screen program's saved last screen isn't put back in the session. If the last working directory has gone, the session starts in the one it was made in, or failing that your home directory.
- A directory on a disk that isn't connected hasn't gone, so its session [stays asleep](sessions.md#sleeping-sessions) rather than start somewhere else. Portal can tell that only in `/Volumes`, where macOS mounts disks and shares: one mounted anywhere else reads as gone while it is away.
- One with a [resume hook](resume.md) then runs its command, once your terminal is attached. Any other opens at a login shell.
- A session whose hook's mode resolves `eager` is brought back in that same first step, without being opened, unless you [snoozed](sessions.md#snoozing-a-session) it; see [Lazy or eager](resume.md#lazy-or-eager).
- While that step runs, the picker shows its loading page.

## What comes back, and what doesn't

A session you [snooze](sessions.md#snoozing-a-session) comes back when you open it or [start](commands.md#xctl-start) it. Portal saves its scrollback and the directory it is working in one last time, and records it as asleep before it ends it, so a snooze cut short at any point loses nothing: the session is still running, or it is asleep.

A kill in Portal is final at once. Killing a session with `k` in the picker, `Alt+Q` inside it or `xctl kill` removes its saved state, scrollback and resume hook for good, and killing a sleeping session, with `k` or `xctl kill`, discards it the same way.

A session ended outside Portal, by `zmx kill` or by exiting its program, goes the same way once the save daemon has seen it gone for about two minutes. It waits that long because a shutdown can take a while to end every session, and none of those is one you ended. Six exceptions err towards keeping it:

- **Ended just before a shutdown.** A session that ends within about two minutes of the save daemon stopping, as at a shutdown, a reboot or a logout, is asleep after it.
- **Three or more sessions ending within seconds of each other,** when they are at least half of those running. The daemon takes that for a crash and keeps them all, with any that ends within seconds of one it kept. They are [asleep](sessions.md#sleeping-sessions) until you open them, and killing one ends it for good.
- **No save daemon running.** A session that ends then is asleep from the next command on.
- **Ended as a snooze goes wrong.** When Portal can't tell whether a session it was snoozing ended, as when the session stops answering, one that ends within about a minute is asleep, whatever ended it. After that a session still running is an ordinary one again.
- **Closed as it comes back.** A session closed before Portal has put its scrollback back is asleep again.
- **Scrollback that can't be replayed.** A session whose saved scrollback Portal couldn't replay as it came back (it says where the file is kept) is asleep again once it ends, for as long as that file can't be replayed.

Detaching, logging out and shutting down or rebooting the machine all leave your sessions restorable, with nothing to run first.

## The zmx directory

zmx keeps its sessions in the directory `ZMX_DIR` names (unset, `$XDG_RUNTIME_DIR/zmx`, else `zmx-<uid>` under `$TMPDIR`, or under `/tmp` with that unset too), and Portal uses the same one.

A state directory belongs to one zmx directory: the first time Portal starts against it, it records the zmx directory in use in `state/zmx-dir`. A Portal run with another `ZMX_DIR` against that state stops before it records, saves or restores anything, naming both directories: run it with the recorded `ZMX_DIR`, or give it a state of its own with `PORTAL_STATE_DIR`.

A state directory whose zmx directory is already served by another state directory's `_portal-saver` is refused too, sending that saver nothing and changing nothing in its state, and Portal stops with:

```
The _portal-saver running in this zmx directory saves Portal's state in <other>, not this Portal's state in <this>. Run it with PORTAL_STATE_DIR=<other>, or give it a zmx directory of its own with ZMX_DIR. If the state in <other> is gone, end its saver with zmx kill _portal-saver.
```
