package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
)

func footerOf(m Model) string {
	rows := screen(m)
	return strings.TrimRight(rows[len(rows)-1], " ")
}

// The way back is always named, since someone who only taps has no other; the
// rest go from the right as the screen narrows.
func TestWholePreview_TheFooterAlwaysNamesTheWayBack(t *testing.T) {
	for width, want := range map[int]string{
		99: "  ⏎ open   ↑↓ next session   z snooze   ␣ back to the list",
		60: "  ⏎ open   ↑↓ next session   z snooze   ␣ back to the list",
		59: "  ⏎ open   ↑↓ next session   ␣ back to the list",
		50: "  ⏎ open   ↑↓ next session   ␣ back to the list",
		48: "  ⏎ open   ␣ back to the list",
		30: "  ␣ back to the list",
		20: "  ␣ back to the list",
	} {
		t.Run(fmt.Sprintf("at %d cells", width), func(t *testing.T) {
			m, _, _ := previewedList(t, width, 30, false)
			if got := footerOf(openPreviewOn(t, m)); got != want {
				t.Errorf("the footer reads %q, want %q", got, want)
			}
		})
	}
}

// Whoever only taps can do all the footer names, and nothing by tapping what
// the session drew.
func TestWholePreview_ATapDoesWhatTheKeyItLandsOnDoes(t *testing.T) {
	m, _, _ := previewedList(t, 73, 36, false)
	m = openPreviewOn(t, m)
	snoozer := &snoozerStub{}
	m.sessionSnoozer = snoozer
	const foot = 35
	tapped := func(x, y int) Model {
		after, _ := pointerUpdate(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		after, _ = pointerUpdate(t, after, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
		return after
	}
	column := func(text string) int {
		return strings.Index(strings.Map(oneByte, footerOf(m)), strings.Map(oneByte, text))
	}

	for _, y := range []int{foot, foot - 1} {
		if got := tapped(column("open"), y); got.Selected() != "alpha" {
			t.Errorf("row %d: a tap on open picked %q, want alpha", y, got.Selected())
		}
		if got := tapped(column("next"), y); got.preview.session != "bravo" || !previewing(got) {
			t.Errorf("row %d: a tap on next session previews %q, want bravo", y, got.preview.session)
		}
		if got := tapped(column("back"), y); previewing(got) || got.Selected() != "" {
			t.Errorf("row %d: a tap on back to the list left it open, or opened %q", y, got.Selected())
		}
	}
	if got := snoozer.snoozed(tapped(column("snooze"), foot)); len(got) != 1 {
		t.Errorf("a tap on snooze asked for %v, want alpha snoozed", got)
	}
	for y := range foot - 1 {
		if got := tapped(10, y); got.Selected() != "" || !previewing(got) || got.preview.session != "alpha" {
			t.Fatalf("a tap on row %d did something: selected %q, previewing %v", y, got.Selected(), previewing(got))
		}
	}
	if got := tapped(72, foot); !previewing(got) {
		t.Error("a tap past the footer's keys closed the preview")
	}

	press, _ := pointerUpdate(t, m, tea.MouseClickMsg{X: column("back"), Y: foot, Button: tea.MouseLeft})
	if slid, _ := pointerUpdate(t, press, tea.MouseReleaseMsg{X: column("open"), Y: foot, Button: tea.MouseLeft}); !previewing(slid) || slid.Selected() != "" {
		t.Error("a press on one key let go on another did something")
	}
}

// oneByte has each rune take a byte, so an index into text is its column.
func oneByte(r rune) rune {
	if r > 127 {
		return '*'
	}
	return r
}

// The list's other keys act on a row no one can see from here.
func TestWholePreview_TheListsOtherKeysDoNothing(t *testing.T) {
	for _, key := range "krnesghmxtq/jwp" {
		t.Run(string(key), func(t *testing.T) {
			m, _, _ := previewedList(t, 73, 36, false)
			m.sessionKiller, m.sessionLabeller, m.sessionCreator = &killerStub{}, &recordingLabeller{}, sessionsGuardCreator{}
			m = openPreviewOn(t, m)
			before := strings.Join(screen(m), "\n")

			m, cmd := pressKeys(m, keyRune(key))

			if after := strings.Join(screen(m), "\n"); cmd != nil || after != before {
				t.Errorf("%c did something: a command %v, the screen\n%s", key, cmd != nil, after)
			}
		})
	}
}

func TestWholePreview_ArrowsStepToTheNextSessionOverWhatIsNone(t *testing.T) {
	m, _, _ := byGroupModel(t)
	m.history = newPreviewHistory(keymapParityHistory{})
	m = resizedTo(t, m, 73, 36)
	m.moveSessionCursor("chart")
	m, _ = pressKeys(m, keySpaceMsg())

	// Under chart is Lumen's line of the asleep, then the heading of no group.
	for _, want := range []struct {
		key     tea.KeyPressMsg
		session string
	}{{keyDown, "draft"}, {keyUp, "chart"}, {keyUp, "hero"}, {keyDown, "chart"}} {
		if m, _ = pressKeys(m, want.key); m.preview.session != want.session || !previewing(m) {
			t.Fatalf("%s previews %q, want %q", want.key, m.preview.session, want.session)
		}
	}
	if m, _ = pressKeys(m, keySpaceMsg()); selectedSessionName(t, m) != "chart" {
		t.Errorf("back on the list the cursor is on %q, want the session last previewed", selectedSessionName(t, m))
	}
}

func TestWholePreview_SaysWhyAKeyPressedThereDidNothing(t *testing.T) {
	sessions := []Session{{Name: "alpha", NotAnswering: true}, {Name: "bravo"}}
	m := listModel(t, prefs.ModeMostRecent, 73, 36, sessions, orderedCatalog())
	m.history = newPreviewHistory(historyFor(t, "hi", sessions))
	m.moveSessionCursor("alpha")
	m, _ = pressKeys(m, keySpaceMsg(), keyEnter)

	rows := screen(m)
	if !strings.Contains(rows[0], "session alpha is not answering") || len(rows) != 36 {
		t.Errorf("of %d rows the first is %q, want why nothing opened, over all 36", len(rows), rows[0])
	}
	if got := footerOf(m); !strings.Contains(got, "back to the list") {
		t.Errorf("under it the last row reads %q, want the keys still", got)
	}
}

func TestWholePreview_HelpNamesItsKeysAlone(t *testing.T) {
	m, _, _ := previewedList(t, 73, 36, false)
	m, _ = pressKeys(openPreviewOn(t, m), keyRune('?'))
	text := strings.Join(screen(m), "\n")
	for _, want := range []string{"⇧↑/↓", "^↑/↓", "Home/End", "Back to the list", "esc", "Snooze the session"} {
		if !strings.Contains(text, want) {
			t.Errorf("its help doesn't say %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Kill the session") {
		t.Errorf("its help names a key that does nothing there:\n%s", text)
	}
	if m, _ = pressKeys(m, keyEsc); m.previewForm() != previewWhole || m.modal != modalNone {
		t.Error("esc from its help left the preview")
	}
}

// Snoozing from it goes on to the next session, as from the list.
func TestWholePreview_SnoozeGoesOnToTheNextSession(t *testing.T) {
	m, _, _ := previewedList(t, 73, 36, false)
	snoozer := &snoozerStub{}
	m.sessionSnoozer = snoozer
	m, _ = pressKeys(openPreviewOn(t, m), keyRune('z'))
	if len(snoozer.snoozed(m)) != 1 || m.preview.session != "bravo" || !previewing(m) {
		t.Errorf("snoozed %v, now previewing %q; want alpha snoozed and bravo shown", snoozer.snoozed(m), m.preview.session)
	}
}

// With its session gone and none left to show, the list is back, and says so.
func TestWholePreview_ClosesOnceThereIsNoSessionToShow(t *testing.T) {
	m, _, now := previewedList(t, 73, 36, false)
	m = openPreviewOn(t, m)
	*now = now.Add(time.Second)
	m = listed(t, m, nil)
	if previewing(m) {
		t.Fatal("it is open with nothing listed")
	}
	if _, cmd := pressKeys(m, keyEsc); quits(cmd) {
		t.Error("esc pressed as it went left the picker")
	}
}

// The taken session is watched over the whole screen, whatever the terminal's
// width, whatever hides its row.
func TestTaken_WatchesTheSessionWhateverHidesItsRow(t *testing.T) {
	m, _, _ := byGroupModel(t, "Lumen")
	m.history = newPreviewHistory(keymapParityHistory{})
	m = resizedTo(t, m, 160, 40)
	m.takenSession, m.modal = m.rowOf("chart"), modalTaken
	at := idOf(m.sessionList.SelectedItem())

	m, _ = pressKeys(m, keySpaceMsg())
	if m.previewForm() != previewWhole || m.preview.session != "chart" {
		t.Fatalf("it is in form %d on %q, want chart over the whole screen", m.previewForm(), m.preview.session)
	}
	if opened, _ := pressKeys(m, keyEnter); opened.Selected() != "chart" {
		t.Errorf("Enter opened %q, want the session watched", opened.Selected())
	}
	m, _ = pressKeys(m, keyEsc)
	if m.modal != modalTaken || m.takenSession.Name != "chart" || idOf(m.sessionList.SelectedItem()) != at {
		t.Errorf("esc led to modal %v on %q, the cursor on %+v; want the taken modal again", m.modal, m.takenSession.Name, idOf(m.sessionList.SelectedItem()))
	}
}
