# CLAUDE.md

Guidance for agents working in this repository. The code is the source of truth for how things work; this file holds what the code won't tell you quickly: how to build and test without damaging the developer's machine, where things live, and the invariants that look removable but aren't. Most mechanisms carry doc comments and source guards that explain and enforce their own rules — read those at the named site before changing one.

## Build & Test

```bash
go build -o portal .                        # build binary
go test ./...                               # unit lane: fast, hermetic
scripts/integration-lane                    # integration lane: real zmx + daemons + built binaries; go test -tags integration -p 1 -timeout 30m over the packages that hold one, flags passed on (-count=1)
go test ./cmd -run TestOpenCommand_PathArgument_SkipsTUI   # single unit test
go test -tags integration ./cmd -run TestPortalBinaryZmxMissing   # single integration test
golangci-lint run                           # lint (config sets the integration tag, so tagged files are covered)
scripts/zmx-build [ref]                     # build the zmx commit pinned in scripts/zmx-commit (or a tag, branch or commit) into .cache/zmx/<commit>/zmx; the zmx integration tests need the pinned one
```

- **Lane rule.** Any test that *builds* a `portal` binary, spawns a `portal state daemon`, execs a built `portal` binary or runs a real zmx (`zmxtest.New`) carries `//go:build integration`. Build `portal` in a test only through `portalbintest.Build`, which builds with `-tags integration` and so compiles in the daemon-pgrep sandbox; never hand-roll `go build`. It builds once per test process and hard-links that one file into each test's directory, so never write to it, and the package's `TestMain` runs its tests through `portalbintest.Run`.
- **`scripts/integration-lane` names its packages**, those holding an integration-tagged test: the rest would only run the unit lane over again. `internal/portalbintest` fails when a package gains its first and the script doesn't name it, or loses its last.
- **`-p 1` is load-bearing.** Daemon-timing suites flake when packages run in parallel on one machine.
- **`-timeout 30m` too.** `./cmd` alone takes about 10 minutes under load, and a package timeout kills the test binary before its cleanups run, leaking `zmxtest` daemons and the portal processes under them.
- **No `t.Parallel()`.** `cmd` injects mocks through package-level mutable state. Stage `*Deps` structs with the `withXDeps(t, …)` helpers and function-var seams with `withFuncSeam(t, &seam, fn)` (both in `cmd/testhelpers_test.go`, both self-restoring). `cmd/seam_guard_test.go` fails any test that assigns a seam directly.
- **No real names in Go source**, tests and comments included: `internal/sourceguardtest`'s guard fails on the names it lists (as digests) and on a `/Users/` or `/home/` path whose user isn't one it lists as invented.
- `golangci-lint` cannot see files gated `//go:build !integration`. There is no code generation.
- **CI is one weekly zmx check** (`.github/workflows/zmx-check.yml`, macOS, Mondays and by hand); nothing else runs there, lint included. zmx is a Homebrew dependency that upgrades freely, so it runs every test that runs a real zmx against the build zmx publishes for its latest release and against zmx's main. `zmxtest.Binary`, which `New` calls, fails a test the workflow doesn't run, naming the line it needs. In `cmd`, `internal/portaltest`, `internal/restore` and `internal/vtcapture`, such a test's name ends in `AgainstZmx`. The workflow is parsed strictly, and a `go test` line the parse can't judge fails every zmx test: the workflow's header and `internal/zmxtest/weeklycheck.go` say what one may hold. A failed run is the alert; it posts nothing. Locally, `PORTAL_TEST_ZMX_BINARY=<absolute path to an executable named zmx>` runs the tests on another build.

### Visual capture harness

`cmd/capturetool` is a separate offline program (not a `portal` subcommand) that renders a named deterministic TUI fixture through `tui.Build` with the backend and every remaining seam faked (`internal/capture`, test-only, so the production binary never links it). It is the only way to see a visual change before release — a scratch build of Portal disturbs the running daemon and touches real state.

```bash
go run ./cmd/capturetool --fixture <name> [--theme <slug|path>]          # live view; capture.FixtureNames() lists fixtures
go run ./cmd/capturetool --fixture <name> --print [--ansi] [--size WxH]  # its frame once, as text or in colour
go run ./cmd/capturetool --frames testdata/vhs/frames [names…]           # regenerate golden frames (all without names)
go run ./cmd/capturetool --scenario <name> [--theme <slug|path>]         # play a demo scenario full screen, in real time; capture.ScenarioNames()
vhs testdata/vhs/<tape>                                                 # re-capture a still
demo/record.sh [names…]                                                 # record the README's art/ from demo/*.tape (all without names)
```

- **Golden frames.** `testdata/vhs/frames/` keeps a `.txt`/`.ansi` pair per fixture, the contrast swatch included, drawn in `tokyo-night` at the size in the stem (`sessions-flat-120x40`). `internal/capture`'s frame tests hold every fixture to its frame cell for cell: glyph (wide ones too), colours (palette ones too), bold, reversed and hyperlink. They also check each fixture draws the same twice.
- **The terminal background.** An unpainted cell shows whatever background the screen sets. The picker fixtures and the swatch set their canvas with OSC 11, so there it counts as the canvas. Colourless fixtures set none, so there it matches only an unpainted cell.
- **Regenerating.** A change that alters a screen regenerates its frames with `--frames` in the same change. Never edit a frame by hand; an unintended frame change is a regression to fix, not a frame to rewrite. A new fixture keeps a frame from the start.
- **Nothing personal, nothing from the environment.** Fixture data is invented: no real project or person names. Fixtures pin their home directory through `tui.Deps.Home`, so no frame reads `$HOME`, and the capture tests refuse to run with wide East Asian widths (`capture.RunNarrow`).
- **Size sweeps.** `internal/capture`'s sweeps draw every fixture but the contrast swatch at the owner's 8 sizes (`ownersSizes`), and one per page kind across the full grid (`sweptFully`), holding each to fit, chrome, cursor, cut-name and paging rules and to no panic at any width or key. `knownBreaks` lists the excused breaks with why; a listed break that no longer breaks fails until its entry is deleted.
- **Demos.** `demo/*.tape` run capturetool's scenarios and fixtures in-process with every seam faked, never the real `portal` binary, so recording is safe beside a live Portal. The tape test parses the tapes and plays them on a virtual clock. vhs needs the sandbox off. See `demo/README.md`.
- **Scaffolding.** `testdata/vhs/*.tape` and `*.png` are written while work is in progress and deleted after sign-off. A design's exports go in `testdata/vhs/reference/` while it is being built, with invented names in them, and move to `.ledger/history/design-reference/` once it lands. Nothing in Go points at them, so a cleanup must not take them for orphans. Retention table: `testdata/vhs/README.md`.
- **Fixtures are permanent.** The swap-and-diff completeness guard covers whatever `internal/capture` declares. Deleting a fixture fails on its frame and its `capturedStates()` entry; take those out too and coverage shrinks with nothing to say so.
- **A new standalone surface** (one that isn't a picker fixture, as the contrast swatch isn't) must be in `capture.StandaloneNames()`, which the guards read, and needs a place in `drawings()` (`frames.go`) and capturetool's `resolveProgram`.

## Test safety — ABSOLUTE INVARIANT

**A test must never mutate or affect the real system:** not the filesystem outside its temp dirs, not the developer's zmx sessions, not any process it did not spawn. Tests run on the developer's machine, where their live sessions, `_portal-saver` and `portal state daemon` are always running. All five boundaries are mandatory:

1. **Filesystem/state.** Any test that runs `portal state daemon` — directly or via `portal open`/bootstrap — calls `portaltest.IsolateStateForTest(t)` and sets the returned env on every subprocess (`cmd.Env = env`). It scrubs `HOME`/`XDG_CONFIG_HOME`, points every per-file and per-dir `PORTAL_*` path into a scratch config, poisons `ZMX_DIR` (item 4), drops `ZMX_SESSION`, `ZMX_SESSION_PREFIX`, `TMUX` and `TMUX_PANE`, enables the pgrep sandbox (in integration builds alone, item 3), and registers a fingerprint-diff cleanup. The fingerprint is defence in depth, not a substitute: it walks the state dir under the scrubbed `HOME`, so it catches a process that took the scrub and still resolved the default path, not one that escaped the scrub.
2. **Command bodies.** A test that Executes a real Cobra command body inherits its production wiring, which reaches the developer's real sessions, saver and processes, so stage every seam the body touches: the backend (`withBackendDeps`), the bootstrap (`withBootstrapDeps`; an empty `BootstrapDeps{}` owes none) and any other `*Deps`. `cmd`'s `TestMain` makes every missed injection fail loudly: it poisons `ZMX_DIR` and every `PORTAL_*` path, and makes `bootstrapExe`, `signalProcess`, `osExit`, doctor's zmx check (`doctorZmx`) and the terminal adapters panic. A test asserting inside/outside-a-session behaviour stages it (`backendtest.Fake.SetCurrent`, or `ZMX_SESSION` with `t.Setenv`), never inheriting it. *(Incident: an uninjected command body killed the developer's live `_portal-saver` and unregistered their global hooks on every `go test ./cmd`.)*
3. **Processes.** The daemon is identified machine-wide by argv (`state.PortalDaemonArgvPattern`) and `ucomm`, so file isolation does not make a test daemon distinguishable from the real one. In integration builds, once `IsolateStateForTest` enables it, a default-deny sandbox (`internal/state/pgrep_sandbox.go`) has `state.PgrepPortalDaemons` surface only test-registered daemons, and reaches test-spawned binaries through `state.SandboxRegistryEnv` (`PORTAL_TEST_SANDBOX_REGISTRY`), a file of test-owned state dirs. **The unit lane has no sandbox at all**: there `PgrepPortalDaemons` returns the developer's daemon, `IsolateStateForTest` or not. So a test that runs the orphan sweep, `PgrepPortalDaemons` or any `pgrep`/`pkill`/broad signal on the machine's real processes is integration-tagged and has `IsolateStateForTest` active; a unit test fakes the process list and the signal. A test signals only a process it started, through `proctest`, or a zmx daemon `zmxtest` proves its own (item 4); `zmxtest`'s `Signal`, `Daemon`, `StopDaemon` and `Attach` refuse a Backend on any zmx dir `New` didn't make in this process. *(Incident: a global-pgrep sweep test repeatedly SIGKILLed the developer's live daemon.)*
4. **zmx.** Only per-test directories from `zmxtest.New` (`/tmp/zx-*`), never the developer's `ZMX_DIR`, which their shell exports. Every package whose tests run zmx has a `TestMain` that sets `ZMX_DIR=zmxtest.PoisonedDir` and unsets `ZMX_SESSION` and `ZMX_SESSION_PREFIX`, and every package whose tests exec a portal binary hands it the same through `IsolateStateForTest`'s env. The poison sits under `/dev/null`, so a missed injection fails loudly with ENOTDIR rather than listing no sessions; a subprocess that needs sessions appends its own `ZMX_DIR` (last wins); `zmxtest.New` fails, not skips, without the pinned build (or the one `PORTAL_TEST_ZMX_BINARY` names) or the poison. A test never signals a zmx daemon it didn't start: teardown proves ownership by `ZMX_DIR=<dir>` in the process's environment, or in an ancestor's (macOS hides a platform binary's environment, `/bin/sh`'s included), re-proves it before each signal, and fails when it can't read processes. A chain ending at pid 1, a read error or a repeat proves nothing, so a reparented orphan leaks rather than risk a wrong kill. By hand, prefix every `zmx` command with a scratch `ZMX_DIR=`. A session's shell is a login shell, so macOS's `path_helper` puts `/opt/homebrew/bin` ahead of the pinned build's directory: a line a test types into a session that runs zmx (a `portal` included) sets `PATH` itself, or it runs the developer's installed zmx.
5. **Terminal windows.** A test never asks the developer's terminal for a window. Detection walks a test's own ancestry to that terminal whatever the environment says, so every package whose tests link `internal/spawn` calls `spawn.PoisonAdaptersForTest` in its `TestMain` (guarded; `cmd` and `spawn` also scrub `spawn.IdentityVars`), making every adapter panic. A `spawn` test whose adapter runs only programs of its own lifts it with `realAdapterExec(t)`. Integration builds, the portal binaries tests build among them, run an adapter program only from a directory named in `spawn.AdapterSandboxEnv` (`internal/spawn/adapter_sandbox.go`): an integration test opens windows through a `terminals.json` recipe (`withRecipeTerminal`) whose script, in a directory it registers, hands it the command.

The pgrep and adapter sandboxes, the boot time one (`state.BootTimeEnv`, `PORTAL_TEST_BOOT_TIME`: a test can't reboot, so it names when the boot began) and the duration one (`state.SandboxDuration`) are compiled into integration builds alone; a production build reads none of their variables. The duration one lets a test name a shorter wait than a real saver's or restore's own: the drop's 2 minutes (`saver.DropAfterEnv`, `PORTAL_TEST_DROP_AFTER`), the 5 s between polls (`saver.PollEveryEnv`, `PORTAL_TEST_POLL_EVERY`) and restore's 15 s of retries (`restore.RetryBudgetEnv`, `PORTAL_TEST_RETRY_BUDGET`). One test keeps the real pace of the polls (`TestDaemonFlushesThroughAShutdownAgainstZmx`) and one of the retries (`TestBootstrapKeepsWhatItCouldNotRestoreAgainstZmx`); no integration test waits out the drop's.

For a daemon in a test, use `portaltest.StartSaverDaemon` (integration-tagged): it runs `IsolateStateForTest`, the teardown guard and `zmxtest.New` in that order, starts `_portal-saver` running the built binary with only the isolation's env and the logging variables the test has set (`zmxtest.WithEnv`), and stops it through proved signals; `portaltest.NewSaverDir` is the same directory and state with no saver, for a test that brings the saver up itself. Reap any subprocess a test spawns with `portaltest.RegisterSubprocessCleanup` (SIGKILL + Wait + reap — on macOS an unreaped subprocess holds state-dir fds past cleanup). Fixtures whose sessions can host writers at teardown also call `portaltest.RegisterStateDirTeardownGuard(t, stateDir)`, after `IsolateStateForTest` and before `zmxtest.New`. Integration tests that set `PORTAL_LOG_LEVEL` assert it propagated with `portaltest.AssertLogLevelResolved`.

### Cleaning up after a test run (human-invoked; never from a test)

Test runs leak `zmxtest` daemons with the portal processes under them, and an agent faking CPU load can orphan `yes`/busy loops to PID 1. Leaked load manufactures timing flakes and gets them blamed on the code under test, so sweep after a session that ran the integration lane, and before trusting any timing result while the load average is far above core count. The developer's own sessions, saver and daemon must never be touched.

Test zmx dirs are `/tmp/zx-*`; unit-test fake daemons use them too, but start no processes. Some tests keep other dirs in `/tmp`, short for the sockets' 103-byte limit, and remove them at cleanup, so only a run cut short leaves them: `/tmp/ps-*` and `/tmp/rr-*`, state dirs of tests whose runners register, and `/tmp/pd-*`, a state dir or a zmx dir only the test binary itself uses. Any portal process behind one carries its test's `ZMX_DIR=/tmp/zx-…`, so the listing below finds it.

1. List bound processes with `ps -x -ww -E -o pid=,command= | grep -F "ZMX_DIR=/tmp/zx-"`, and treat the developer's own (`ZMX_DIR=$HOME/.local/state/zmx`) as protected.
2. For each leaked zmx dir run `ZMX_DIR=<that dir> <zmx> kill '*'` with `$(scripts/zmx-build)`, never without the prefix.
3. Re-check each remaining pid's `ZMX_DIR` right before a SIGTERM, and SIGKILL stragglers.
4. Remove the dirs, then confirm the developer's sockets and daemons are unchanged.

For load generators, match the exact command (`ps -eo ppid,command | awk '$1==1 && $2=="yes"'`), never `pkill -f yes`. Better not to create them; if load is needed, bound it (`timeout 60 yes`).

## Architecture

Cobra CLI + Bubble Tea v2 TUI + Lipgloss v2, over zmx (see `.ledger/specs/built/zmx-backend.md`). `main.go` → `cmd/root.go` → subcommands. A line Cobra refuses, which is any error before `PersistentPreRunE` has checked the required flags, is a `*UsageError` (`Execute`) and exits 2. Past that check, `PersistentPreRunE` runs:
1. the `sessions.json` stop, refusing a version 1 (the tmux version's, pointing at README's "Coming from the tmux version"), corrupt or newer index, which the daemon refuses to start on too (every command but those in `stateCheckExempt`);
2. for the exempt commands that write state (`exemptStateWriters`: `hook set`, `hook rm`, `rename`), the check that the state dir belongs to this zmx dir (`refuseOtherZmxDir`), recording nothing;
3. the `bootstrapExempt` check, where a match anywhere in the parent chain exempts;
4. for `open`, the zmx binary lookup;
5. `bootstrapFor`, which runs the bootstrap a command owes (see Server bootstrap).

Commands reach zmx through `cmd/backend.go` (`withBackendDeps` in tests; `userSessions` hides `_` names). Across the module, only `cmd/state_daemon.go` (the idle-tick sweep) and `cmd/doctor.go` (the count, and `--fix`'s prune) may reach `hooksweep` or `(*hooks.Store).CleanStale` (guarded).

**zmx versions.** Portal supports zmx's releases alone, and judges one by the protocol its daemons speak (`zmx.ProtocolVersion`). `zmx.FirstRelease`, 1.0.0, is only the floor below which a zmx is refused by its version line. Users are told 1.0.1 or later (`neededZmx`, README, docs), since 1.0.0's macOS downloads don't resize a session.

### Commands

- **`open`** (`cmd/open.go`; the `x` shell function from `portal init`) — the main entry. A bare positional runs the resolution chain: exact session → asleep session → glob → path → alias → zoxide. It creates or attaches. `-s/-p/-a/-z` pin one domain and hard-fail on a miss; `-f` opens the picker pre-filtered; no args opens the picker.
  - A positional starting with `/` and holding no further `/` is the **search form** (`resolver.IsSearchSigil`, `cmd/open_search.go`): never resolved, composes with nothing.
  - An **asleep** session is one saved but not running (`restore.Kept`, the one rule of it). It is brought back under `bootstrap.lock`, judged again there, then attached (`cmd/open_kept.go`), its command waiting for that attach (see Sleeping sessions). A glob matches running and asleep sessions alike.
  - Two or more targets, or a glob that may expand to two, run the multi-target burst (`cmd/open_burst*.go`), as the picker's `m` does. The hidden `--ack` marks a window a burst spawned: it resolves its one target exactly and never bursts again.
  - The hidden `--cwd-file` is the `x` function's: Portal writes there, as it exits, the directory of the last session it left, and the function `cd`s to it (`cmd/open_cwdfile.go`, `cmd/init.go`).
- **`doctor [--fix]`** (`cmd/doctor.go`, `doctor_saver.go`, `doctor_theme.go`) — read-only health catalog with a scriptable exit code: 0 iff no check fails; info lines, not-evaluable lines and the theme advisories never fail it. It must start nothing, make nothing and heal nothing on the read-only path; the one exception is the one-shot move of an old macOS config file, which resolving its path makes (see Config paths). `--fix` prunes stale hooks through the daemon's sweep, prunes stale projects and deletes every log from before today, whatever `PORTAL_LOG_RETENTION_DAYS` says, then re-diagnoses. It repairs nothing where the state dir's `zmx-dir` record names another zmx dir or can't be read, or the saver is another state dir's (`fixRefusal`), since its prune would judge the shared `hooks.json` against a scratch state.
- **`uninstall`** — stops the saver under `saver.lock` and nothing more: it starts nothing, touches no other file, and keeps the latch.
- **`hook set/rm/list`** (`cmd/hooks.go`; `hooks` is a permanent silent alias) — see Resume hooks. `hook list` is a machine interface: tab-separated key, event, command, location, mode. Never add columns before the existing ones, or header/footer lines.
- **`current`** prints the current session's label (its name when it has none); outside a session it prints nothing and exits 1. **`rename <text>`** sets that label; empty text resets it.
- `list` (running sessions, then asleep ones), `kill` (an asleep session is discarded; Portal's own `_` sessions are no session found), `alias`, `theme export`, `version`, `init`, and the hidden `state` subcommands (`daemon`, `hydrate`, and `resume-recover`, the last step of an older build's resume panel).

**Connecting to a session.** `attachConnector` (`cmd/open_attach.go`) runs `zmx attach` through `internal/runner` on a pty Portal owns, watching for the keys `prefs.json` binds. It loops: a detach, the kill or snooze key, or another terminal taking the session opens the picker again and attaches its pick; a switch attaches the session it names; any other end exits with the child's code. The rules:
- **Order.** The session is told its work directory (`cmd/open_workdir.go`), then taken from every other terminal (`cmd/open_take.go`), then attached. zmx sizes a session and draws its first frame for its leader alone, so the take's lock is held until this attach's client leads.
- **A take** never kills a session or types into it, and never takes a `_` session. One that fails is logged and the attach goes ahead, unless it found the session gone: `zmx attach` would make a new one of that name.
- **The kill key never kills from inside the session, nor the snooze key snoozes.** The runner reports that it was asked, and the picker opens on the kill prompt for that session, or snoozes it. The runner has detached by then, so its own terminal is out of the way.
- **A snooze holds the session's take lock** until the session has ended: an attach that got between its read of the session and its end would make a new one of that name. So `takeLockWait` covers a snooze's `Hold`, and a snooze waits a few seconds for an open. An open that waited one out finds its session gone, judges it again as kept, and brings it back (`attachConnector.attach`).
- **A runner whose output shows a switch is unsure of its session** for the rest of the attach, since zmx, or a zmx nested inside, may have moved it. It reports no drop, and before it asks for a kill or a snooze, or takes a request that relies on its session it confirms through the backend, afresh each time (`runner.Config.Confirm`).
- **Inside a session** Portal nests nothing: it asks the leading client's runner to switch, or execs `zmx attach`, which zmx routes to the leader. If the session it was typed in doesn't answer, the open fails rather than nest.
- **An exec runs no defers.** What an attach owes on its way out (the ack, the cwd file, the log's hand-off line) is written just before one.
- **A reopened picker never bootstraps** (`reopenPicker`).

### Packages

What each holds, and what a caller must know. The mechanics are in each package's doc comments.

| Package | Role |
|---|---|
| `backend` | The session backend interface in Portal's terms, and its errors. `Backend` holds every capability a caller needs, so none reaches the driver by type assertion. `Held` is the one rule of whether a terminal holds a session; `AskAgain` is the second ask of a session whose Create read back no creation. A Kill that never left Portal is `ErrKillUnsent`, and can't land later; any other that failed still may. |
| `backend/zmx` | The zmx driver: zmx's socket protocol for everything but creating and attaching, which run the binary, against the build pinned in `scripts/zmx-commit`. A session is ended by `Kill` over the socket; `KillByCLI`, zmx's own kill, and `EndDaemon`, a signal to the one process proved its daemon, are for daemons of another protocol. A Create whose session speaks another protocol ends it by `KillByCLI` alone, never a signal, which could reach a session Portal didn't make. Compare zmx dirs with `CanonicalDir`, never as strings. A conn sends one frame, never two: a daemon of another framing could read a second as keystrokes into the session's shell. |
| `state` | The state dir's paths; the daemon's lock, pid and identity (`IdentifyDaemon`, `PgrepPortalDaemons`); the flags (`restoring`; per-session `hydrating`; `snoozing`, which lapses a minute after it was last raised; and `resume-pending`, which only an older build raised); the `bootstrapped` latch; the `zmx-dir` record; `bootstrap.lock`; the one claim rule (`ClaimRule`); and `Forget`, which removes what a dropped entry owned. |
| `saver` | One poll of the saver's cycle (`Poll`) and the shutdown's `Flush`: claims, drops and captures, and the last capture of a session being snoozed (`CaptureLast`). See Saving. |
| `saverhost` | The lifecycle of `_portal-saver`: ensure (`Ensurer.EnsureSaver`), stop (`Host.Stop`, `StopOr`) and proof (`Prove`). No two judge, stop or create the saver at once: every run holds `saver.lock`. Nothing is signalled until its argv and environment prove it this backend's and this state dir's saver, read again just before each signal; a proof that fails sends nothing. |
| `snooze` | The one way Portal puts a live session to sleep (`Snoozer.Snooze`): the picker's, and the sweep's and the resume chain's of a session on an older build's panel, recorded as a stop. Its package comment and Saving say what the order of its steps protects. Its `Hold` bounds how long it holds the take lock. |
| `restore` | Makes saved sessions again: at bootstrap those whose resume command is eager, but for one a snooze put to sleep, and any other on demand (`BringBack`). `Kept` is the one rule of what is asleep, and `RunsHelper` is the one test of a session running its helper. Never raise a session's `hydrating` flag unless a lookup has just found no session under its name: raised on a live one, it keeps the saver off it for good. |
| `sessionindex` | `sessions.json` version 2, keyed by session name. Members it doesn't model are kept through every rewrite. `Claim` judges a claimer by a `Rule`, which only `state.ClaimRule` builds; `Remove`, `Restored`, `Owe`, `Hydrated` and `Sleep` consult no rule, and `Wake` only whether a snooze's kill may still land: each is called only from its named callers (both guarded). Forget what a write dropped in `UpdateThen`'s landed step, under the same lock. |
| `commitlock` | `commit.lock`, which every writer of `sessions.json` holds. It imports no Portal package but `fileutil`, so `sessionindex` can take it. |
| `runner` | The attach runner: `zmx attach` on a pty, private descriptions of the user's terminal, one teardown. It never kills. |
| `runnerreg` | The runner registry, `state/runners/`: each attached runner's entry and control socket, the versioned request protocol, and `takes/`. An entry goes only once its runner is proved gone; a refusal or no answer is no proof. An attach takes requests only until it decides to end (`runner.Config.Ending`), since a stalled terminal can hold its teardown without limit. `ReadOnly` removes nothing, for doctor. |
| `runnertoken` | Below the registry, so a caller that only reads a leader links no runner: `Var` (`PORTAL_ATTACH`, the token in a runner's zmx client) and `ReadLeader`. A guard keeps `runner` and `creack/pty` out of `spawn`, `tui` and `capturetool`. |
| `attachkeys` | The attach key config (`prefs.json` `keys`) and the matcher that finds bound keys in a read. |
| `session` | Session creation (git root → project → `{project}-{nanoid}` name, after the project's stored name → backend `Create`), the shell wrapper for a command, and `GroupingDir`. |
| `resolver` | The resolution chain and the search-form vocabulary. Log-free (guarded); `cmd/open.go` logs its decisions. |
| `spawn` | Multi-window spawn: terminal detection, adapters, argv composition, the `state/spawn-acks/` ack channel, the burster. |
| `tui` | Bubble Tea model, Modern Vivid rendering, grouping, theme slide-over. |
| `theme` | The closed 19-token colour vocabulary and the `.theme` loader; built-ins are embedded `.theme` files parsed by the same loader as drop-ins. |
| `project` | `projects.json` store, directory-anchored tags, `CanonicalDirKey` / `Index`. A file that doesn't decode is `ErrMalformed` to every read, so no write replaces it, and a mint goes on without it. |
| `prefs` | `prefs.json` leaf store (grouping mode, theme keys, `resume_mode`, `keys`). |
| `hooks` | `hooks.json` store with its `hooks.json.lock` sidecar and the staleness rule, `StaleKeys`. |
| `hookinput` | A resume command filled in from the JSON a program's hook is handed, each `{name}` quoted for the shell. It knows no program and none of their members. |
| `hookowner` | Whose resume command it is, judged from the process table: the lineage above a hook, whether it may replace the command stored, whether its program was left, and the folder that program works in. `LeftIn` and `WorkDirIn` ask of one session by name. See Resume hooks. |
| `hooksweep` | The hook-staleness cycle the daemon runs hourly on idle ticks and doctor counts, with its closed stand-down reasons. |
| `log` | Sole owner of logging (see Logging). |
| `xdg` | Config path resolution, per-file identity (`ConfigFileID`, `ConfigDirID`), and `Variables`, every variable a Portal path resolves from. |
| `fileutil` | `AtomicWrite`, the temp-file-and-rename writer every store uses (`AtomicWrite0600` for a file only its owner reads), and `LockWithin`, the bounded flock behind `commit.lock`, `hooks.json.lock`, `bootstrap.lock` and `saver.lock`, each caller wrapping its own sentinel. |
| `alias`, `storelog`, `warning` | Small shared pieces. `alias` reads its file again before each write and changes only the alias's own line. |
| `proctable` | This user's processes from the kernel: argv, environment, parent, start time, terminal, working directory, and whether it runs a shell. A pid is reused, so compare start times too. Darwin only; the module has no cgo. |
| `bootid` | The kernel's current boot: its id, and when it began, read against the wall clock. |
| `devversion` | A dev build's version, which names the build, so the latch and the saver's version check see a rebuild as an upgrade. `Unidentified` names no build, so nothing may match on it. |
| `vtcapture` | The one reader of zmx's History capture. A `Blank` capture counts as none. Stdlib-only. |
| `nanoid`, `shellquote`, `resumemode` | Stdlib-only leaf vocabularies shared by packages that must not import each other; a guard pins each one's dependency set. |
| `capture`, `portaltest`, `portalbintest`, `hookstest`, `logtest`, `harnesstest`, `sourceguardtest`, `spawntest`, `themetest`, `backendtest`, `zmxtest`, `proctest` | Test-only — production code must not import them. They are `sourceguardtest.TestOnlyPackages`, which a guard keeps out of the portal binary in both lanes; a new one joins that list. |

### Test helpers

Use the shared helper before writing a local one:

- **`logtest.Sink`** — captured log records. Query with `sink.Records()` and chain `Matching(component, msg)`, `WithMessage`, `AtExactLevel`, `AtOrAboveLevel`, ending in `.Only(t, desc)`. Don't add combined query methods. `AssertRecord` and `AssertWriteFailure` cover audit-trail lines.
- **`harnesstest`** — `TestingT`/`Recorder` to drive a fatal helper's own failure path; `PollUntil`; `AwaitProgress` for progress-based waits (use it for daemon lifecycle rather than wall-clock deadlines).
- **`sourceguardtest`** — source-guard primitives (`RepoSources`, `PackageGoFiles`, `ParseSources`, `ForEachFuncCall`, `PackageDeps`/`AssertDepsWithin` with `Lanes`, and `TypeChecker` for a rule that needs types). A guard must fail when it scans nothing.
- **`proctest`** — the only route to signal a process a test started: `Start` holds an `exec.Cmd` unreaped and watches its exit without reaping; `Signal`, `Watch` and `SignalGroup` prove the target is the test's own first (a group only while its leader is held).
- **`backendtest`** — the fake `backend.Backend` and `Contract`, the behaviour table the fake and the zmx driver both pass. Pin backend behaviour in `Contract`, not in one implementation's tests, so the fake can't drift.
- **`hookstest`** — the only route to seed keys and staged `hooks.json` files (`StageStore`, `HooksPath`, sidecar-lock fixtures).
- **`themetest`** — built-in accessors and `.theme` fixture authoring. **`spawntest`** — adapter and ack fakes.

### Config paths

Files (`projects.json`, `aliases`, `hooks.json`, `prefs.json`, `terminals.json`) resolve per-file env var → `$XDG_CONFIG_HOME/portal/` → `~/.config/portal/` through `xdg.ConfigFilePath`, with a one-shot move from the old macOS `~/Library/Application Support/portal/` that never overwrites. Directories (`state/` via `PORTAL_STATE_DIR`, `themes/` via `PORTAL_THEMES_DIR`) resolve through `xdg.ConfigDirPath` with no migration; nothing creates the themes dir, whose absence is the common case. A relative value of any of these variables, `XDG_CONFIG_HOME` included, is made absolute against the cwd of the process resolving it (`xdg.Absolute`), and `main.go` rewrites the process env so (`xdg.AbsoluteEnv`) before anything resolves, so every process Portal starts (the saver's daemon runs in the state dir, a session in its own) inherits one meaning. Nothing else reads these variables.

`cmd/config.go`'s `loadPrefsStore` owns the one-shot `appearance` → theme translation. `loadPrefsStoreNoMigrate` is the non-migrating read used by `doctor`, each attach's key read and restore's read of what is eager. Keep it inert: anything added to it runs on doctor's read-only path, at every attach and at every bootstrap.

### Logging

All logging goes through `internal/log`. Bind once per package (`var logger = log.For("<component>")`) and log with slog attrs.

- **Closed taxonomy.** Component names, attr keys and levels are spec-governed. Never invent a component or attr key at a call site; `internal/log`'s component guard holds the closed set of names. Production default level is INFO.
- `main.go` calls `log.Init` first, after only `xdg.AbsoluteEnv` (see Config paths), and owns the single `os.Exit`. Bare `os.Exit` elsewhere in the `portal` binary is prohibited (guarded; capturetool, a binary of its own, has one). `cmd`'s `osExit` seam is the one sanctioned exception, serving the hydrate helper's exec-failure path and the daemon's self-eject, and each call pairs itself with `log.Close`.
- **Lifecycle markers.** The `process:` markers (`start`, `exit`, `exec`, `panic`) bypass the level filter. `start` carries the resolved level (`resolved`, `source`, `raw`), and `exit` a failed command's `error`. `current`, `hook list`, `init`, `completion` and `__complete` hold theirs (`holdsMarkers`), since status lines and shells run them thousands of times a day: they write them only on a panic or a failure that says something, so never for an exit code that answers alone (`cmd.IsSilentExitError`), as `current`'s outside a session does.
- No discard-backed `*slog.Logger` outside `internal/log` — use `log.Discard`/`log.OrDiscard`. A guard enforces this in test files too. `internal/log` must not import `internal/state`; `internal/prefs` must not import `internal/log`.
- Store mutations log from the store method (the chokepoint), not the caller. A cycle emits one INFO summary, with per-item detail at DEBUG.
- The `theme` component records where a theme is *used*, never where one is diagnosed: `doctor`, `theme export` and `capturetool` load through `theme.NewSilentLoader()`.
- Env: `PORTAL_LOG_LEVEL`, `PORTAL_LOG_ROTATE_SIZE`, `PORTAL_LOG_RETENTION_DAYS`. `portal.log` is a symlink to the current day's live file, an overflow segment (`portal.log.<date>.N`) once the day passes the size cap, and every writer goes on with the file it names.

### Server bootstrap

`cmd/bootstrap`'s Orchestrator runs six steps, wired in `cmd/bootstrap_wiring.go`. The order is load-bearing, and each step's comment in `cmd/bootstrap/bootstrap.go` says why:

1. **CheckZmx** — the zmx on PATH runs and is no release older than `zmx.FirstRelease`. Then the state dir is claimed for the zmx dir Portal runs against (its `zmx-dir` record, `cmd/bootstrap/zmx_dir.go`). A state dir that belongs to another zmx dir, or a zmx dir whose saver is another state dir's, is refused here, before anything changes.
2. **RemoveLatch** — the `bootstrapped` latch goes before the first change, so a pass cut short anywhere leaves none and the next command finishes the work. A `restoring` flag left up is lowered here.
3. **Sweep** — orphan daemons are SIGKILLed, each proved this state's saver daemon first; then stale `hydrating` flags and lapsed `snoozing` ones are lowered, and each session still on an older build's resume panel, proved so by its child's argv, is put to sleep (`cmd/bootstrap/panel_sweep.go`) and recorded as stopped, for step 5 to bring back if its resume command is eager.
4. **EnsureSaver** — a saver found is judged by its protocol before anything is made. With none, every entry not live is marked owed (see Saving) before any saver can commit; then one is made, and judged.
5. **Restore** — makes the sessions whose resume command is eager, leaving every other asleep. It raises `restoring` just before its first create, and lowers it once it returns.
6. **WriteLatch** — last, and never after a fatal.

- **Restore runs only on a saver judged to speak Portal's protocol**, so Portal creates no session on a zmx it hasn't proved it speaks. A saver that gives no answer, as one an older zmx left running across an upgrade doesn't, is kept and sent nothing: the restore is left unfinished and every command bootstraps again until it ends. A saver of another protocol is ended, unless it is proved another state dir's, which is sent nothing.
- **An asleep session leaves nothing unfinished**: the restore ends once every eager entry is made, and the latch is written with the rest still owed. With `hooks.json` unreadable every session is left asleep.
- **A pass that leaves the restore unfinished, or a saver that may still run another version's daemon, writes no latch**, so the next command bootstraps again. One that can't read `sessions.json` is unfinished, and starts no saver where none ran: over entries never marked owed, it would drop them once the file could be read again.
- **Fatal** are any failure of steps 1 and 2, raising or lowering `restoring`, a saver Portal can't use that it made or can't end, a saver proved another state dir's, a `bootstrap.lock` it can't take, and a create refused as an unsupported protocol, which fails a warm mint and the picker's alike (`createFatal` in `cmd/root.go`). Everything else logs WARN and surfaces a warning.
- **`restoring` means only that restore's creates are in flight.** The saver and the hook sweep stand down under it. It owes no bootstrap; a missing latch does.

**The gate** (`bootstrap.Gate`). A command outside `bootstrapExempt` owes the bootstrap when the latch isn't this boot's and this binary's, the `zmx-dir` record doesn't name this zmx dir, or `_portal-saver` isn't running the process `daemon.pid` names. There is no lighter repair of a missing saver: it went with the sessions it watched, and only the full bootstrap marks them owed and brings the eager ones back. The warm path every command takes is four small reads, the latch, the record, one `Session` read of the saver and `daemon.pid`: no lock, no process table, no other backend call. Keep it so.

**Locks.** `bootstrap.lock` is taken before `saver.lock`, never after, and `commit.lock` before `hooks.json.lock`. Whatever must not race a restore takes `bootstrap.lock` through `holdBootstrapLock` and judges again once it holds it, as a bootstrap, `open` of a kept session and `kill` of a session not running do. How long each lock is waited for is summed from its holder's longest run (`cmd/bootstrap/locked.go`, `internal/saverhost/lock.go`, `takeLockWait` in `cmd/open_take.go`): a new wait or backend call under one joins its sum.

The saver and every restored session run `bootstrapExe`, the absolute path of Portal's own binary; restore refuses one not named `portal`, so no test binary ever runs in a restored session. Never resolve that path's symlink: `bootstrapExe`'s comment says why.

**Cold-path flip.** When a bootstrap is owed and the launch is a picker (`shouldRunConcurrentBootstrap`, `isTUIPath`), the bootstrap runs behind the picker's loading page and streams its progress (`cmd/bootstrap_progress.go`; labels in `internal/tui/loading_progress.go`, the restore's shown only once it takes an eager session up). A fatal becomes an in-TUI error frame and a non-zero exit; warnings become a post-load notice band, which stays until Esc, cut to leave the page its rows and footer (`stayingBandRows`), and is written to stderr at teardown unless it was dismissed whole. A pick made before it finishes is held and minted on completion. A picker quit meanwhile cancels the bootstrap and waits for it to unwind, so `restoring` comes down. A CLI command runs an owed bootstrap synchronously.

**The daemon** (`cmd/state_daemon.go`) ticks every second: self-supervision first, the saver's poll every 5 s, project cleanup and the hook sweep hourly.
- It ejects itself, with no flush, once three reads running have found `_portal-saver` gone or on another process, a read that got no answer neither counting nor resetting, and leaves `daemon.pid` stale on purpose.
- `daemon.lock` is held until the process exits.
- Its first SIGTERM or SIGHUP begins the final flush, which only `shutdownBound` ends. A second signal ends nothing: every shutdown sends one, as zmx answers the system's SIGTERM by hanging its session up.
- A shutdown, or a `zmx kill` of `_portal-saver`, gives the daemon about 0.5 s. So the flush asks each session on its own, a few at a time, never through one listing, which waits for one that doesn't answer, and names each file as it writes it. Portal's own stops SIGTERM the daemon and wait (`saverhost.TermWait`) before they kill the session.

## Invariants

These encode incidents and data-loss traps. Most have a source guard.

### Session names and labels

- Session names are zmx's and never change, since zmx has no rename; `session.SanitiseProjectName` and the driver's name check keep generated ones valid.
- Labels take any printable text: `sessionindex.ErrLabelUnprintable` carries the refusal wording `portal rename` and the picker's `r` both show, mirrored in `docs/sessions.md`'s Labels section, so change both together.

### Saving

The rule: a session the user kills never comes back. Detach, reboot, and a logout or crash that ends every zmx daemon with the saver leave everything asleep, with no Portal shutdown step.

- `internal/saver` is the cycle: every decision on the index as read under `commit.lock`, and every write of `sessions.json` under it. A poll does nothing while `restoring` is raised or can't be read, nor when the listing fails, so a failed listing never reads as no sessions.
- **Drops** (`internal/saver/drop.go`, `vanish.go`). An entry is dropped only once its session is missing from two listings at least 2 minutes apart: a shutdown ends sessions one by one and can stall part way, and the saver, still running, must take none of them for the user's close. An entry from before this boot, one recording no creation, and one owed a restore are never dropped. The `hydrating` flag plays no part: a flag stuck up must not turn the user's close into a resurrection. When at least three droppable entries, and at least half of them, could have gone within 10 s of each other, the saver takes it for a crash and marks them owed instead, and with them any that could have gone within 10 s of one it marked. A session went at some moment between the last listing that showed it and the first that didn't, which a slow poll puts far apart: never judge by when a listing first missed it. The 10 s stays far shorter than the drop's wait: closing several sessions within 2 minutes is ordinary use. A drop takes what the entry owned with it (`state.Forget`), in the same `commit.lock` hold.
- **Owed.** The bootstrap marks owed every entry not live when it finds no saver: that saver ended with the sessions, so none saw them end. The saver marks a mass vanish's (see Drops). Restore leaves owed every entry it makes, and so does a claim adopting one while its session is flagged `hydrating`. While that flag is raised, only the hydrate helper's claim, once its replay is done (`Index.Hydrated`), repays the entry; with it down, a claim that finds the session live does too, but for one recorded as left asleep (see Snoozing). Repay it sooner and a helper that dies, or a logout followed by one failed restore, loses the session. A claim that would repay one asks the session first: one put to sleep since the listing must stay owed.
- **Sleeping sessions.** Asleep is `restore.Kept`'s rule and nothing else: an entry owed, or from before the boot, that isn't live. Neither is ever dropped, so a session sleeps through any number of boots and saver restarts. Never write a second rule for it, nor a state that says it: the entry's `asleep` says since when, and whether a snooze put it to sleep or a stop did.
- **Snoozing** (`internal/snooze`). Ending a session looks like the user's close, so the order holds: the `snoozing` flag, the last capture, the entry marked owed and snoozed, the kill, the flag lowered.
  - A snooze that died, or whose kill may still land, leaves the session live and marked. No claim repays an entry recorded as left asleep, by a snooze or by a stop, and nothing captures its session, flag up or down: only a poll that finds the session live once the flag is down takes the mark off (`settleAsleep`), asking the session first. Repay it sooner and a kill landing late reads as the user's close, and loses it.
  - The flag lapses, so a snooze that died can't keep the saver off a live session for good.
  - A kill known never to have left takes the mark off at once; any other failure leaves it to that poll.
  - One that fails once its picker has closed is told by the next picker, or on stderr as Portal exits (`cmd/snooze_untold.go`).
  - Nothing but an open undoes a snooze: a bootstrap, which an upgrade owes with no restart, leaves one asleep however eager its resume command.
  - A capture under way as a snooze begins never lands over the snooze's: both write one file, so the saver looks at the flag and the entry again as the last thing before its rename (`overtaken`).
  - A snooze takes the resume command with it only when its program had already gone, and then at once: the poll's 2 minutes are for a shutdown, and nobody snoozes in one. The removal comes before the mark, and the directory follows whether it was made: with the command gone the session comes back where its shell is now, and with one that stays, where `WorkDirIn` says. Beside the wrong one a resume command runs in a place its agent never was, and once the session is made again nothing removes it.
  - The session of an older build's resume panel goes the same way but is recorded as stopped, before its kill like any: a restart stopped it, so an eager resume command brings it back.
  - A snooze never claims: a session the index holds no entry for is refused, since a kill may have just removed it, and what it captured goes as a poll's does.
- **Names.** No writer of `sessions.json` records an entry under a name the backend's Create refuses, or one with no creation: restore could never make the first again, and no drop could remove the second. `Claim` refuses both.
- **Scrollback** (`internal/saver/scrollback.go`). Never captured from a session flagged `hydrating`, since its screen may be a replay half done; the helper lowers the flag only once its replay has settled. Nor from one being snoozed, but by the snooze itself, whose capture is the last word. A capture of the alternate screen never touches the saved transcript: it goes to the entry's `screen_file`, which is for the preview alone and which restore never reads. A poll that finds the session back on its main screen clears it; a flush never does. A blank capture saves nothing and clears nothing.
- **A file no entry names** (`discard` and `clean` in `scrollback.go`). A kill removes only what the entry names, so each write of the index, a poll's a shutdown cuts short among them, removes the files it leaves unnamed: those an entry named until then, and those it captured of a session flagged since, or whose entry has gone or changed creation since the captures began. Any other waits until 30 days after an entry last named it, whatever its session's entry names now: the index may have lost it, and it may be the only one there is. Only a running saver renews that time, so a saver's first look renews a file past its 30 days rather than remove it. Each poll names a running session's own files again, whichever saver wrote them.
- **A transcript the helper can't replay is kept**: `hydrating` stays raised, so nothing captures over it, and the entry keeps naming it. The cost is that the session isn't captured again until it ends and the next bootstrap's sweep lowers the flag.
- **Cwd.** Each poll reads the directory a session's work runs in from its processes and records it, as a snooze does a last time, and restore starts the session there, a Claude worktree say, rather than where it was made (`startDir`). Whose directory it is, and when the recorded one stands, is under Resume hooks.

### Resume hooks

- **A hook key is the zmx session's name.** `hook set` keys by `$ZMX_SESSION`, which never changes; nothing is stamped. The hydrate helper looks the hook up by the `--session` name in its argv, and fires nothing when `$ZMX_SESSION` names another session.
- **A hook goes with its session.** `state.Forget` removes it on kill, drop or replace, and the daemon's hourly sweep is the backstop: `hooks.StaleKeys` reaps a key naming neither a session the backend lists (answering or not) nor an entry in `sessions.json`. `hooks.json` belongs to no state dir or zmx dir, so a scratch one of either beside the real file would lose every hook in it. So the sweep, and doctor with it, stands down when nothing is listed or saved, when any read it judges by fails, during a restore, and when three keys or more that are at least half the file would go at once (`internal/hooksweep/sweep.go`). Portal's own `_` sessions are left out of the listing it judges by: the sweeping daemon runs in one, so counting it would keep the first stand-down from ever firing.
- **A registration that lands in the enumeration gap is never reaped.** `CleanStale` snapshots `hooks.json` before the unlocked listing, and `narrowToSnapshot` may only drop candidates from the delete set, never add them. It reads the index under the hooks lock, because `hook set` claims the entry before it writes.
- `hooks.json` values may be a string or an object; both shapes are permanently valid, with no migration. The codec re-emits untouched entries byte-for-byte, so attributes it doesn't model survive a sibling's rewrite.
- **A command handed over by a program's own start hook** (`hook set --from-hook`, `cmd/hook_handover.go`) carries its `owner`: the nearest process above the hook that isn't a shell and the outermost, each by pid and start time (`internal/hookowner`). Every doubt keeps the command stored, since a lost one is somebody's conversation.
  - It prints nothing on stdout and exits 0 whatever happens, and `Execute` is where: an agent may show its model what its hook prints there, or fail on its exit code. Why it stored nothing goes to the log as `set-skipped`, and so to stderr where no log can be written.
  - What may replace the command stored is `hookowner.Judge.Replace`. It belongs to the program that registered it for as long as its nearest process runs, wherever in the session that stands, so another's hook is ignored, one it started or one beside it while it is suspended. Of a command with no owner, as every one set by hand is, or an owner from before its session was made, nothing says whose it is: only a lone program above the hook replaces it, or one handing over that very command, as a wrapped agent brought back does.
  - The saver's poll removes the command once its program has been gone for the wait a drop takes, its session running on, and marks as `kept` those of a mass vanish (`internal/saver/left.go`, by `vanish.go`'s one rule for both). A program that went with its session counts in that vanish, and its command is left to its session's entry, but one a snooze ended counts in none: it went at the user's word, and would have a few snoozed as another is left look like a crash. A snooze removes the command of a program already gone at once (see Snoozing). An owner that started before its session was made is from an earlier life of it, and its going says nothing. An entry with no owner is never touched.
  - Every removal compares the whole registration, owner included, under the hooks lock, so a program registered since keeps its command.
- **The folder a session reopens in** is read by each poll from the processes (`hookowner.Judge.WorkDirs`, one listing for them all), since an agent can move and tell nobody. It is the agent's own while the command's nearest process runs, since the terminal's foreground can be a wrapper, or the shell it is suspended under; otherwise it is the foreground's. One that can't be read leaves the recorded one, and so does a session whose program has gone while its command stands: a shutdown ends the agent first, and leaves a shell in the folder the agent was started in.
- The `hooks.json.lock` sidecar is created by the first mutation and is absent on most installs, so the unlocked read (`load-unlocked` DEBUG) is the common path, not contention. A read never fails for want of the lock.
- `hook rm` exits 0 only if the removal itself removed something.
- **Hooks fire only in the hydrate helper** (`cmd/state_hydrate.go`), in a session restore brought back. The mode is `resumemode.Resolve` of registration → `prefs.json` `resume_mode` → shipped default **lazy**. An eager session is restored at the bootstrap and runs its hook at once; a lazy one sleeps until it is opened. The hook read is the one stored as it starts. Every hand-off ends in a login shell, never a failed exec, which would end the session.
- **A session being opened waits for its terminal** (`--await-terminal`, `cmd/state_hydrate_await.go`): its hook starts once `backend.Held` finds one, or after 10 s. An agent asks once, as it starts, whether its terminal reads its state, and with nobody attached zmx answers for it. The wait comes after `hydrating` is lowered, so nothing about the restore hangs on it. Meanwhile the helper turns off the terminal's echo and signals and flushes nothing, so what is typed reaches the hook once.
- The helper claims its session's creation before it lowers `hydrating`, and that claim is the one that finishes the restore. The session is handed on whatever fails.
- The shell that runs a hook, and the helper as it waits, *catch* SIGTERM, so the session outlasts a shutdown's signal until its daemon ends it. Never use an ignored disposition — it survives `exec` into the user's hook and shell. SIGHUP stays uncaught so a kill still ends the session at once.
- **What is left of the resume panel** an older build drew is for the upgrade alone: `state.ResumePending`, the bootstrap's `sweepPanels`, and `state resume-recover`, which a panel still waiting runs from whatever Portal is installed. That step's session ends with it, so one it can't mark asleep is handed its login shell instead.

### TUI

- **Owned canvas.** Every cell is painted from the active theme's `canvas`. The outer full-terminal fill (`fillCanvas`) goes over the composed page last, bar the theme slide-over, and stays outside the list's height budget. The terminal default background is set with OSC 11 and restored on exit (`internal/tui/restore.go`).
- **Canvas-echo guard — don't drop it.** The exit set-back is skipped when the captured original equals the canvas, compared against `startupCanvasHex` (the canvas the light/dark gate selected at startup). Never re-derive it from the active theme: after a mid-session theme change that would leave a colour the user never chose stuck in their terminal. The swap-and-diff guard can't see this path.
- **Light/dark.** A constant theme paints from frame one. An adaptive pair arms a single-resolution gate: OSC 11 query against a 50ms timeout, dark on no answer, never paint-then-flip. The query leaves up to a frame after the timer starts, so a terminal has about 41ms. `NO_COLOR` paints nothing and keeps every state glyph- or letter-backed, never colour-only.
- **`previewSource.body` (`preview_transcript.go`) is the one way to a preview body.** An asleep session shows its saved last screen, else its scrollback, but only once History says no such session: it may have been opened since it was listed.
- **An asleep session is brought back only as it is opened** (`bring_back.go`), off the update loop, before the picker quits: one that can't be leaves the list up, saying why.
- **Idle costs nothing.** The picker and capturetool's live view start through `tui.NewProgram` (120 frames a second; guarded), and Bubble Tea stops its frame ticker while nothing changes. So a timer the picker re-arms either keeps an open screen live, as the preview's re-reads do, or stops at a deadline.
- **Bubble Tea stays at 2.1.2.** Later ones throw away what's typed straight after a pick: `go.mod` says why, and `TestKeysTypedAsAPickQuitsReachTheSession` fails on them.
- **Grouping pagination.** Group headings are real, non-selectable `HeaderItem` rows (`FilterValue()==""`), one delegate line each, injected by `injectGroupHeaders`. Drawing extra lines inside a row breaks `bubbles/list` pagination and scrolls the title off-screen. Don't route the picker through `lipgloss/tree`. `rebuildSessionList` is the single re-render chokepoint, and `relist` how either page's list takes its items: it runs the filter there and then and keeps the cursor on its session or project, or on the first match while the filter is being typed, so never call the list's `SetItems` past it. Grouped modes read each session's dir from the session index, falling back to the git root of the session's cwd (`session.GroupingDir`), cached in memory only and never written anywhere.
- No raw hex in `internal/tui` (`colour_literal_guard_test.go`, no exemptions); every colour is a theme token. The 19 token names are a public contract for drop-in theme files.
- **Settling.** The picker takes keys before it has settled on its opening page. Once a key or tap has done anything (`begun`), settling changes neither the page nor the row under the cursor. Behind a loading page it settles only on the listing taken after the restore.
- The keymap descriptor (`keymap.go`) drives the footer, help and theme-panel footer; dispatch is separate, and `keymap_dispatch_guard_test*.go` catches drift. Navigation is arrows only: `pinArrowOnlyNav` strips vim and page aliases from all three lists (in the theme panel the defaults also collide with commit keys).
- The theme slide-over is an opaque layer over the composed page, which is not re-laid-out, so a swap is an O(1) restyle with no reflow. Notice bands go through the single-slot arbiter in `notice_band.go`. `setFlash` returns the clear every flash owes, 3 s on; only the start-up warnings stay.
- `prefs.json`'s legacy `appearance` key must stay declared as a preserved raw string: every writer re-encodes the whole struct, so dropping the field erases the user's value on the next write.

### Multi-window spawn

- One service (`internal/spawn`) reached by the `open` burst and the picker's multi-select (`m`). Both run detect → pre-flight → spawn N−1 → self-connect the trigger window. **Net N windows, never N+1.**
- **Never spawn on uncertainty.** Inside a session, detection walks to the terminal app from the session's leader, the client zmx says last sent keyboard input: through the runner its token names once that runner confirms the session, else from the one raw `zmx attach` process that can be the leader (`internal/spawn/detect_inside.go`). Anything less certain is unsure, and a leader with no terminal app on this machine is remote; both are unsupported. Outside a session it reads Portal's own environment and ancestry.
- **A spawned window resolves what its opener did.** It is stripped of `ZMX_SESSION`, `TMUX` and `TMUX_PANE`, so it attaches in its own terminal rather than switching its opener's session, and handed the opener's `PATH`, state dir, zmx dir and every `xdg.Variables` and `log.Variables` name, set or unset (`cmd`'s `windowEnv`): a new variable Portal resolves by joins one of those lists.
- **A window counts as open only once its ack lands** in `state/spawn-acks/`, written as its attach begins or just before an exec takes the attach's place, never on osascript's success (`internal/spawn/ack.go`).
- Pre-flight is all-or-nothing. A session that doesn't answer is neither gone nor there (`spawn.Presence`): it stops the burst under its own words and keeps its mark. Past it, failures are leave-what-opened, and permission-required stops the burst. Classification, messages and logging are single-sourced for both callers.
- Ghostty wraps the command as `bash -lc '<cmd>; exec "$SHELL" -il'` so a window lands at a shell; `terminals.json` recipes get the plain command. Spawn persists nothing beyond the transient ack files.

## Release

Portal ships through press: its config is `.press.toml`, and an agent runs `press agent` before changing its release. Releases are built on this Mac, never in CI, through mint's hooks (`.mint.toml` `[release.hooks]`), for darwin arm64 and amd64, version injected via `-X github.com/leeovery/portal/cmd.version`. The release binary carries no build tags, so no test sandbox ships. `CHANGELOG.md` is generated by the release process — never edit it.

## Releasing with mint

This repo releases with mint: `./release` runs `mint release` with the
flags you pass. Run `mint agent release` before releasing or suggesting a
release, and `mint agent` for mint's other guides.

The person releases this repo. When changes worth releasing have landed, say so and hand over
the release command. Release only when the person asks you to.

## The design record

The design record is kept with Ledger, in `.ledger/`: the decisions, questions and findings Portal is shaped by, a session file for each day of talk, and the current picture of the product. It moved there from Agentic Workflows on 13 Dec 2026, replayed from Workflows' event stream, and was brought up to date with the code. The design Portal moved to zmx by, made outside Workflows, is a built spec in `.ledger/specs/built/zmx-backend.md`.

- `ledger agent` prints how to keep it; the session-start hook prints the same at each start and after each compaction.
- Only `ledger add` writes the record. Never edit `.ledger/record.jsonl`.
- The record is encrypted in git and plain on a machine with a key. The README and docs never link into `.ledger/`.

### Where things are

- **`.ledger/product.md`**: Portal as it stands, by area. Each point names the decisions behind it, and an open point names its question. Rewritten in place whenever a decision changes what it says.
- **`.ledger/glossary.md`**: Portal's own words, one meaning each.
- **`.ledger/now.md`**: Portal's phase, then one line per thread under way, deleted when done.
- **`.ledger/roadmap.md`**: Next, decided work queued; Later, what's possible, such as the ideas and bugs from Workflows' inbox.
- **`.ledger/specs/`**: a spec for a piece of work too big to build from its decisions alone, citing them. Once built it moves to `specs/built/`, frozen. Each completed Workflows unit's spec is there already, with the zmx design.
- **`.ledger/record.jsonl`**: the record. Each entry from Workflows keeps its old id in `origin.was`.
- **`.ledger/sessions/<year>/<month>/<day>-<person id>.md`**: one file per person for each day Portal's design is talked about; `.ledger/people.toml` names the people.
- **`.ledger/history/`**: Workflows' discussion and investigation logs, discovery sessions, the two epics still in talk, the product session and the inbox, frozen; `history/README.md` says what's where in what came from Workflows. Two folders were added since: `design-reference/`, landed designs' exports and the light tints' lock-in record, and `tick/`, Tick's old tasks. The record, not history, is what holds.
- **`.tick/tasks.jsonl`**: the Tick tasks of the build under way, empty between builds. Those each Workflows unit was built from are in `history/tick/tasks.jsonl`.
- **`.ledger/access/`**: each person's key to the encrypted record. Changed only when Lee says to, as `ledger agent encryption` has it.
- **The git hooks** are Ledger's own, entries in the clone's git config, written by `ledger init` once per clone.

### The areas

**what-portal-is** (what Portal is for, and how it is released), **backend** (zmx and the driver), **sessions** (opening a session, names and labels, the attach runner and its keys, taking and switching), **commands** (the CLI, the shell functions and the config paths), **picker** (the TUI: its pages, rows, keys, preview and look), **themes**, **projects** (projects, aliases, tags, grouping and filtering), **restore** (saving sessions and bringing them back: the state, the saver, the bootstrap, restore and kills), **resume** (resume hooks and the resume panel), **windows** (opening sessions in new terminal windows), **diagnostics** (the log and doctor), **agents** (the agent-first epic) and **code** (how Portal's code is organised and tested). A new area forms when the talk keeps returning to ground no area covers. Moving entries is one `retag` entry, never an edit.

### What to read when

- **At the start of a day, or after a compaction:** what `ledger agent` prints, then what it says to read first.
- **Before deciding anything about Portal's design:** the area's section of `product.md`, and `ledger area <name>`. Read the decision itself (`ledger show <id>`) before relying on it.
- **When the reasons matter:** the decision's `why`, then its `said` and `cites` in `history/` or `specs/built/`.
- **Looking for something:** this file, then `product.md`, then `ledger search`, `show` or `area`, then a search of `.ledger/`.

### Recording

`ledger agent` holds the practice. Beyond it, for Portal:

- **The decisions from Workflows** keep who it said made them. Most were carried from the discussions before Workflows' record, their maker unknown (`origin.given` says `carried`). Almost all were made while Portal ran on tmux. On 13 Dec 2026 decisions of Lee's restated the zmx design in place of those it overtook, and Claude's said what was built outside any settled doc; `.ledger/sessions/2026/12/13-p938es.md` lists them. Where a decision disagrees with the code, the code wins, and a new decision replaces it when the ground comes up.
