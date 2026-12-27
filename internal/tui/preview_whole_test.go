package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/spawntest"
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

// pickedOver previews bravo over the whole screen, w cells wide, in a pick of those
// marked. Each session answers a burst, in a terminal that opens windows.
func pickedOver(t *testing.T, w int, marked ...string) (Model, *spawntest.FakeAdapter) {
	t.Helper()
	m, _, _ := previewedList(t, w, 36, false)
	ack := &spawntest.FakeAckChannel{}
	adapter := &spawntest.FakeAdapter{Ack: ack}
	wireBurstSeams(&m, adapter, spawn.ResolutionNative, allPresent, ack)
	m = resolveDetection(t, m, ghosttyIdentity())
	m = enterMultiSelectEmpty(t, m)
	for _, name := range marked {
		m.moveSessionCursor(name)
		m, _ = pressKeys(m, pressM)
	}
	m.moveSessionCursor("bravo")
	return openPreviewOn(t, m), adapter
}

// Enter in a pick opens what is marked, whichever way the preview is drawn, and
// never the session previewed with the marks let go.
func TestPreview_EnterInAPickOpensWhatIsMarked(t *testing.T) {
	for _, form := range []struct {
		name string
		w    int
	}{{"beside the list", 120}, {"over the whole screen", 73}} {
		t.Run(form.name, func(t *testing.T) {
			m, _ := pickedOver(t, form.w, "alpha", "charlie")
			after, cmd := pressKeys(m, keyEnter)
			if after.Selected() != "" || quits(cmd) || !after.BurstPending() {
				t.Fatalf("Enter picked %q, a burst pending %v; want alpha and charlie opening", after.Selected(), after.BurstPending())
			}
			if got := append(after.BurstExternal(), after.BurstTrigger()); !slices.Equal(slices.Sorted(slices.Values(got)), []string{"alpha", "charlie"}) {
				t.Errorf("it opens %q, want alpha and charlie", got)
			}

			one, _ := pickedOver(t, form.w, "alpha")
			if after, _ := pressKeys(one, keyEnter); after.Selected() != "alpha" {
				t.Errorf("Enter picked %q, want alpha, the one marked", after.Selected())
			}
			none, _ := pickedOver(t, form.w)
			if after, cmd := pressKeys(none, keyEnter); after.Selected() != "" || quits(cmd) || after.MultiSelectActive() {
				t.Errorf("Enter with none marked picked %q, still picking %v; want the pick over", after.Selected(), after.MultiSelectActive())
			}
		})
	}
}

func TestWholePreview_InAPickTheFooterSaysWhatEnterOpens(t *testing.T) {
	for _, tt := range []struct {
		width  int
		marked []string
		want   string
	}{
		{73, []string{"alpha", "charlie"}, "  ⏎ open 2 selected   ↑↓ next session   ␣ back to the list"},
		{50, []string{"alpha", "charlie"}, "  ⏎ open 2 selected   ␣ back to the list"},
		{73, []string{"alpha"}, "  ⏎ open 1 selected   ↑↓ next session   ␣ back to the list"},
		{73, nil, "  ⏎ stop picking   ↑↓ next session   ␣ back to the list"},
	} {
		t.Run(fmt.Sprintf("%d marked, at %d cells", len(tt.marked), tt.width), func(t *testing.T) {
			m, _ := pickedOver(t, tt.width, tt.marked...)
			m.acts = []*sessionAct{{session: Session{Name: "bravo"}, fate: dies}} // The one shown, which it isn't for.
			if got := footerOf(m); got != tt.want {
				t.Errorf("the footer reads %q, want %q", got, tt.want)
			}
			if len(tt.marked) != 1 {
				return
			}
			x := strings.Index(strings.Map(oneByte, footerOf(m)), "open")
			m, _ = pointerUpdate(t, m, tea.MouseClickMsg{X: x, Y: 35, Button: tea.MouseLeft})
			if m, _ = pointerUpdate(t, m, tea.MouseReleaseMsg{X: x, Y: 35, Button: tea.MouseLeft}); m.Selected() != "alpha" {
				t.Errorf("a tap on it picked %q, want alpha", m.Selected())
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

// The way back moves along as its session falls asleep and z goes. A tap on its way
// there still means it, by what the user saw as they reached for it.
func TestWholePreview_ATapOnTheWayBackMeansItThoughItMovedAlong(t *testing.T) {
	const w = 73
	for name, tt := range map[string]struct {
		press, lift time.Duration
		back        bool
	}{
		"tapped at once":                    {press: 100 * time.Millisecond, lift: 100 * time.Millisecond, back: true},
		"down before, and lifted long on":   {press: -time.Millisecond, lift: time.Second, back: true},
		"tapped once that had been a while": {press: moveSettle, lift: moveSettle},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, now := previewedList(t, w, 36, false)
			m = openPreviewOn(t, m)
			*now = now.Add(time.Second)
			foot := []rune(footerOf(m))
			// The last cell of it, past where it is once it has moved along.
			tap := tea.Mouse{X: len(foot) - 1, Y: 35, Button: tea.MouseLeft}
			began := *now
			at := func(d time.Duration, change func()) {
				*now = began.Add(d)
				change()
			}
			down := func() { m, _ = pointerUpdate(t, m, tea.MouseClickMsg(tap)) }
			if tt.press < 0 {
				at(tt.press, down)
			}
			at(0, func() {
				asleep := slices.Clone(m.sessions)
				asleep[0].Asleep = true
				m = asModel(t, dropCmd(m.Update(SessionsMsg{Sessions: asleep})))
			})
			if moved := []rune(footerOf(m)); !previewing(m) || len(moved) != len(foot)-len("   z snooze") {
				t.Fatalf("with its session asleep the footer reads %q, after %q", string(moved), string(foot))
			}
			if tt.press >= 0 {
				at(tt.press, down)
			}
			at(tt.lift, func() { m, _ = pointerUpdate(t, m, tea.MouseReleaseMsg(tap)) })

			if back := !previewing(m); back != tt.back {
				t.Errorf("the tap went back %v, want %v", back, tt.back)
			}
		})
	}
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
	synctest.Test(t, func(t *testing.T) {
		const why = "session alpha is not answering"
		sessions := []Session{{Name: "alpha", NotAnswering: true}, {Name: "bravo"}}
		m := listModel(t, prefs.ModeMostRecent, 73, 36, sessions, orderedCatalog())
		m.history = newPreviewHistory(historyFor(t, "hi", sessions))
		m.moveSessionCursor("alpha")
		p := ticked(t, m)
		p.press(keySpaceMsg(), keyEnter)

		rows := screen(p.Model)
		if !strings.Contains(rows[0], why) || len(rows) != 36 {
			t.Errorf("of %d rows the first is %q, want why nothing opened, over all 36", len(rows), rows[0])
		}
		if got := footerOf(p.Model); !strings.Contains(got, "back to the list") {
			t.Errorf("under it the last row reads %q, want the keys still", got)
		}
		if p.press(keyDown); !p.says(why) {
			t.Error("a key at once took it down unread")
		}
		if p.after(3 * time.Second); p.says(why) || p.owed() != 0 {
			t.Errorf("read and answered, %d are owed and it draws:\n%s", p.owed(), drawn(p.Model))
		}
	})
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

// A snooze that fails says why where the one looking at the preview reads it, and
// counts as told as one said over the list does.
func TestWholePreview_SaysWhyASnoozeFailed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const why = "Couldn't snooze alpha: it isn't answering. It's still running."
		m, _, _ := previewedList(t, 73, 36, false)
		m.sessionSnoozer, m.sessionLister = &snoozerStub{err: errors.New(why)}, &stepListerStub{steps: [][]Session{m.sessions}}
		p := ticked(t, openPreviewOn(t, m))

		p.press(keyRune('z'))

		if rows := screen(p.Model); !strings.Contains(rows[0], why) || len(rows) != 36 || !previewing(p.Model) {
			t.Fatalf("of %d rows the first is %q, want why, over the preview still", len(rows), rows[0])
		}
		if p.press(keyDown); p.owed() != 1 || !p.says(why) {
			t.Errorf("answered at once, %d are owed, want it said until it has been read", p.owed())
		}
		if p.after(3 * time.Second); p.owed() != 0 || p.says(why) {
			t.Errorf("read and answered, %d are owed and it draws:\n%s", p.owed(), drawn(p.Model))
		}
	})
}

// What stands over the list doesn't stand over the preview, so a failure said there is
// told there, whatever the list would say in its place.
func TestWholePreview_CountsAFailureAsToldThoughTheListWouldSayAnother(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := previewedList(t, 73, 36, false)
		m.saves = []*underWay{{act: saving("harbour's new name"), naming: naming{was: "harbour", now: "quay"}, refused: true}}
		if m.failures.add(errDisk); !strings.Contains(drawn(m), "Still saving harbour's new name…") {
			t.Fatalf("the list says something else:\n%s", drawn(m))
		}
		p := ticked(t, m)
		p.press(keySpaceMsg(), keyDown)
		if !p.says(errDisk.Error()) {
			t.Fatalf("it doesn't say why:\n%s", drawn(p.Model))
		}
		p.after(3 * time.Second)
		if p.press(keyDown); p.failures.said() != "" || p.says(errDisk.Error()) {
			t.Errorf("read and answered, %q is still to be told and it draws:\n%s", p.failures.said(), drawn(p.Model))
		}
	})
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
func TestSignpost_WatchesTheSessionWhateverHidesItsRow(t *testing.T) {
	m, _, _ := byGroupModel(t, "Lumen")
	m.history = newPreviewHistory(keymapParityHistory{})
	m = resizedTo(t, m, 160, 40)
	m.signpost.session, m.modal = m.rowOf("chart"), modalSignpost
	at := idOf(m.sessionList.SelectedItem())

	m, _ = pressKeys(m, keySpaceMsg())
	if m.previewForm() != previewWhole || m.preview.session != "chart" {
		t.Fatalf("it is in form %d on %q, want chart over the whole screen", m.previewForm(), m.preview.session)
	}
	if opened, _ := pressKeys(m, keyEnter); opened.Selected() != "chart" {
		t.Errorf("Enter opened %q, want the session watched", opened.Selected())
	}
	m, _ = pressKeys(m, keyEsc)
	if m.modal != modalSignpost || m.signpost.session.Name != "chart" || idOf(m.sessionList.SelectedItem()) != at {
		t.Errorf("esc led to modal %v on %q, the cursor on %+v; want the taken modal again", m.modal, m.signpost.session.Name, idOf(m.sessionList.SelectedItem()))
	}
}

// A watch whose session something becomes of hears no key for a moment. A tap is of what
// the footer drew, so it acts all the same.
func TestSignpost_ATapActsAsItsWatchTurns(t *testing.T) {
	m, _, _ := byGroupModel(t, "Lumen")
	m.history = newPreviewHistory(keymapParityHistory{})
	m = resizedTo(t, m, 73, 40)
	m.signpost.session, m.modal = m.rowOf("chart"), modalSignpost
	m, _ = pressKeys(m, keySpaceMsg())
	m.unheard = m.clock().Add(moveSettle)

	if stepped, _ := pressKeys(m, keyDown); idOf(stepped.highlighted()).key != "chart" {
		t.Fatalf("the arrow stepped to %v, want it unheard", idOf(stepped.highlighted()))
	}
	if stepped := asModel(t, dropCmd(m.keyTapped(place{id: idOf(m.highlighted()), press: stepPreviewed.press}))); idOf(stepped.highlighted()).key == "chart" {
		t.Error("the tap on next did nothing")
	}
}
