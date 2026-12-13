# Portal

Portal as it stands, by area. Each point names the decisions behind it, and an open point names its question; the detail and the reasons stay in the record: `ledger show <id>`.

The decisions came across from Agentic Workflows on 13 Dec 2026, replayed from its event stream; almost all were made while Portal ran on tmux. Portal moved to zmx in November 2026, outside Workflows. Decisions of Lee's restate the design it moved by, `specs/built/zmx-backend.md`, and the later units' built specs, replacing what they overtook. Claude's say what was built outside any settled doc.

## What Portal is

- Portal is an interactive session picker for zmx, run from a bare shell through two shell functions, `x` and `xctl`, wired in by one `eval` line (D195, D196, D198, D3147).
- It remembers projects, resolves paths through aliases and zoxide, starts sessions at the git root, and brings sessions back after a reboot (D5, D207, D3152).
- It runs on macOS alone, on official zmx 1.0.1 or later (D3148).
- Remote access is left to SSH and Mosh (D6).
- Releases are built, signed and notarised on Lee's Mac through mint and press, and install through Homebrew or `go install` (D3167).
- The README is a front page, and the user docs live in `docs/`, one page a subject (D3170).
- Open: Homebrew core rather than Lee's tap (Q14, Q35); what Portal becomes as an agent-first product, its tiers, pricing, setup and messaging (Q425, Q426, Q427, Q428, Q429, Q430).

## Backend

- Portal runs on zmx alone through one Backend interface; a session is one zmx session, with no tmux, windows or panes above the driver, and Portal stores nothing on zmx sessions (D3147).
- The driver speaks zmx's socket protocol 1; a zmx older than 1.0.0 is refused before anything is made, and a weekly check runs the contract suite against zmx's latest release and main (D3148).
- Sessions whose names start with `_` are Portal's own and hidden everywhere the user looks (D3147).

## Sessions

- `x <target>` runs one chain, first match winning: exact session name, kept session, glob, path, alias, zoxide; a path, alias or zoxide match mints a new session at the git root (D3159, D2746, D205).
- A total miss fails and points at `-f`, with no fallback to the picker (D2096).
- Domain pins `-s`, `-p`, `-a` and `-z` force one domain, `-f` opens the picker pre-filtered, and `-e` or `--` runs a command in a minted session only (D2102, D3159).
- `x /term` searches live sessions by label, name and directory: one match attaches, more or none open the picker on the term (D2750, D2762, D2763, D2764, D2786).
- A session keeps its zmx name for life; Portal shows its label, which `r` and `portal rename` set (D3149).
- Portal attaches through its own runner, watching Alt+D, Alt+Shift+D and Alt+Q, each rebindable in `prefs.json` (D3155).
- Opening a session takes it from every other terminal first, and a Portal it was taken from lands on the taken screen (D3156).
- Inside a session, Portal switches the terminal typed in, so sessions never nest (D3157).
- Open: a symlinked launch path where `$PWD` keeps the link (Q340).

## Commands

- `portal open`, which `x` runs, is the one session verb; `portal spawn`, `portal attach` and `portal state status` are gone (D2085, D3163).
- `xctl` runs `list`, `kill`, `rename`, `current`, `alias`, `hook`, `doctor`, `version` and `theme export`; `portal init` prints the shell functions and `portal uninstall` stops the saver (D3161, D2141, D2147).
- `kill` is single and exact, and a kill is final (D2138, D3152).
- Aliases live in their own `key=value` file, set with `xctl alias` (D215, D216).
- `xctl hook list` prints each hook's key, event, command, session label and resume mode (D3161).
- Portal exits 0 on success, 2 on a usage error of its own, 1 on any other failure, and with `zmx attach`'s own status when an attach ends without Portal's keys (D3161).
- Leaving Portal through `x` leaves the shell in the last session's directory (D3168).
- Open: a zoxide variant minting a session per match (Q496); a stay-put flag for bursts (Q499); bulk kill from multi-select (Q504); surfacing burst failures once the trigger attaches (Q500).

## Picker

- The picker paints its own canvas and has two list pages, Sessions and Projects, switched by `x`, and the preview; `?` lists each page's keys (D3164, D1642).
- Rows are zmx's sessions joined with the index: the label, then the attached and waiting dots (D3160, D2936).
- The look is Modern Vivid: a letter-spaced `P O R T A L` wordmark, a rule under the header, a `▌` selection bar, framed modals on a cleared canvas (D1635, D1694, D1697, D1702, D1737, D3164).
- `/` filters fuzzily; a flash is one notice band for any page (D3164).
- Space previews a session's live screen and history from zmx, read again about once a second, and Enter attaches from it (D3160, D661, D957).
- In the preview, ↑ and ↓ step between sessions, `j` and `k` scroll, and Home and End jump to the top and bottom (D3164).
- The file browser is gone (D1584, D3164).
- Open: the session's directory on every row (Q668); a settings screen for preferences (Q669); rows that run past an extreme narrow width (Q420).

## Themes

- Six built-in themes ship, and drop-in `.theme` files restyle every screen; `t` opens the theme panel, which re-themes live (D2302, D3169).
- A theme is 19 tokens named by meaning, each role's meaning kept in `docs/theming.md` (D2318, D2320, D2324).
- A light/dark pair follows the terminal's background, and `NO_COLOR` is honoured (D3164).
- Open: a test holding tokens to their roles (Q421).

## Projects

- A project is a remembered directory with a name, aliases and tags, added when a session is minted there and edited from the Projects page (D5, D1542, D1755).
- Tags live on projects alone, and sessions inherit them (D1481, D1489, D3089).
- The list has three modes, Flat, By Project and By Tag, cycled by one key and remembered (D1503, D1504, D1505, D1512, D1525).
- A session's project is the git repository it was started in (D3053).
- Open for Claude: a project's edited name is lost at the next new session in its directory (Q737).
- In talk: tagging and filtering, as now.md says. Open: how a project link is settled and filters sit on the command line, in the picker and on the Projects page (Q689, Q690, Q691, Q692, Q693, Q698, Q705, Q706, Q707, Q708, Q709); and missing projects (Q731, Q732, Q733, Q734, Q735, Q736).

## Restore

- Portal's state and its configuration are files under its config directory: the state tied to one zmx directory, the configuration JSON but for the `key=value` aliases file (D3150).
- A daemon in the `_portal-saver` session saves each session's index entry every 5 s and its scrollback at most once a minute (D3151).
- The bootstrap runs six steps, then latches until the next boot or binary; a warm command reads the latch and runs nothing else (D3154).
- Only a kill is final; every other session comes back after a reboot, logout or crash, with its directory and scrollback (D3152, D2947, D2948).

## Resume

- A resume hook is a command registered against a session by name, offered only when restore brings the session back (D3153).
- Lazy, the default, holds the resume panel until it is answered; eager runs the command at once (D2839, D3153).
- The panel's Enter resumes in place, `d` then `y` discards the hook for good, and Esc backs out (D2894, D2897, D2899, D2903).
- The panel and its strings never name Claude or any tool (D2841).
- Open: Portal owning resume registration itself (Q610, Q431, Q432, Q433); a health notice at launch (Q485); pausing a session into the waiting state (Q688).

## Windows

- Two or more targets, or a multi-select, open each session in its own terminal window, this terminal among them (D3163, D1869, D1894).
- New windows open in the terminal zmx's leader names, Ghostty natively and others through `terminals.json` recipes (D3158, D3166).
- A window runs its command under a shell it falls back to, and a remote trigger opens nothing locally (D3166).
- Reopening after a reboot is a manual multi-select, with no window map kept (D1865).
- Open: putting a window back on its macOS Space (Q472); Ghostty's AppleScript as a preview API (Q461); the identity walk on other macOS versions (Q463); osacompile and a running Ghostty (Q516); the ack timeout (Q458).

## Diagnostics

- Every process logs to a daily `portal.log`, a component on every line, at `info` unless `PORTAL_LOG_LEVEL` says otherwise (D3165, D1246).
- `xctl doctor` reports zmx, the saver, the state, stale hooks and projects, pending resumes and the key config, and `--fix` makes the low-stakes repairs (D3161, D2149).
- Open: constants for the log's closed vocabulary (Q339).

## Agents

- In talk: an agent-first Portal, as now.md says. Decided so far: Portal does not wrap `claude` (D1861).
- Open: the agent-state model and its capture (Q443, Q444, Q445, Q446, Q447, Q448, Q449, Q450, Q451); its surfacing (Q441, Q439); a mobile client, its framework, terminal and API (Q422, Q423, Q424); the relay and push (Q435, Q436, Q437, Q438); Herdr's licence (Q442).

## Code

- Screens are held to golden frames and size sweeps, and every zmx test runs in a `ZMX_DIR` of its own (D3162).
- Three cancelled units are retired unbuilt (D3171).
- Open: sweeping test daemons a killed run leaves (Q609).
