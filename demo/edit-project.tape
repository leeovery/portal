# A still: a project's card, its name, aliases and group. capturetool plays the portal-tour scenario
# (internal/capture/portal_tour.go) as far as this; its last frame is the art.
#
# Record it, and make art/edit-project.webp:
#   demo/record.sh edit-project

Output "demo/out/edit-project/"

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
Type "TZ=UTC demo/out/capturetool --theme tokyo-night --scenario portal-tour"
Enter
Wait+Screen /P O R T A L/
# A session of the project's found, and its card opened, typed while hidden.
Type "/relay"
Tab
Type "e"
Tab 2
# Long enough for the last key's cap to fade.
Sleep 2s
Show

Sleep 1s

Hide
Sleep 500ms
Ctrl+C
