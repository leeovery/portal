# Glossary

Portal's own words, one meaning each.

- **Session:** one zmx session: a terminal with a name, a directory and a command, held by a zmx daemon (D3147).
- **Session name:** the zmx session's name, set once at creation and never changed; it keys everything Portal stores about the session (D3149).
- **Label:** what Portal shows for a session, the name until `r` or `portal rename` sets it (D3149).
- **Portal's own sessions:** sessions whose names start with `_`, such as `_portal-saver`, left out of everything the user sees (D3147).
- **Mint:** making a new session at a path, alias or zoxide match, named `{project}-{nanoid}` (D3159, D3149).
- **Kept session:** a saved session that isn't running and that the next restore would bring back (D3159).
- **The picker:** the TUI `x` opens: the sessions list, the Projects page and the preview (D3160).
- **Preview:** the picker's live view of a session's screen and history, opened with Space (D3160).
- **Project:** a directory Portal remembers, with a name, aliases and tags (D5, D1755).
- **Alias:** a name for a directory, set with `xctl alias`, that `x` resolves (D215).
- **The saver:** the `_portal-saver` session, and the save daemon it hosts, which keeps Portal's state current (D3151).
- **Bootstrap:** the steps a command runs before it needs the sessions, when the latch says this boot or binary hasn't run them (D3154).
- **Restore:** making each saved session that isn't live again, with its scrollback replayed (D3152).
- **Owed:** an index entry a restore must still bring back, which no saver drops (D3152).
- **Resume hook:** the command registered against a session, offered when restore brings it back (D3153).
- **Resume panel:** the panel a restored session with a lazy hook holds until it is answered (D3153).
- **Waiting session:** a restored session holding its resume panel (D3153).
- **Lazy, eager:** a hook's mode: waiting on the panel, or running as the session is restored (D3153).
- **Attach runner:** the Portal process that runs `zmx attach` for a terminal and watches its keys (D3155).
- **Take:** opening a session from every other terminal showing it, before Portal attaches (D3156).
- **Taken screen:** what a Portal lands on when its session is taken by another terminal (D3156).
- **Burst:** opening several sessions at once, each in a new terminal window (D3158).
- **Theme:** the colours every screen is drawn in: a built-in, or a drop-in `.theme` file (D2302, D3169).
- **Doctor:** `xctl doctor`, which reports Portal's health and makes the low-stakes repairs (D3161).
