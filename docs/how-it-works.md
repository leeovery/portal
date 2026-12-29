# How it works

This page explains how Portal sits on zmx: how it opens your sessions, saves them, hears the agents in them and brings them back after a reboot. It also says which sessions it keeps, and which it lets go.

```
  OPEN    x                       ──▶  the picker
          x /term                 ──▶  the one match, else the picker
          x <session | glob>      ──▶  attach, or switch inside a session
          x <path | alias | zox>  ──▶  new session at the git root

  SAVE    _portal-saver ──▶ save daemon ──▶ state/sessions.json + scrollback/
                            every 5 seconds, whatever changed

  REBOOT  first x ──▶ save daemon ──▶ eager sessions back, the rest asleep
          open one ──▶ made again ──▶ directory · scrollback · resume hook
```

- [zmx](#zmx)
- [Opening](#opening)
- [Saving](#saving)
- [Hearing agents](#hearing-agents)
- [After a restart](#after-a-restart)
- [What comes back, and what doesn't](#what-comes-back-and-what-doesnt)
- [When a folder moves](#when-a-folder-moves)
- [The zmx directory](#the-zmx-directory)
- [Agents Portal loses track of](#agents-portal-loses-track-of)

## zmx

[zmx](https://github.com/neurosnap/zmx) keeps the sessions; Portal finds, opens, saves and restores them. It needs zmx 1.0.1 or later.

- Portal talks to zmx through its socket protocol 1. zmx 1.0.0 was the first release to speak it, and Portal refuses an older one before it makes anything.
- 1.0.0 runs, but its macOS downloads don't resize a session. That is why you want 1.0.1.
- A session whose daemon speaks another protocol shows as not answering.

## Opening

- **Portal runs `zmx attach` itself** and stays running while you're attached, watching for [its own keys](sessions.md#keys-in-a-session).
- **Inside a session it switches** the terminal you typed in, so sessions never nest.
- **Opening a session takes it** from any other terminal showing it, so it is drawn for yours from the first frame. See [One terminal at a time](sessions.md#one-terminal-at-a-time).
- **Leaving lands you where you worked.** As Portal exits it writes the directory of the last session you left to a file `x` handed it. `x` then changes to it, since a program can't change its shell's directory itself.

How `x` decides what to open is in [Opening a session](sessions.md#opening-a-session).

## Saving

Portal's save daemon runs in a hidden session, `_portal-saver`. It reads zmx's sessions every 5 seconds, and writes what changed under `state/`. It saves which sessions there are and the directory each is working in. It saves their scrollback, colours and all, at most once a minute. What `state/` holds is in [Configuration](configuration.md#state).

A session running a full-screen program, such as an editor, has no scrollback to read while the program is up. The daemon saves the program's last screen instead, beside the scrollback it already has. That screen is only for the picker's [preview](picker.md#scrollback-preview) of the session while it is asleep, and goes once the program is seen closed.

A session whose screen and history come to more than 64 MB is too large to read. The scrollback already saved for it is kept but no longer updated, and the log says `capture too large`.

Saved scrollback goes with its session. Portal keeps what it has lost track of, as when a damaged `sessions.json` is moved away, for 30 days.

A raw `zmx list` shows `_portal-saver`. The picker and `xctl list` hide it.

## Hearing agents

A coding agent can report what it is doing to its terminal, in the escape sequence OSC 7501: working, asking you something, stopped by an error, done or idle. Claude Code reports. One that never does shows as [any other program](#programs-portal-cant-hear), by its name. The daemon listens to each session's output for these reports, whether or not you are attached, and keeps the latest in `state/agents.json`. [Snoozing](sessions.md#snoozing-a-session) a session asks first while its agent is working, and not once it is at rest, and [`xctl list --long`](commands.md#xctl-list) says what each is doing.

- **An agent asks first whether anyone reads its reports.** While you are attached Portal answers that itself, so it works in any terminal. The question goes no further, and the reports still reach your terminal. [`xctl start`](commands.md#xctl-start) answers it for an agent started with nobody there.
- **Portal keeps only which of those five it was, and when.** Whatever an agent says with a report is never kept, shown or logged. An agent can report on parts of its work too, such as another agent it started. Portal keeps the names of those hashed.
- **An agent already running when you upgrade from 1.1.5** is heard if it was making these reports by then. One that shows `›` is heard once you start it again.
- **A report made as the daemon is replaced isn't heard**, as in the moment after an upgrade. The session shows what its agent said before that, until it reports again.
- **The daemon is a client of every session**, and a raw `zmx list` counts it. It never leads one, types or resizes, and Portal leaves it out of what it calls attached.

### What shows

- **An agent stopped by an error shows as asking**, since it can't go on without you, until it says something else.
- **A part with a question for you shows first**, then what the agent says of itself. So a part stopped by an error doesn't show while the agent goes on.
- **An agent with a part still at work shows as working**, though it says it is done or idle itself. With no word from the agent itself, an error in any part shows first, then work.
- **An agent that says it is done shows as waiting**, since its turn has ended and the next move is yours. It shows so from then until it says something else, as it does once you reply. Portal can't tell whether you've read what it said, so opening its session, or leaving it, changes nothing.
- **An agent that has gone is doing nothing**, unless how it ended is news to you. One that was done stays waiting, and one stopped by an error goes on asking, until you open its session or leave it. Previewing it doesn't count.

### Programs Portal can't hear

Most programs report nothing. A session running one shows `›` and the program's name, such as `npm` or `vim`. The daemon reads the name from the session's processes every few seconds, and keeps it in `state/sessions.json`, so a list can be that long in naming a new one. One that has ended goes from the list at once, or in a few seconds where it ran in a shell you had started inside the session.

- **It is the outermost program in the session's foreground**, the first of a pipeline, whatever that runs in turn. A shell script is one too, by its file's name, such as `deploy.sh`, from its start to its end. A shell fed its commands, as in `curl … | bash`, shows the one it is on, or `bash` between them. With nothing there but a shell at its prompt, the session shows `$`.
- **Some go by another name.** An agent or tool that runs in Node or Python can show as `node` or `python3`.
- **What the shell does itself is no program.** A loop shows the command it is on, and shows as a shell between commands, as does a `read` you typed.
- **Only the name is kept, never the arguments**, which may hold a secret. The name of a shell's script is the one it reads.
- **A program Portal can't name shows `$`**, as one that runs as root does, such as `top` on macOS or anything under `sudo`, and so does any session Portal has yet to look at.
- **[Snoozing](sessions.md#snoozing-a-session) it asks first**, by a look of its own as you press the key.
- **An agent's own reports always win.** Once Portal has heard from it, its session shows what it says.

## After a restart

Whenever you run a command that needs your sessions, Portal checks that its save daemon is running, and starts it if it is not. After a reboot, or a logout or crash that ended the daemon too, your sessions are in the list, [asleep](sessions.md#sleeping-sessions), but for those that come back by themselves. The picker [says when they stopped](picker.md#after-a-restart).

- **Those come back in that same first step,** with nobody opening them: the ones whose [resume hook is eager](resume.md#lazy-or-eager), unless you [snoozed](sessions.md#snoozing-a-session) them. The picker shows its loading page meanwhile. An agent brought back so isn't heard until you start it again, since nobody is there to answer it as it starts.
- **Every other session comes back as you open it,** under its own name, with its scrollback replayed, colours and all. A full-screen program's saved last screen isn't put back.
- **It runs its [resume hook](resume.md)** once your terminal is attached. With none, it opens at a login shell.
- **It starts in its last working directory,** or where that is now if its [project's folder has moved](#when-a-folder-moves). If it has gone, it starts in the one it was made in, or in your home directory if that has gone too.
- **If the directory is on a disk that isn't connected,** the session [stays asleep](sessions.md#sleeping-sessions) rather than start somewhere else. Portal can tell that only in `/Volumes`, where macOS mounts disks and shares. A disk mounted anywhere else reads as gone while it is away.

## What comes back, and what doesn't

| What happens to a session | What becomes of it |
|---|---|
| You detach from it | It runs on |
| You log out, shut down or restart | It is asleep, unless its hook is [eager](resume.md#lazy-or-eager) |
| You [snooze](sessions.md#snoozing-a-session) it | It is asleep, until you open it or [start](commands.md#xctl-start) it |
| You kill it in Portal, running or asleep | It goes at once, for good, with its scrollback and resume hook |
| Its shell exits, or you `zmx kill` it | It goes the same way, about two minutes later |

There is nothing to run before you shut down.

A snooze cut short at any point loses nothing. Portal saves the scrollback and the working directory one last time, and records the session as asleep, before it ends it.

Portal waits the two minutes because a shutdown can take a while to end every session, and none of those is one you ended. Six exceptions err towards keeping it:

- **Ended just before a shutdown.** A session that ends within about two minutes of a shutdown, a restart or a logout is asleep after it.
- **Three or more sessions ending within seconds of each other,** when they are at least half of those running. The daemon takes that for a crash and keeps them all, with any that ends within seconds of one it kept. They are [asleep](sessions.md#sleeping-sessions) until you open them, and killing one ends it for good.
- **No save daemon running.** A session that ends then is asleep from the next command on.
- **Ended as a snooze goes wrong.** Portal may not be able to tell whether a session it was snoozing ended, as when the session stops answering. If it ends within about a minute, it is asleep, whatever ended it. After that it is an ordinary session again.
- **Closed as it comes back.** A session closed before Portal has put its scrollback back is asleep again.
- **Scrollback that can't be replayed.** If Portal couldn't replay a session's saved scrollback as it came back, it says where the file is kept. The session is asleep again once it ends, for as long as that file can't be replayed.

## When a folder moves

Rename a project's folder, or move it somewhere else on the same disk, and the project goes with it. It makes no difference whether you moved the folder itself or one above it, and there is nothing to run.

- **The project keeps its group and its aliases.** It takes the folder's new name, unless you gave it one of its own. A folder linked to a group stays linked.
- **Its sessions go with it.** A sleeping one starts where the folder is now, and a running one runs on. None changes its name.
- **Moved onto another project's folder, the two become one.** A name you gave comes before a folder's, and the group and name of the project already there before the other's.
- **A copy, a fresh clone or a move to another disk is a new project.** A folder that has been deleted, or put in the Trash, has gone, and so [does its project](configuration.md#projectsjson).

Portal follows a project's folder, a folder linked to a group, and either of them as one above it moves. It doesn't follow a folder you rename inside a project, nor a git worktree kept outside its repository. A session that was working in one of those starts in the folder it was made in, or in your home directory if that is the one that moved.

The save daemon looks about once a minute, but for folders on a disk in `/Volumes`, which that would keep awake. Portal looks for every folder as the picker opens, as you open a sleeping session, as you name a folder that isn't there by its path or an alias, as you start a session in one it doesn't know, as you set an alias or put a folder in a group, and at `xctl doctor --fix`.

It knows a folder by the number the disk gave it as it was made, which a move on that disk leaves alone. A disk formatted as exFAT or FAT gives none that lasts, so a folder there can't be followed. One Portal has yet to see, as in a `projects.json` you wrote by hand, has to be there at one of those looks first.

## The zmx directory

zmx keeps its sessions in one directory, and Portal uses the same one, the first of these that is set:

1. `ZMX_DIR`
2. `$XDG_RUNTIME_DIR/zmx`
3. `$TMPDIR/zmx-<uid>`
4. `/tmp/zmx-<uid>`

**A state directory belongs to one zmx directory.** The first time Portal starts against it, it records the zmx directory in use in `state/zmx-dir`. Run Portal with another `ZMX_DIR` against that state and it stops, naming both, before it saves or restores anything. Run it with the recorded `ZMX_DIR`, or give it a state of its own with `PORTAL_STATE_DIR`.

**A zmx directory has one save daemon.** If another state directory's runs there already, Portal leaves it and its state alone, and stops with:

```
The _portal-saver running in this zmx directory saves Portal's state in <other>, not this Portal's state in <this>. Run it with PORTAL_STATE_DIR=<other>, or give it a zmx directory of its own with ZMX_DIR. If the state in <other> is gone, end its saver with zmx kill _portal-saver.
```

## Agents Portal loses track of

An agent that ends while another program has its terminal, or on another machine, may leave its mark behind. These say when, and what clears it.

### More than one program in a session

**Sharing the terminal.** Portal can't tell an agent from a program that has the terminal with it, as in `agent | tee log`, or a script that starts a helper beside it. What the agent said counts until they have all ended, or run on in the background, so its mark can outlast it. Snoozing the session asks first, whatever the agent said. With more than 16 programs at once, only that the agent is waiting, or met an error, shows, and only until you open the session or leave it.

**Suspended with `Ctrl+Z`.** The agent keeps what it said. Run another meanwhile, and the session shows what that one says. The first agent's mark is back once you bring it back with `fg`, or once the second has gone. If the second had ended its turn or met an error, that can still show over it until you open the session or leave it.

**In the background, with `bg`.** The agent may be at work whatever it said last, so snoozing its session asks first. What it says there may not show until it has the terminal back and says it again.

### Over ssh or in a container

Portal sees the `ssh`, or the container's command, never the agent itself. So an agent that ends there without saying so can go on showing as asking, waiting or working. Opening its session doesn't clear that; leaving ssh or the container does.

Start another agent there, and what it reports of itself replaces what the first said of itself. Two things a part of the first said last until you leave, unless a report clears them:

- a question it was asking still shows;
- work it was doing still shows as working once the new agent is waiting or idle, and still makes a snooze ask first.
