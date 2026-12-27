package capture

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// The preview over the world the list was designed over. Each .vt in
// testdata/screens is the screen the design has "duplicate invoices" show, as
// zmx would answer it, on the terminal it's sized for.

// previewed opens the preview of the session under fx's cursor, showing the
// screen kept in screen.
func previewed(fx *Fixture, name, screen string, frame Size) *Fixture {
	fx.name, fx.frame = name, frame
	fx.historyFile = screenFile(screen)
	fx.captureKeys, fx.landsLastKeyRead = []tea.KeyPressMsg{{Code: tea.KeySpace}}, true
	return fx
}

func screenFile(name string) string {
	_, self, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(self), "testdata", "screens", name+".vt")
}

// deskSize is a desk's terminal, the widest the design was drawn at.
var deskSize = Size{Width: 173, Height: 53}

func previewBesideFixture() *Fixture {
	return previewed(sessionsByStateFixture(), "preview-beside", "wide", deskSize)
}

// The session is drawn at a wider terminal's size, so it's cut at the box's
// edge, and shows its foot.
func previewBesideTabletFixture() *Fixture {
	return previewed(sessionsByStateFixture(), "preview-beside-tablet", "tablet", tabletSize)
}

// On a phone, a screen too narrow for the two side by side is all the preview's.
func previewPhoneFixture() *Fixture {
	return previewed(sessionsByStateFixture(), "preview-phone", "phone", phoneSize)
}

// Help over the phone's preview, which shows around it.
func previewHelpPhoneFixture() *Fixture {
	fx := previewed(sessionsByStateFixture(), "preview-help-phone", "phone", phoneSize)
	fx.width, fx.height = phoneSize.Width, phoneSize.Height
	fx.captureKeys = append(fx.captureKeys, keyRune('?'))
	fx.landsLastKeyRead, fx.landsEveryRead = false, true
	return fx
}

// Two marked in a pick, the preview over them: its footer says enter opens those.
func previewPickingPhoneFixture() *Fixture {
	fx := previewed(sessionsByStateFixture(), "preview-picking-phone", "phone", phoneSize)
	fx.captureKeys = slices.Concat(keysTyping("m"), []tea.KeyPressMsg{arrowDown()}, keysTyping("m"), fx.captureKeys)
	return fx
}

// Too narrow for every key the footer has, so the snooze goes and the way back is kept.
func previewNarrowFixture() *Fixture {
	narrow := Size{Width: 40, Height: 30}
	fx := previewed(sessionsByStateFixture(), "preview-narrow", "wide", narrow)
	fx.width, fx.height = narrow.Width, narrow.Height
	return fx
}

// The box has nothing to show of a group, so it says so.
func previewOfAHeadingFixture() *Fixture {
	fx := previewed(sessionsByGroupFixture(), "preview-of-a-heading", "tablet", tabletSize)
	fx.initialCursor = "cost alert overnight"
	fx.captureKeys = []tea.KeyPressMsg{{Code: tea.KeySpace}, {Code: tea.KeyUp}}
	return fx
}

func previewColourlessFixture() *Fixture {
	fx := previewed(sessionsByStateFixture(), "preview-colourless", "tablet", tabletSize)
	fx.noColor = true
	return fx
}

// A session that answers nothing, which its row and its preview both say.
func previewNotAnsweringFixture() *Fixture {
	fx := previewed(sessionsByStateFixture(), "preview-not-answering", "tablet", tabletSize)
	fx.Lister.sessions[0].NotAnswering = true
	fx.landsLastKeyRead = false
	return fx
}

// Text the box's edge falls in the middle of: characters two cells wide, one
// step out from row to row, and a colour that would run on past it. Keycaps are
// two cells that start with an ASCII character, in what a session prints and in
// a label.
func previewCutFixture() *Fixture {
	fx := previewed(sessionsByStateFixture(), "preview-cut", "tablet", tabletSize)
	fx.historyFile = ""
	var rows []string
	for i := range 12 {
		rows = append(rows, strings.Repeat(".", i)+"\x1b[38;5;0;48;5;2m"+strings.Repeat("漢字", 40)+"\x1b[0m")
	}
	for i := range 6 {
		rows = append(rows, strings.Repeat(".", i)+strings.Repeat("1️⃣2️⃣#️⃣", 30))
	}
	fx.history = strings.Join(rows, "\r\n")
	fx.Lister.sessions[0].Label = "1️⃣ duplicate invoices, 2️⃣ the refunds they led to, 3️⃣ a note to whoever paid twice"
	return fx
}

// previewFixtures are the fixtures of this file.
func previewFixtures() []func() *Fixture {
	return []func() *Fixture{
		previewBesideFixture,
		previewBesideTabletFixture,
		previewPhoneFixture,
		previewHelpPhoneFixture,
		previewPickingPhoneFixture,
		previewNarrowFixture,
		previewOfAHeadingFixture,
		previewColourlessFixture,
		previewNotAnsweringFixture,
		previewCutFixture,
	}
}
