package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/theme"
)

// previewKeeper keeps whether the preview is open, noting each time it's told.
type previewKeeper struct {
	told []bool
	err  error
}

func (k *previewKeeper) SavePreviewOpen(open bool) error {
	k.told = append(k.told, open)
	return k.err
}

// previewedList is a settled picker w by h over three sessions by most recent,
// each with a long history, and what keeps whether its preview is open, which
// kept says it was. The clock is the test's.
func previewedList(t *testing.T, w, h int, kept bool) (Model, *previewKeeper, *time.Time) {
	t.Helper()
	sessions := stepSessions("alpha", "bravo", "charlie")
	keeper, now := &previewKeeper{}, testNow
	m := Build(Deps{
		Lister: fakeLister{}, Theme: theme.ConstantNomination(testDarkTheme(t)), InitialMode: prefs.ModeMostRecent,
		History: historyFor(t, numbered(1, 200), sessions), PreviewOpen: kept, PreviewPersister: keeper,
	})
	m.now = func() time.Time { return now }
	m = resizedTo(t, m, w, h)
	m = asModel(t, dropCmd(m.Update(SessionsMsg{Sessions: sessions})))
	return stood(asModel(t, dropCmd(m.Update(ProjectsLoadedMsg{})))), keeper, &now
}

func first(m Model, _ tea.Cmd) Model { return m }

// screen is what m draws, as text.
func screen(m Model) []string { return strings.Split(ansi.Strip(m.View().Content), "\n") }

// From 100 cells the two stand side by side, the list keeping 46 of them, or 64
// from 150, and under 100 the preview has the screen.
func TestPreview_SharesTheScreenByItsWidth(t *testing.T) {
	for _, tt := range []struct{ width, box int }{{99, 0}, {100, 47}, {108, 47}, {149, 47}, {150, 65}, {173, 65}, {230, 65}} {
		t.Run(fmt.Sprintf("at %d cells", tt.width), func(t *testing.T) {
			m, _, _ := previewedList(t, tt.width, 30, false)
			m = openPreviewOn(t, m)

			rows := screen(m)
			top := slices.IndexFunc(rows, func(row string) bool { return strings.Contains(row, "╭─ ◉ preview alpha ") })
			if top < 0 {
				t.Fatalf("no box in:\n%s", strings.Join(rows, "\n"))
			}
			before, _, _ := strings.Cut(rows[top], "╭")
			if at := lipgloss.Width(before); at != tt.box {
				t.Errorf("the box begins at column %d, want %d", at, tt.box)
			}
			gutter := Hinset
			if tt.box == 0 {
				gutter = 0
			}
			if end := lipgloss.Width(strings.TrimRight(rows[top], " ")); end != tt.width-gutter {
				t.Errorf("the box ends at column %d, want %d", end, tt.width-gutter)
			}
			for i, row := range rows {
				if w := lipgloss.Width(row); w != tt.width {
					t.Errorf("row %d is %d cells, want %d", i, w, tt.width)
				}
			}
		})
	}
}

// What a row says goes by the list's own width, whatever the terminal's.
func TestPreview_TheListBesideItSaysWhatItHasRoomFor(t *testing.T) {
	for width, places := range map[int]bool{149: false, 150: true} {
		m := listModel(t, prefs.ModeMostRecent, width, 30, orderedSessions(), orderedCatalog())
		m.history = newPreviewHistory(keymapParityHistory{})
		if text := listText(m); !strings.Contains(text, "asking") {
			t.Fatalf("fixture: at %d cells, alone, no row gives its state a word:\n%s", width, text)
		}
		m, _ = pressKeys(m, keySpaceMsg())
		text := listText(m)
		if strings.Contains(text, "asking") {
			t.Errorf("at %d cells, beside a preview, a row gives its state a word:\n%s", width, text)
		}
		if got := strings.Contains(text, "acme/api"); got != places {
			t.Errorf("at %d cells, rows say where their sessions live: %v, want %v:\n%s", width, got, places, text)
		}
	}
}

// Across 100 and 150 cells, or as a phone is turned on its side, an open preview
// stays open on its session, at its place, and reads nothing for it.
func TestPreview_StaysOpenAsTheTerminalIsResized(t *testing.T) {
	m, _, _ := previewedList(t, 173, 53, false)
	m = openPreviewOn(t, m)
	m, _ = pressKeys(m, keyDown, shiftUp, shiftUp)
	m = landRead(t, m, m.watchPreview(0))
	line := m.preview.top

	for _, tt := range []struct {
		w, h int
		want previewForm
	}{
		{149, 53, previewBeside}, {100, 30, previewBeside}, {99, 30, previewWhole}, {73, 36, previewWhole},
		{138, 30, previewBeside}, {138, 15, previewBeside}, {73, 36, previewWhole}, {20, 8, previewWhole}, {173, 53, previewBeside},
	} {
		m = resizedTo(t, m, tt.w, tt.h)
		if m.previewForm() != tt.want || m.preview.session != "bravo" || m.preview.top != line {
			t.Fatalf("at %dx%d it is in form %d on %q from line %d, want %d on bravo from line %d",
				tt.w, tt.h, m.previewForm(), m.preview.session, m.preview.top, tt.want, line)
		}
		if _, ok := m.selectedSessionItem(); !ok {
			t.Fatalf("at %dx%d the cursor is on no session", tt.w, tt.h)
		}
	}
}

func TestPreview_WhetherItIsOpenIsKept(t *testing.T) {
	t.Run("opened and closed beside the list, each time", func(t *testing.T) {
		m, keeper, _ := previewedList(t, 120, 30, false)
		pressKeys(m, keySpaceMsg(), keySpaceMsg())
		if !slices.Equal(keeper.told, []bool{true, false}) {
			t.Errorf("it was told %v, want open then closed", keeper.told)
		}
	})

	t.Run("over the whole screen, it is a look, and isn't", func(t *testing.T) {
		m, keeper, _ := previewedList(t, 73, 36, false)
		pressKeys(m, keySpaceMsg(), keySpaceMsg())
		if len(keeper.told) != 0 {
			t.Errorf("it was told %v, want nothing", keeper.told)
		}
	})

	t.Run("a write that fails stops nothing", func(t *testing.T) {
		m, keeper, _ := previewedList(t, 120, 30, false)
		keeper.err = errors.New("read-only file system")
		if m, _ = pressKeys(m, keySpaceMsg()); !previewing(m) {
			t.Error("the preview didn't open")
		}
	})

	t.Run("the picker opens with it closed by default", func(t *testing.T) {
		if m, _, _ := previewedList(t, 120, 30, false); previewing(m) {
			t.Error("the preview is open")
		}
	})

	t.Run("left open, the next picker opens with it beside the list", func(t *testing.T) {
		m, _, _ := previewedList(t, 120, 30, true)
		if m.previewForm() != previewBeside || m.preview.session != "alpha" {
			t.Errorf("it is in form %d on %q, want beside the list on alpha", m.previewForm(), m.preview.session)
		}
		m, _ = pressKeys(m, keySpaceMsg())
		if m = resizedTo(t, m, 160, 40); previewing(m) {
			t.Error("closed, it opened again as the terminal grew")
		}
	})

	t.Run("left open, a phone's picker opens on its list, and shows it once turned on its side", func(t *testing.T) {
		m, _, _ := previewedList(t, 73, 36, true)
		if previewing(m) {
			t.Fatal("it hides the list as the picker opens")
		}
		if m = resizedTo(t, m, 138, 30); m.previewForm() != previewBeside {
			t.Errorf("turned, it is in form %d, want beside the list", m.previewForm())
		}
	})

	t.Run("a look on a phone leaves what was kept as it was", func(t *testing.T) {
		m, _, _ := previewedList(t, 73, 36, true)
		m, _ = pressKeys(m, keySpaceMsg(), keySpaceMsg())
		if previewing(m) {
			t.Fatal("it is open still")
		}
		if m = resizedTo(t, m, 138, 30); m.previewForm() != previewBeside {
			t.Errorf("turned, it is in form %d, want beside the list, as it was left", m.previewForm())
		}
	})
}

// With nothing to show, or a name half typed, a preview losing its room gives
// way to the list, and comes back with the room.
func TestPreview_GivesWayToTheListAUserIsBusyWith(t *testing.T) {
	t.Run("a filter half typed", func(t *testing.T) {
		m, _, _ := previewedList(t, 120, 30, false)
		m, _ = pressKeys(m, keySpaceMsg(), keyRune('/'), keyRune('b'))
		if m = resizedTo(t, m, 73, 36); previewing(m) {
			t.Error("it hides the filter being typed")
		}
		if m = resizedTo(t, m, 120, 30); !previewing(m) {
			t.Error("with room again, it isn't back")
		}
		if m, _ = pressKeys(m, keyEnter); m.preview.session != "bravo" {
			t.Errorf("gone to the match, it is of %q, want bravo", m.preview.session)
		}
	})

	for name, busy := range map[string]func(*Model){
		"marked sessions opening": func(m *Model) { WithInitialBurstOpening(1, 3)(m) },
		"the banner of a refusal": func(m *Model) { WithInitialGoneFlagged([]string{"bravo"})(m) },
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := previewedList(t, 120, 30, false)
			m, _ = pressKeys(m, keySpaceMsg())
			m.multiSelectMode = true
			busy(&m)
			if m = resizedTo(t, m, 73, 36); previewing(m) {
				t.Error("it hides what is under way")
			}
			if m = resizedTo(t, m, 120, 30); !previewing(m) {
				t.Error("with room again, it stays shut")
			}
		})
	}

	t.Run("a group's heading", func(t *testing.T) {
		m, _, _ := byGroupModel(t)
		m.history = newPreviewHistory(keymapParityHistory{})
		m = resizedTo(t, m, 120, 40)
		m.sessionList.moveTo(lineID{lineGroup, "acme"})
		m, _ = pressKeys(m, keySpaceMsg())
		if text := strings.Join(screen(m), "\n"); !strings.Contains(text, previewNoSession) {
			t.Errorf("beside a heading it says nothing of there being no session:\n%s", text)
		}
		if m = resizedTo(t, m, 73, 36); previewing(m) {
			t.Error("it hides the list with nothing to show")
		}
		if m, _ = pressKeys(m, keySpaceMsg()); previewing(m) {
			t.Error("Space on a heading opened it over the list, with nothing to show")
		}
	})
}

// Keys and taps mean other things on the list than on a preview over it: one on
// its way as the list came back out does nothing.
func TestPreview_AKeyMeantForItDoesNothingToTheListBeneath(t *testing.T) {
	gone := func(t *testing.T) (Model, *time.Time) {
		t.Helper()
		m, _, now := previewedList(t, 73, 36, false)
		m, _ = pressKeys(m, keySpaceMsg())
		*now = now.Add(time.Second)
		m = resizedTo(t, m, 120, 36)
		if m.previewForm() != previewBeside {
			t.Fatalf("fixture: resized, it is in form %d", m.previewForm())
		}
		return m, now
	}
	for name, key := range map[string]tea.KeyPressMsg{"esc leaves the picker": keyEsc, "␣ closes the preview": keySpaceMsg()} {
		t.Run(name, func(t *testing.T) {
			m, now := gone(t)
			m, cmd := pressKeys(m, key)
			if quits(cmd) || !previewing(m) {
				t.Errorf("pressed as the list came out, quits %v, previewing %v; want nothing done", quits(cmd), previewing(m))
			}
			*now = now.Add(moveSettle)
			if m, cmd = pressKeys(m, key); !quits(cmd) && previewing(m) {
				t.Error("pressed a moment on, it did nothing")
			}
		})
	}

	t.Run("a tap opens no session", func(t *testing.T) {
		m, now := gone(t)
		y := screenRowOf(t, m, "bravo")
		if m, _ = tapAt(t, m, y); m.Selected() != "" {
			t.Errorf("tapped as the list came out, it opened %s", m.Selected())
		}
		*now = now.Add(moveSettle)
		if m, _ = tapAt(t, m, y); m.Selected() != "bravo" {
			t.Errorf("tapped a moment on, it opened %q, want bravo", m.Selected())
		}
	})
}

// The box opens and closes by the user's own key, so what they do next is meant
// for the list as it then is, though it had moved only a moment before.
func TestPreview_ATapAfterItOpensOrClosesIsMeantForTheListAsItIsNow(t *testing.T) {
	for _, open := range []bool{false, true} {
		m, _, _ := previewedList(t, 120, 30, open)
		m.moveSessionCursor("charlie")
		bravo := screenRowOf(t, m, "bravo")
		m = listed(t, m, without(m.sessions, "alpha"))
		if tapped, _ := tapAt(t, m, bravo); tapped.Selected() != "bravo" {
			t.Fatalf("open %v: as the list moved, a tap where bravo was opened %q", open, tapped.Selected())
		}

		m, _ = pressKeys(m, keySpaceMsg())

		if previewing(m) == open {
			t.Fatalf("open %v: ␣ left it so", open)
		}
		if tapped, _ := tapAt(t, m, bravo); tapped.Selected() != "charlie" {
			t.Errorf("open %v: after ␣ a tap where bravo was opened %q, want charlie, which is there now", open, tapped.Selected())
		}
	}
}

func TestPreview_ATapOnItsBoxOpensNothing(t *testing.T) {
	m, _, _ := previewedList(t, 120, 30, false)
	m = openPreviewOn(t, m)
	y := screenRowOf(t, m, "bravo")
	box := Hinset + m.listWidth()

	for _, tt := range []struct {
		name          string
		press, letsGo int
		want          string
	}{
		{"on the row, to its last cell", box - 1, box - 1, "bravo"},
		{"on the box", box, box, ""},
		{"far into the box", box + 30, box + 30, ""},
		{"from the row onto the box", box - 1, box + 1, ""},
		{"from the box onto the row", box + 1, box - 1, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tapped, _ := pointerUpdate(t, m, tea.MouseClickMsg{X: tt.press, Y: y, Button: tea.MouseLeft})
			tapped, _ = pointerUpdate(t, tapped, tea.MouseReleaseMsg{X: tt.letsGo, Y: y, Button: tea.MouseLeft})
			if tapped.Selected() != tt.want {
				t.Errorf("it opened %q, want %q", tapped.Selected(), tt.want)
			}
		})
	}
}

func TestPreview_TheWheelMovesWhatItIsOver(t *testing.T) {
	m, _, _ := previewedList(t, 120, 30, false)
	m = openPreviewOn(t, m)
	openedASettleAgo(&m)
	foot := previewTop(m)

	overBox, _ := pointerUpdate(t, m, tea.MouseWheelMsg{X: 100, Y: 10, Button: tea.MouseWheelUp})
	if previewTop(overBox) != foot-wheelLines || overBox.sessionList.Index() != 0 {
		t.Errorf("over the box: from line %d, the cursor on row %d; want line %d and the cursor left alone",
			previewTop(overBox), overBox.sessionList.Index(), foot-wheelLines)
	}
	overList, _ := pointerUpdate(t, m, tea.MouseWheelMsg{X: 10, Y: 10, Button: tea.MouseWheelUp})
	if overList.sessionList.Index() != 1 {
		t.Errorf("over the list: the cursor is on row %d, want the next", overList.sessionList.Index())
	}
}

// Its own keys are the footer's while it is open, whatever else is named there.
func TestPreview_TheFooterSaysWhatSpaceDoes(t *testing.T) {
	m, _, _ := previewedList(t, 120, 30, false)
	for _, tt := range []struct {
		how, want string
		keys      []tea.KeyPressMsg
	}{
		{"closed", "␣ preview", nil},
		{"open", "␣ close preview", []tea.KeyPressMsg{keySpaceMsg()}},
		{"picking, open", "␣ close preview", []tea.KeyPressMsg{keySpaceMsg(), keyRune('m')}},
	} {
		at, _ := pressKeys(m, tt.keys...)
		if foot := screen(at); !strings.Contains(foot[len(foot)-1], tt.want) {
			t.Errorf("%s, the footer reads %q, want %q", tt.how, foot[len(foot)-1], tt.want)
		}
	}
}

// What stands in for the rows keeps to the list's width as they do, at every
// width the two share.
func TestPreview_AFilterNothingMatchesKeepsToTheList(t *testing.T) {
	for _, query := range []string{"zq", strings.Repeat("invoices sent twice ", 5), strings.Repeat("zq", 60)} {
		for _, width := range []int{99, 100, 108, 149, 150, 173} {
			m, _, _ := previewedList(t, width, 24, true)
			m, _ = pressKeys(m, keySlash)
			for _, r := range query {
				m, _ = pressKeys(m, keyRune(r))
			}
			if !m.sessionListNoMatches() {
				t.Fatalf("%q matches a session", query)
			}
			for i, row := range screen(m) {
				if w := ansi.StringWidth(row); w > width {
					t.Errorf("at %d cells, filtering for %q, row %d is %d cells", width, query, i, w)
				}
			}
			if text := strings.Join(screen(m), "\n"); !strings.Contains(text, "esc to clear") {
				t.Errorf("at %d cells the way out isn't said:\n%s", width, text)
			}
		}
	}
}

// With the last match gone the box has the keys again, so there Esc clears it, as it says,
// the preview beside the list or not.
func TestPreview_EscIsTheBoxsAgainWithNoMatchLeft(t *testing.T) {
	m, _, _ := previewedList(t, 120, 30, true)
	m, _ = pressKeys(m, keySlash, keyRune('b'), keyTab)
	m = stood(listed(t, m, without(m.sessions, "bravo")))
	if text := strings.Join(screen(m), "\n"); !strings.Contains(text, "esc to clear the filter") {
		t.Errorf("want the way out said:\n%s", text)
	}
	if m, _ = pressKeys(m, keyEsc); m.finding() || m.previewForm() != previewBeside {
		t.Errorf("esc leaves it finding %v, the preview in form %d; want the filter alone gone", m.finding(), m.previewForm())
	}
}

// A row that comes out too wide by some other fault still leaves the box whole.
func TestPreview_ARowTooWideNeverReachesTheBox(t *testing.T) {
	m, _, _ := previewedList(t, 120, 30, true)
	list := slices.Repeat([]string{strings.Repeat("wide ", 40)}, m.sessionList.Height())
	for i, row := range m.besideList(list) {
		if got, want := ansi.StringWidth(row), m.contentWidth(); got != want {
			t.Errorf("row %d is %d cells, want %d", i, got, want)
		}
	}
}
