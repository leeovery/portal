# The README's demos

Records the animated clips and stills in the project README, `art/*.webp`, by playing scripted
scenarios through the real picker, or running the fixtures the golden frames draw:
`cmd/capturetool --scenario` and `--fixture`, the visual capture harness's tool. It draws the real
picker with every seam faked and never runs the `portal` binary, so nothing needs a container, and
it's safe to record beside a live Portal: [testdata/vhs/README.md](../testdata/vhs/README.md) says
what's faked.

Every tape draws the picker in `tokyo-night`, capturetool's `--theme`, in a terminal of Tokyo
Night's own colours, its `Set Theme`; the themes clip previews the other built-ins as it goes.

```bash
demo/record.sh                        # every tape: record it, then make its art
demo/record.sh portal-agents loading  # the tapes named
```

## What's recorded

| Tape | Scenario or fixture | Size | Art |
|---|---|---|---|
| `portal-agents` | `portal-agents` | 120 × 40 | `art/portal-agents.webp`, `.mp4`: the README's lead: agents at work, one that begins to ask something, previewed, opened and answered, then seen to finish from the list; and a restart, which leaves every session asleep, and its conversation opened again and carried on |
| `portal-tour` | `portal-tour` | 120 × 40 | `art/portal-tour.webp`, `.mp4`: the tour: the list by state and by group, one group shown alone, then by most recent and by name, the preview beside it, a session snoozed, found and opened again, and one started from the card |
| `themes` | `themes` | 120 × 40 | `art/themes.webp`, `.mp4`: the theme panel, previewing each built-in over the sessions, from tokyo-night and back |
| `loading` | `loading` | 120 × 40 | `art/loading.webp`, a still: the loading page, 2 of 3 eager sessions brought back |
| `sessions-by-group` | fixture `sessions-by-group` | 108 × 44 | `art/sessions-by-group.webp`, a still: the sessions by group |
| `preview` | fixture `preview-beside-tablet` | 108 × 44 | `art/preview.webp`, a still: the screen of a session asking something, beside the list |
| `help-modal` | fixture `sessions-help` | 120 × 40 | `art/help-modal.webp`, a still: the keys, over the sessions |
| `edit-project` | fixture `project-card` | 108 × 44 | `art/edit-project.webp`, a still: a project's card, its name, aliases and group |
| `filtering` | fixture `sessions-finding` | 108 × 44 | `art/filtering.webp`, a still: the sessions found as a term is typed, those asleep among them |
| `new-session` | fixture `new-session` | 108 × 44 | `art/new-session.webp`, a still: the card that starts a session, listing the folder it was opened from and then the projects |
| `theme-panel` | fixture `theme-panel-open` | 120 × 40 | `art/theme-panel.webp`, a still: the theme panel over the sessions, its cursor on tokyo-night |

A tape's art is named after it. `record.sh`'s `stills` list says which tapes are stills: every
tape that runs a fixture, and `loading`, which stops its scenario at 1.35 seconds. A
fixture's still types the fixture's keys while hidden, so its last frame is the one the golden frame
draws.

## The scenarios

A scenario, in `internal/capture/scenarios.go`, is a fixture's world and its cues: what the
bootstrap streams to the loading page, each step at its offset in seconds from the start, and the
moment the restore lands. It may also have sessions whose agents go on by themselves, and a restart
part way:

- **`portal-agents`**, in `internal/capture/portal_agents.go`: eighteen sessions, one or more in
  every state, named as Portal names them, with a label on a few. The one highlighted, `api-Hq8sWd`,
  asks something at 2.5s. Once answered it makes its edit 0.8s on, begins its tests 0.9s after that,
  and is done 3.3s after that. The Mac restarts at 15s, and a new terminal opens at 15.5. The same
  sessions are all asleep when Portal is run in it, 1.3s after the bootstrap begins.
- **`loading`**, forty sessions as a restart leaves them, all asleep, and three servers whose
  resume hooks are eager. zmx is checked at 0.25s; the saver's steps come at 0.5, 0.65 and 0.8; the
  three come back at 0.9, 1.2 and 1.5, 2 of 3 from 1.2 as the loading frame draws it; the restore is
  done at 1.6 and the latch written at 1.7; and the bootstrap completes at 1.8. The lister lists no
  session before then and every one after.
- **`portal-tour`**, forty sessions in the groups harbour, lumen, orchard and personal, opened by
  state, so `s` steps through every order.
- **`themes`**, the tour's world, with a theme source whose rows keep each built-in's own palette,
  so the panel previews each one as its cursor reaches it.

```go
checks(0.25),                // zmx checked
saverStep(0.5, 2),           // the first of the steps the loading page shows as starting the saver
restores(0.9, 0.3, 3),       // three sessions brought back, one every 0.3s from 0.9
completes(loadingCompletes), // the bootstrap complete, at 1.8: the picker lands on the sessions
```

A session whose agent goes on by itself has a script (`internal/capture/script.go`), a list of
beats. Each beat has what the agent is doing and the screen the session shows. It comes a time after
the beat before it, or as a key is pressed in the session. The list, the preview and the opened
session all read the one script, so they always agree. What follows a key is timed from that key, so
one that lands a little late in a recording cuts nothing short.

```go
{after: offset(2.5), mark: agents.Asking, screen: asks},       // it asks something, 2.5s in
{on: "enter", mark: agents.Working, screen: isAnswered},       // answered, whenever that is
{after: offset(0.8), mark: agents.Working, screen: hasEdited}, // its edit lands 0.8s after that
```

A `restart` cuts to black at its moment, whatever is on the screen, then shows a new terminal.
`Enter` there begins the act after it: a picker of its own, with its own world, bootstrap and scripts,
its cues counted from that key.

A scenario's sessions change as the keys change them (`internal/capture/played.go`): one snoozed is
asleep, one opened is awake, and one started is on the list. Opening one shows a screen of the
scenario's own where Portal would attach: the session's scrollback, then what its resume command
prints if it was asleep, or its script's screen. `Alt+D` there goes back to the picker, on that
session, and `Ctrl+C` ends the play. The preview is open in the next picker if it was left open, as
in Portal.

A session brought back shows its saved scrollback, then whatever its resume command prints. Portal
never prints the command itself, so a script's screens don't either.

A scenario's world leaves every spawn, detector, runner and hydrating seam nil, as a fixture does,
and every persister but the preview's, which is kept in memory. So nothing it plays reaches a
terminal window, a session or a file, and nothing is ever written. The preview reads each session's
scrollback from the scenario's histories, or its script: a coding agent's or a shell's, naming no
tool and nothing personal.

The picker runs as it does live. `Scenario.Model` builds the world first, then reads the clock, so
a cue at 1.5 seconds plays 1.5 seconds after the capture tool builds the model. That is a little
before the program's first screen, which the tape's zero waits for, so a recording's cues land a
little early against its clock (see the quarter-second rule below). The picker's own timers, such
as the loading page's minimum time on screen, run in real time beside the cues. The scenario plays
the same way every time: what it shows is set by its cues and the keys pressed. In the tests the
same model plays on `testing/synctest`'s virtual clock, so a scenario's seconds pass in no time,
with no clock seam added to `internal/tui`.

Each key pressed is shown for a moment as a keycap in the top gutter row, right-aligned to the
gutter's inset, so a reader sees what was typed: the capture tool draws them, not the picker. A cap
shows for 1.5 seconds after the last key, the latest four at most, each named as Portal's footer
names keys (`⏎ ␣ ↑ ↓ ← → ^↑ ^↓ shift-tab`), bold, in the canvas colour on the theme's `accent.key`.
They follow the theme the screen shows, the theme panel's previews included, and are drawn in
reverse video under `NO_COLOR`. They never widen the row or touch the page under it. A
sentence typed to an agent shows none, since its screen shows the sentence.

Each tape runs the capture tool under `TZ=UTC`, so the art never depends on the recording machine's
zone.

The keys are the tape's, timed to the cues: each tape's comment says which, and each scenario's
comment names the keys its cues are timed against. The themes walk, for one: `t` at 1s opens the
panel on tokyo-night, fifth of the six; `↑` every 0.8s from 2s, four times, to gitlab-dark-grey;
`↓` every 0.8s from 5.2s, five times, to tokyo-night-day; and `esc` at 9.6s, back to tokyo-night.
It never presses `Enter`, which would commit the theme.

## How a tape becomes art

`record.sh` builds the capture tool into `demo/out/` (never `portal`), and for each tape removes
`demo/out/<name>/`, runs the tape through vhs, checks it wrote frames newer than its start, and
hands them to `finalize.sh`, which makes the art:

- **The frames, not a video.** vhs writes every frame it shows to `demo/out/<name>/`, a layer of
  text and one of the cursor, exactly as the terminal drew them. A video's compression shifts every
  pixel a little from frame to frame, which an animated WebP then stores whole; from the frames
  themselves it stores only what changed, losslessly.
- **The art.** The cursor's layer goes over the text's, in a 24 px margin of the screen's own
  canvas, read from each frame's top-right pixel so it follows the theme panel's previews. A clip
  becomes a lossless animated WebP, which GitHub shows inline, at the tapes' 30 frames a second, and
  an H.264 MP4 of the same frames; a still becomes a lossless WebP of its last frame.
- **The size.** A cell is 10 × 22 px
  ([the calibrated settings](../testdata/vhs/README.md#the-calibrated-settings)), so a 120 × 40 tape is 1276 × 940
  with its margin. The README shows the clips at 840 px and the stills at 430, so a high-density
  screen draws them sharp.
- **The colours** are the themes' own: nothing is graded.

`demo/out/` is never committed: `art/` is. `record.sh` removes only the folder of each tape it
records, so what else `demo/out/` holds stays.

## The tape test

`go test ./internal/capture` plays every tape in `demo/` as it's recorded. `tape_test.go` parses the
tapes themselves, so a tape and its test can't drift: a strict subset of vhs's language (comments,
`Output`, the header's `Set`s, `Hide` and `Show`, `Type`, `Sleep`, the named keys with a count,
`Shift+Tab`, `Ctrl+<letter>`, `Alt+<letter>` and `Wait+Screen`), anything else refused. The clock starts at the
first `Wait+Screen`, so a `Sleep` before it takes no time on the program's clock, and each key typed
takes the tape's typing speed, 50 ms where it sets none. No key follows an `Escape` within the
terminal reader's escape timeout (ultraviolet's `DefaultEscTimeout`, 50 ms), where it could be read
with the `Escape` as one key, alt and the key: the tapes give it a 200 ms beat.

`tapes_test.go` holds each tape, in `held`, to what it launches and what its screen shows at
checkpoints: text it says, text it no longer says, a golden frame whose text it is, or the built-in
it's drawn in, at a moment into its play, and as its last `Show` ends, which is a still's art. Each
tape plays under `testing/synctest` at its header's grid, its keys pressed at their times. A
fixture's still is held to its golden frame's text. The tests also hold every tape to the header,
its grid to the size its program draws, and its `Set Theme` to the theme's canvas, text and
selection; to running nothing but `demo/out/capturetool`, so never `portal` or zmx; to naming
a scenario or fixture that exists; and to quitting its program while hidden, so no frame shows a
quit and nothing it types reaches the shell. `record.sh` lists stills only of tapes there are.

**The quarter-second rule.** No checkpoint sits within a quarter second of anything that changes
the screen: a key, a cue, the restore, a script's beat, a restart, or a run of keycaps fading. A recording starts its clock when
vhs sees the program's first screen, a little after the program's own, and its keys land a little
late, so a screen checked closer than that could be recorded either side of the change. A tape whose
art has to sit closer, by design, is listed in `tightCheckpoints` with its window and why: `loading`,
whose 2 of 3 shows only from the 2nd session back, at 1.2s, to the 3rd, at 1.5s. A test holds its
screen the same throughout the window, and an entry whose tape no longer sits close to a change
fails, to be deleted.

Change a cue's moment and the tape's sleeps follow it, or the tape test fails.

## Setting up

Set vhs up, JetBrains Mono with it, as
[testdata/vhs/README.md](../testdata/vhs/README.md#setting-up) says. The art also needs `webp`:

```bash
brew install webp
```

vhs records a tape's frames into a directory of its own under `$TMPDIR`, then moves it to the tape's
`Output`. Where `$TMPDIR` is on another volume than the repository, the move fails without a word,
and no frames come: `record.sh` gives vhs a `TMPDIR` in `demo/out` for that, and fails a tape that
leaves no frames newer than its start.

An agent runs `record.sh` with the sandbox off, as it runs vhs:
[Gotcha 1](../testdata/vhs/README.md#gotcha-1-the-sandbox) says why.
