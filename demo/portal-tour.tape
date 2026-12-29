# The README's tour: the list in each order, one group shown alone, the preview
# beside the list, a session snoozed, found and opened again, and one started from
# the card. capturetool plays the portal-tour scenario (internal/capture/scenarios.go)
# through the real picker, in real time, with every seam faked; a session it opens is
# a screen of the scenario's own.
#
# Forty sessions in the groups harbour, lumen, orchard and personal, opened by
# state, for 33 seconds. The comments below name each beat as it comes.
#
# Record it, and make art/portal-tour.webp and art/portal-tour.mp4:
#   demo/record.sh portal-tour

Output "demo/out/portal-tour/"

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
Show

# By group, then one group alone, and every one again.
Sleep 2s
Type "s"
Sleep 2450ms
Type "g"
Sleep 1950ms
Enter
Sleep 2450ms
Escape
Sleep 450ms
# Most recent, then past every session by name to by state again.
Type "s"
Sleep 950ms
Type "s"
Sleep 400ms
Type "s"
Sleep 1050ms
# The preview, of one that asks something and one that waits for a reply.
Space
Sleep 2450ms
Down@320ms 5
Sleep 1400ms
Space
Sleep 950ms
# Snoozed, found again, and opened.
Type "z"
Sleep 2450ms
Type "/"
Sleep 200ms
Type "secrets"
Sleep 500ms
Enter
Sleep 700ms
Enter
Sleep 2650ms
Alt+d
Sleep 1450ms
# A new session, from the card.
Type "n"
Sleep 950ms
Type@100ms "web"
Sleep 1200ms
Enter
Sleep 1450ms
Alt+d
Sleep 1950ms

Hide
Sleep 500ms
Type "q"
