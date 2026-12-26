package tui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

const (
	goldenKillModalDarkCol     = "\x1b[38;2;41;46;66m╭──────────────────────────────────────╮\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[1;38;2;247;118;142;48;2;11;12;20m▲\x1b[m\x1b[48;2;11;12;20m \x1b[m\x1b[1;38;2;247;118;142;48;2;11;12;20mKill session?\x1b[m\x1b[48;2;11;12;20m                   \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m├──────────────────────────────────────┤\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[1;38;2;247;118;142;48;2;11;12;20master-proxy-qNyfEO\x1b[m\x1b[48;2;11;12;20m                \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[48;2;11;12;20m\x1b[m\x1b[48;2;11;12;20m                                  \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;115;122;162;48;2;11;12;20mEnds the session. Can't be undone.\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m├──────────────────────────────────────┤\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;122;162;247;48;2;11;12;20my\x1b[m\x1b[48;2;11;12;20m \x1b[m\x1b[38;2;115;122;162;48;2;11;12;20mkill\x1b[m\x1b[48;2;11;12;20m   \x1b[m\x1b[38;2;122;162;247;48;2;11;12;20mesc\x1b[m\x1b[48;2;11;12;20m \x1b[m\x1b[38;2;115;122;162;48;2;11;12;20mcancel\x1b[m\x1b[48;2;11;12;20m               \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m╰──────────────────────────────────────╯\x1b[m"
	goldenRemoveModalDarkCol   = "\x1b[38;2;41;46;66m╭────────────────────────────────────────────────────────╮\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[1;38;2;247;118;142;48;2;11;12;20m▲\x1b[m\x1b[48;2;11;12;20m \x1b[m\x1b[1;38;2;247;118;142;48;2;11;12;20mRemove project?\x1b[m\x1b[48;2;11;12;20m                                   \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m├────────────────────────────────────────────────────────┤\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[1;38;2;247;118;142;48;2;11;12;20mfern-v1-api\x1b[m\x1b[48;2;11;12;20m                                         \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;115;122;162;48;2;11;12;20m/Users/lucygray/Code/fennel/fern-v1-api\x1b[m\x1b[48;2;11;12;20m             \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[48;2;11;12;20m\x1b[m\x1b[48;2;11;12;20m                                                    \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;115;122;162;48;2;11;12;20mRemoves its name and group from Portal. Its aliases,\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;115;122;162;48;2;11;12;20myour sessions and your files stay.\x1b[m\x1b[48;2;11;12;20m                  \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m├────────────────────────────────────────────────────────┤\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;122;162;247;48;2;11;12;20my\x1b[m\x1b[48;2;11;12;20m \x1b[m\x1b[38;2;115;122;162;48;2;11;12;20mremove\x1b[m\x1b[48;2;11;12;20m   \x1b[m\x1b[38;2;122;162;247;48;2;11;12;20mesc\x1b[m\x1b[48;2;11;12;20m \x1b[m\x1b[38;2;115;122;162;48;2;11;12;20mcancel\x1b[m\x1b[48;2;11;12;20m                               \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m╰────────────────────────────────────────────────────────╯\x1b[m"
	goldenKillModalLightCol    = "\x1b[38;2;201;205;219m╭──────────────────────────────────────╮\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[1;38;2;189;37;69;48;2;225;226;231m▲\x1b[m\x1b[48;2;225;226;231m \x1b[m\x1b[1;38;2;189;37;69;48;2;225;226;231mKill session?\x1b[m\x1b[48;2;225;226;231m                   \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m├──────────────────────────────────────┤\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[1;38;2;189;37;69;48;2;225;226;231master-proxy-qNyfEO\x1b[m\x1b[48;2;225;226;231m                \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[48;2;225;226;231m\x1b[m\x1b[48;2;225;226;231m                                  \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;88;96;147;48;2;225;226;231mEnds the session. Can't be undone.\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m├──────────────────────────────────────┤\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;45;92;202;48;2;225;226;231my\x1b[m\x1b[48;2;225;226;231m \x1b[m\x1b[38;2;88;96;147;48;2;225;226;231mkill\x1b[m\x1b[48;2;225;226;231m   \x1b[m\x1b[38;2;45;92;202;48;2;225;226;231mesc\x1b[m\x1b[48;2;225;226;231m \x1b[m\x1b[38;2;88;96;147;48;2;225;226;231mcancel\x1b[m\x1b[48;2;225;226;231m               \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m╰──────────────────────────────────────╯\x1b[m"
	goldenRemoveModalLightCol  = "\x1b[38;2;201;205;219m╭────────────────────────────────────────────────────────╮\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[1;38;2;189;37;69;48;2;225;226;231m▲\x1b[m\x1b[48;2;225;226;231m \x1b[m\x1b[1;38;2;189;37;69;48;2;225;226;231mRemove project?\x1b[m\x1b[48;2;225;226;231m                                   \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m├────────────────────────────────────────────────────────┤\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[1;38;2;189;37;69;48;2;225;226;231mfern-v1-api\x1b[m\x1b[48;2;225;226;231m                                         \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;88;96;147;48;2;225;226;231m/Users/lucygray/Code/fennel/fern-v1-api\x1b[m\x1b[48;2;225;226;231m             \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[48;2;225;226;231m\x1b[m\x1b[48;2;225;226;231m                                                    \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;88;96;147;48;2;225;226;231mRemoves its name and group from Portal. Its aliases,\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;88;96;147;48;2;225;226;231myour sessions and your files stay.\x1b[m\x1b[48;2;225;226;231m                  \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m├────────────────────────────────────────────────────────┤\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;45;92;202;48;2;225;226;231my\x1b[m\x1b[48;2;225;226;231m \x1b[m\x1b[38;2;88;96;147;48;2;225;226;231mremove\x1b[m\x1b[48;2;225;226;231m   \x1b[m\x1b[38;2;45;92;202;48;2;225;226;231mesc\x1b[m\x1b[48;2;225;226;231m \x1b[m\x1b[38;2;88;96;147;48;2;225;226;231mcancel\x1b[m\x1b[48;2;225;226;231m                               \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m╰────────────────────────────────────────────────────────╯\x1b[m"
	goldenKillModalNoCol       = "╭──────────────────────────────────────╮\n│  \x1b[1m▲\x1b[m \x1b[1mKill session?\x1b[m                     │\n├──────────────────────────────────────┤\n│  \x1b[1master-proxy-qNyfEO\x1b[m                  │\n│                                      │\n│  Ends the session. Can't be undone.  │\n├──────────────────────────────────────┤\n│  y kill   esc cancel                 │\n╰──────────────────────────────────────╯"
	goldenRemoveModalNoCol     = "╭────────────────────────────────────────────────────────╮\n│  \x1b[1m▲\x1b[m \x1b[1mRemove project?\x1b[m                                     │\n├────────────────────────────────────────────────────────┤\n│  \x1b[1mfern-v1-api\x1b[m                                           │\n│  /Users/lucygray/Code/fennel/fern-v1-api               │\n│                                                        │\n│  Removes its name and group from Portal. Its aliases,  │\n│  your sessions and your files stay.                    │\n├────────────────────────────────────────────────────────┤\n│  y remove   esc cancel                                 │\n╰────────────────────────────────────────────────────────╯"
	goldenKillAskModalDarkCol  = "\x1b[38;2;41;46;66m╭──────────────────────────────────────╮\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[1;38;2;247;118;142;48;2;11;12;20m▲\x1b[m\x1b[48;2;11;12;20m \x1b[m\x1b[1;38;2;247;118;142;48;2;11;12;20mKill session?\x1b[m\x1b[48;2;11;12;20m                   \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m├──────────────────────────────────────┤\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[1;38;2;247;118;142;48;2;11;12;20master-proxy-qNyfEO\x1b[m\x1b[48;2;11;12;20m                \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[48;2;11;12;20m\x1b[m\x1b[48;2;11;12;20m                                  \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;115;122;162;48;2;11;12;20mEnds the session. Can't be undone.\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m├──────────────────────────────────────┤\x1b[m\n\x1b[38;2;41;46;66m│\x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;122;162;247;48;2;11;12;20my\x1b[m\x1b[48;2;11;12;20m \x1b[m\x1b[38;2;115;122;162;48;2;11;12;20mkill\x1b[m\x1b[48;2;11;12;20m   \x1b[m\x1b[38;2;122;162;247;48;2;11;12;20md\x1b[m\x1b[48;2;11;12;20m \x1b[m\x1b[38;2;115;122;162;48;2;11;12;20mdetach\x1b[m\x1b[48;2;11;12;20m   \x1b[m\x1b[38;2;122;162;247;48;2;11;12;20mesc\x1b[m\x1b[48;2;11;12;20m \x1b[m\x1b[38;2;115;122;162;48;2;11;12;20mcancel\x1b[m\x1b[48;2;11;12;20m    \x1b[m\x1b[48;2;11;12;20m  \x1b[m\x1b[38;2;41;46;66m│\x1b[m\n\x1b[38;2;41;46;66m╰──────────────────────────────────────╯\x1b[m"
	goldenKillAskModalLightCol = "\x1b[38;2;201;205;219m╭──────────────────────────────────────╮\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[1;38;2;189;37;69;48;2;225;226;231m▲\x1b[m\x1b[48;2;225;226;231m \x1b[m\x1b[1;38;2;189;37;69;48;2;225;226;231mKill session?\x1b[m\x1b[48;2;225;226;231m                   \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m├──────────────────────────────────────┤\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[1;38;2;189;37;69;48;2;225;226;231master-proxy-qNyfEO\x1b[m\x1b[48;2;225;226;231m                \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[48;2;225;226;231m\x1b[m\x1b[48;2;225;226;231m                                  \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;88;96;147;48;2;225;226;231mEnds the session. Can't be undone.\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m├──────────────────────────────────────┤\x1b[m\n\x1b[38;2;201;205;219m│\x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;45;92;202;48;2;225;226;231my\x1b[m\x1b[48;2;225;226;231m \x1b[m\x1b[38;2;88;96;147;48;2;225;226;231mkill\x1b[m\x1b[48;2;225;226;231m   \x1b[m\x1b[38;2;45;92;202;48;2;225;226;231md\x1b[m\x1b[48;2;225;226;231m \x1b[m\x1b[38;2;88;96;147;48;2;225;226;231mdetach\x1b[m\x1b[48;2;225;226;231m   \x1b[m\x1b[38;2;45;92;202;48;2;225;226;231mesc\x1b[m\x1b[48;2;225;226;231m \x1b[m\x1b[38;2;88;96;147;48;2;225;226;231mcancel\x1b[m\x1b[48;2;225;226;231m    \x1b[m\x1b[48;2;225;226;231m  \x1b[m\x1b[38;2;201;205;219m│\x1b[m\n\x1b[38;2;201;205;219m╰──────────────────────────────────────╯\x1b[m"
	goldenKillAskModalNoCol    = "╭──────────────────────────────────────╮\n│  \x1b[1m▲\x1b[m \x1b[1mKill session?\x1b[m                     │\n├──────────────────────────────────────┤\n│  \x1b[1master-proxy-qNyfEO\x1b[m                  │\n│                                      │\n│  Ends the session. Can't be undone.  │\n├──────────────────────────────────────┤\n│  y kill   d detach   esc cancel      │\n╰──────────────────────────────────────╯"
)

func TestKillAndRemoveModalContent_ByteIdenticalGolden(t *testing.T) {
	const (
		killName = "aster-proxy-qNyfEO"
		delName  = "fern-v1-api"
		delPath  = "/Users/lucygray/Code/fennel/fern-v1-api"
	)

	t.Run("kill", func(t *testing.T) {
		cases := []struct {
			label      string
			th         theme.Theme
			colourless bool
			want       string
		}{
			{"dark", testDarkTheme(t), false, goldenKillModalDarkCol},
			{"light", testLightTheme(t), false, goldenKillModalLightCol},
			{"dark colourless", testDarkTheme(t), true, goldenKillModalNoCol},
			{"light colourless", testLightTheme(t), true, goldenKillModalNoCol},
		}
		for _, tc := range cases {
			t.Run(tc.label, func(t *testing.T) {
				got := renderKillModalContent(killName, false, tc.th, tc.colourless)
				if got != tc.want {
					t.Errorf("kill modal drift\n got: %q\nwant: %q", got, tc.want)
				}
			})
		}
	})

	t.Run("kill asked from inside the session", func(t *testing.T) {
		cases := []struct {
			label      string
			th         theme.Theme
			colourless bool
			want       string
		}{
			{"dark", testDarkTheme(t), false, goldenKillAskModalDarkCol},
			{"light", testLightTheme(t), false, goldenKillAskModalLightCol},
			{"dark colourless", testDarkTheme(t), true, goldenKillAskModalNoCol},
			{"light colourless", testLightTheme(t), true, goldenKillAskModalNoCol},
		}
		for _, tc := range cases {
			t.Run(tc.label, func(t *testing.T) {
				got := renderKillModalContent(killName, true, tc.th, tc.colourless)
				if got != tc.want {
					t.Errorf("kill ask modal drift\n got: %q\nwant: %q", got, tc.want)
				}
			})
		}
	})

	t.Run("remove", func(t *testing.T) {
		cases := []struct {
			label      string
			th         theme.Theme
			colourless bool
			want       string
		}{
			{"dark", testDarkTheme(t), false, goldenRemoveModalDarkCol},
			{"light", testLightTheme(t), false, goldenRemoveModalLightCol},
			{"dark colourless", testDarkTheme(t), true, goldenRemoveModalNoCol},
			{"light colourless", testLightTheme(t), true, goldenRemoveModalNoCol},
		}
		for _, tc := range cases {
			t.Run(tc.label, func(t *testing.T) {
				got := renderRemoveModalContent(delName, delPath, tc.th, tc.colourless)
				if got != tc.want {
					t.Errorf("remove modal drift\n got: %q\nwant: %q", got, tc.want)
				}
			})
		}
	})
}

func TestRenderDestructiveConfirm_KillSpec(t *testing.T) {
	spec := destructiveConfirmSpec{
		title:        killTitle,
		targetName:   "aster-proxy-qNyfEO",
		consequence:  killConsequence,
		confirmKey:   killKeyConfirm,
		confirmLabel: killLabelConfirm,
	}
	cases := []struct {
		label      string
		th         theme.Theme
		colourless bool
		want       string
	}{
		{"dark", testDarkTheme(t), false, goldenKillModalDarkCol},
		{"light", testLightTheme(t), false, goldenKillModalLightCol},
		{"dark colourless", testDarkTheme(t), true, goldenKillModalNoCol},
		{"light colourless", testLightTheme(t), true, goldenKillModalNoCol},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			got := renderDestructiveConfirm(spec, tc.th, tc.colourless)
			if got != tc.want {
				t.Errorf("kill spec drift\n got: %q\nwant: %q", got, tc.want)
			}
		})
	}
}

func TestRenderDestructiveConfirm_RemoveSpec(t *testing.T) {
	spec := destructiveConfirmSpec{
		title:         removeTitle,
		targetName:    "fern-v1-api",
		extraBodyRows: []string{removeModalPathRow("/Users/lucygray/Code/fennel/fern-v1-api", testDarkTheme(t), false)},
		consequence:   removeConsequence,
		confirmKey:    removeKeyConfirm,
		confirmLabel:  removeLabelConfirm,
	}
	cases := []struct {
		label      string
		th         theme.Theme
		colourless bool
		want       string
	}{
		{"dark", testDarkTheme(t), false, goldenRemoveModalDarkCol},
		{"light", testLightTheme(t), false, goldenRemoveModalLightCol},
		{"dark colourless", testDarkTheme(t), true, goldenRemoveModalNoCol},
		{"light colourless", testLightTheme(t), true, goldenRemoveModalNoCol},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			spec.extraBodyRows = []string{removeModalPathRow("/Users/lucygray/Code/fennel/fern-v1-api", tc.th, tc.colourless)}
			got := renderDestructiveConfirm(spec, tc.th, tc.colourless)
			if got != tc.want {
				t.Errorf("remove spec drift\n got: %q\nwant: %q", got, tc.want)
			}
		})
	}
}

func TestDestructiveConsequenceRows_WordWrapAt52(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "kill consequence",
			text: killConsequence,
			want: []string{"Ends the session. Can't be undone."},
		},
		{
			name: "delete consequence",
			text: removeConsequence,
			want: []string{
				"Removes its name and group from Portal. Its aliases,",
				"your sessions and your files stay.",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows := destructiveConsequenceRows(tc.text, destructiveBodyWidth, testDarkTheme(t), false)
			if len(rows) != len(tc.want) {
				t.Fatalf("want %d wrapped lines, got %d: %v", len(tc.want), len(rows), rows)
			}
			for i, row := range rows {
				if got := ansi.Strip(row); got != tc.want[i] {
					t.Errorf("line %d: got %q, want %q", i, got, tc.want[i])
				}
			}
			for i, row := range rows {
				if w := len([]rune(ansi.Strip(row))); w > destructiveBodyWidth {
					t.Errorf("line %d width %d exceeds body width %d: %q", i, w, destructiveBodyWidth, ansi.Strip(row))
				}
			}
		})
	}
}

func TestDestructiveConfirmSpec_TargetAndReportRows(t *testing.T) {
	th := testDarkTheme(t)
	base := destructiveConfirmSpec{
		title:        "Discard resume?",
		targetName:   "the-single-name-row",
		consequence:  removeConsequence,
		confirmKey:   "y",
		confirmLabel: "discard",
	}

	t.Run("it renders targetRows in place of the single name row", func(t *testing.T) {
		spec := base
		spec.targetRows = []string{
			headerStyle(th.StateDestructive, th, true).Render("first target row"),
			headerStyle(th.StateDestructive, th, true).Render("second target row"),
		}
		body := destructiveConfirmCompartments(spec, destructiveBodyWidth, th, true)[1]
		if got := []string{ansi.Strip(body[0]), ansi.Strip(body[1])}; got[0] != "first target row" || got[1] != "second target row" {
			t.Errorf("the body opens with %q, want the two target rows", got)
		}
		for _, row := range body {
			if strings.Contains(ansi.Strip(row), base.targetName) {
				t.Errorf("the body still carries the single name row %q", ansi.Strip(row))
			}
		}
	})

	t.Run("it appends reportRows after the consequence rows", func(t *testing.T) {
		spec := base
		spec.reportRows = []string{headerStyle(th.AccentAttention, th, true).Render("the store refused")}
		body := destructiveConfirmCompartments(spec, destructiveBodyWidth, th, true)[1]
		if got := ansi.Strip(body[len(body)-1]); got != "the store refused" {
			t.Errorf("the body ends with %q, want the report row", got)
		}
		if got, want := ansi.Strip(body[len(body)-2]), "your sessions and your files stay."; got != want {
			t.Errorf("the row above the report reads %q, want the consequence's last row %q", got, want)
		}
		quiet := destructiveConfirmCompartments(base, destructiveBodyWidth, th, true)[1]
		if len(body) != len(quiet)+1 {
			t.Errorf("the report adds %d body rows, want exactly 1", len(body)-len(quiet))
		}
	})

	t.Run("it wraps the consequence at the width it is handed", func(t *testing.T) {
		body := destructiveConfirmCompartments(base, 24, th, true)[1]
		var wrapped []string
		for _, row := range body[2:] {
			wrapped = append(wrapped, ansi.Strip(row))
		}
		want := []string{"Removes its name and", "group from Portal. Its", "aliases, your sessions", "and your files stay."}
		if !reflect.DeepEqual(wrapped, want) {
			t.Errorf("the consequence wraps\n got: %q\nwant: %q", wrapped, want)
		}
	})
}
