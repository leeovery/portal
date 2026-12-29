# The README's lead clip: agents at work, one that needs an answer, and a restart its
# conversation comes back from. capturetool plays the portal-agents scenario
# (internal/capture/portal_agents.go) through the real picker, in real time, with every
# seam faked; a session it opens, and the terminal opened after the restart, are screens
# of the scenario's own. The keys below are timed to its cues.
#
# Eighteen sessions, eleven of them running, for about 26 seconds. The comments name
# each beat as it comes.
#
# Record it, and make art/portal-agents.webp and art/portal-agents.mp4:
#   demo/record.sh portal-agents

Output "demo/out/portal-agents/"

Set Shell "bash"
Set FontFamily "JetBrains Mono"
Set FontSize 17
Set LetterSpacing 0
Set LineHeight 1
# 120 × 40 cells of 10 × 22 px, and the margins about them.
Set Width 1260
Set Height 924
Set Padding 16
Set CursorBlink false
Set Framerate 30
Set Theme { "name": "tokyo-night", "background": "#0B0C14", "foreground": "#C0CAF5", "cursor": "#0B0C14", "selection": "#28243A", "black": "#15161E", "red": "#F7768E", "green": "#9ECE6A", "yellow": "#E0AF68", "blue": "#7AA2F7", "magenta": "#BB9AF7", "cyan": "#7DCFFF", "white": "#A9B1D6", "brightBlack": "#414868", "brightRed": "#F7768E", "brightGreen": "#9ECE6A", "brightYellow": "#E0AF68", "brightBlue": "#7AA2F7", "brightMagenta": "#BB9AF7", "brightCyan": "#7DCFFF", "brightWhite": "#C0CAF5" }
Set WaitTimeout 2m

Hide
# In UTC, so the art never depends on the recording machine's zone.
Type "TZ=UTC demo/out/capturetool --theme tokyo-night --scenario portal-agents"
Enter
Wait+Screen /P O R T A L/
Show

# The list by state; at 2.5s the session highlighted asks something.
Sleep 4s
# Its question, previewed, then the session opened and answered.
Space
Sleep 2450ms
Enter
Sleep 1350ms
Type "1"
Sleep 350ms
Enter
# At work from 8.3s: the edit at 9.1s, then the tests from 10s.
Sleep 3250ms
# Back on the list, where it is done at 13.3s, its preview open as it was left.
Alt+d
# The Mac restarts at 15s, and a new terminal opens at 15.5s.
Sleep 4550ms
Type "x"
Sleep 250ms
Enter
# The list is up 1.3s on, every session asleep.
Sleep 3250ms
Down@400ms 2
Sleep 500ms
# The conversation is back, and goes on.
Enter
Sleep 1750ms
Type@55ms "Good. Open a pull request."
Sleep 270ms
Enter
Sleep 2250ms

Hide
Sleep 500ms
Ctrl+C
