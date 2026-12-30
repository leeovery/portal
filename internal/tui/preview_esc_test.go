package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// besideStage is the groups' stage with the preview open beside the list, on queue.
func besideStage(t *testing.T) Model {
	t.Helper()
	m := does(t, groupsStage().openGroups(t, "queue"), keyEsc)
	return openedBeside(t, m)
}

func openedBeside(t *testing.T, m Model) Model {
	t.Helper()
	m.history = newPreviewHistory(keymapParityHistory{})
	if m, _ = pressKeys(resizedTo(t, m, 120, 40), keySpaceMsg()); m.previewForm() != previewBeside {
		t.Fatalf("fixture: the preview is in form %d", m.previewForm())
	}
	return stood(m)
}

func TestPreview_EscClosesItInEitherFormAndIsKeptAsSpaceIs(t *testing.T) {
	for name, tt := range map[string]struct {
		width int
		told  []bool
	}{
		"beside the list":       {120, []bool{true, false}},
		"over the whole screen": {73, nil},
	} {
		t.Run(name, func(t *testing.T) {
			m, keeper, _ := previewedList(t, tt.width, 30, false)
			m, _ = pressKeys(openPreviewOn(t, m), keyDown)

			m, cmd := pressKeys(m, keyEsc)
			if previewing(m) || quits(cmd) || selectedSessionName(t, m) != "bravo" {
				t.Fatalf("esc left it open %v, quit %v, on %q; want it closed alone, on bravo", previewing(m), quits(cmd), selectedSessionName(t, m))
			}
			if !slices.Equal(keeper.told, tt.told) {
				t.Errorf("it was told %v, want %v", keeper.told, tt.told)
			}
			if previewing(resizedTo(t, m, 160, 40)) {
				t.Error("closed, it opened again as the terminal grew")
			}
			if _, cmd = pressKeys(m, keyEsc); !quits(cmd) {
				t.Error("with it closed, esc doesn't leave")
			}
		})
	}
}

// Esc backs out one level a press: the preview, then the filter, then the picker.
func TestPreview_EscLeavesTheFilterAsItWas(t *testing.T) {
	for name, width := range map[string]int{"beside the list": 120, "over the whole screen": 73} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := previewedList(t, width, 30, false)
			m, _ = pressKeys(m, keySlash, keyRune('b'), keyTab)
			m = openPreviewOn(t, m)

			m, cmd := pressKeys(m, keyEsc)
			if previewing(m) || quits(cmd) || m.sessionList.query() != "b" || !slices.Equal(visibleSessionNames(m), []string{"bravo"}) {
				t.Fatalf("the first esc: previewing %v, quits %v, finding %q in %q; want the preview closed alone", previewing(m), quits(cmd), m.sessionList.query(), visibleSessionNames(m))
			}
			if m, cmd = pressKeys(m, keyEsc); m.finding() || quits(cmd) {
				t.Fatalf("the second: finding %v, quits %v; want the filter cleared alone", m.finding(), quits(cmd))
			}
			if _, cmd = pressKeys(m, keyEsc); !quits(cmd) {
				t.Error("the third doesn't leave")
			}
		})
	}
}

// Beside the list it goes before all that Esc is for there, which is then as it was, and
// answers the next.
func TestPreview_EscClosesItBeforeWhatElseEscIsFor(t *testing.T) {
	alone := func(t *testing.T) Model {
		t.Helper()
		return openedBeside(t, groupsStage().alone(t, "queue", "harbour"))
	}
	for name, tt := range map[string]struct {
		stage func(t *testing.T) Model
		// stands is whether what esc is for is there still.
		stands func(m Model) bool
	}{
		"the matches of a filter": {
			func(t *testing.T) Model {
				t.Helper()
				return first(pressKeys(besideStage(t), keySlash, keyRune('i'), keyTab))
			},
			func(m Model) bool { return m.sessionList.query() == "i" },
		},
		"several picked": {
			func(t *testing.T) Model { t.Helper(); return first(pressKeys(besideStage(t), keyRune('m'))) },
			func(m Model) bool { return m.IsSessionSelected("queue") },
		},
		"one group alone": {alone, func(m Model) bool { return m.alone.is("harbour") }},
		"the band of a restart": {
			func(t *testing.T) Model {
				t.Helper()
				m := besideStage(t)
				m.stop = restartedAt(testNow)
				m.rebuildSessionList()
				return m
			},
			Model.tellsOfStop,
		},
		"the start-up warnings": {
			func(t *testing.T) Model {
				t.Helper()
				m := besideStage(t)
				m.bufferedWarnings = []BootstrapWarning{{Lines: []string{"the restore is unfinished"}}}
				return m
			},
			func(m Model) bool { return len(m.bufferedWarnings) == 1 },
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := tt.stage(t)
			if !tt.stands(m) || m.previewForm() != previewBeside {
				t.Fatalf("fixture: it stands %v, the preview in form %d", tt.stands(m), m.previewForm())
			}
			m, cmd := pressKeys(m, keyEsc)
			if previewing(m) || !tt.stands(m) || quits(cmd) {
				t.Fatalf("the first esc: previewing %v, it stands %v, quits %v; want the preview closed alone", previewing(m), tt.stands(m), quits(cmd))
			}
			if m, cmd = pressKeys(m, keyEsc); tt.stands(m) || quits(cmd) {
				t.Errorf("the second: it stands %v, quits %v; want it answered, and the list left up", tt.stands(m), quits(cmd))
			}
		})
	}
}

// A band says Esc is for it only where it is: not while the preview has it.
func TestPreview_ABandNamesEscOnlyOnceItIsClosed(t *testing.T) {
	m := openedBeside(t, groupsStage().alone(t, "queue", "harbour"))
	if got := bandSays(m); got != showingHarbour {
		t.Errorf("with one group alone the band says %q, want %q", got, showingHarbour)
	}
	if m, _ = pressKeys(m, keyEsc); bandSays(m) != showingHarbour+" esc show all" {
		t.Errorf("the preview closed, it says %q", bandSays(m))
	}

	m = besideStage(t)
	m.bufferedWarnings = []BootstrapWarning{{Lines: []string{"the restore is unfinished"}}}
	if got := bandSays(m); got != "⚠ the restore is unfinished" {
		t.Errorf("a start-up warning says %q, want no word of esc", got)
	}
	if m, _ = pressKeys(m, keyEsc); bandSays(m) != "⚠ the restore is unfinished esc dismiss" {
		t.Errorf("the preview closed, it says %q", bandSays(m))
	}
}

func TestPreview_TheFooterSaysWhatEscDoes(t *testing.T) {
	m, _, _ := previewedList(t, 120, 30, false)
	for name, keys := range map[string][]tea.KeyPressMsg{
		"found":   {keySlash, keyRune('b'), keyTab, keySpaceMsg()},
		"picking": {keySpaceMsg(), keyRune('m')},
	} {
		at, _ := pressKeys(m, keys...)
		if got := footerOf(at); !strings.Contains(got, "esc close preview") {
			t.Errorf("%s, the footer reads %q, want esc closing the preview", name, got)
		}
		if at, _ = pressKeys(at, keyEsc); strings.Contains(footerOf(at), "close preview") {
			t.Errorf("%s, the preview closed, the footer reads %q", name, footerOf(at))
		}
	}
}

// The box has the keys while it is typed in, so its line names Esc for it, the preview
// open or not.
func TestPreview_TheFooterSaysEscClearsWhatIsTyped(t *testing.T) {
	m, _, _ := previewedList(t, 120, 30, true)
	for _, typed := range []string{"b", "bz"} { // Something found, and nothing.
		at, _ := pressKeys(m, keySlash)
		for _, r := range typed {
			at, _ = pressKeys(at, keyRune(r))
		}
		if got := footerOf(at); !strings.Contains(got, "esc clear") || strings.Contains(got, "close preview") {
			t.Errorf("typing %q, the footer reads %q, want esc clearing it", typed, got)
		}
	}
}

// What is over the preview, has the keys, or waits to be read, has the first Esc.
func TestPreview_EscIsFirstForWhatOutranksIt(t *testing.T) {
	const why = "disk full"
	for name, tt := range map[string]struct {
		put   func(t *testing.T, m *Model)
		still func(m Model) bool
	}{
		"a failure to be read": {
			func(_ *testing.T, m *Model) { m.failures.add(errors.New(why)) },
			func(m Model) bool { return m.failures.escFirst() },
		},
		"a failure under a flash": {
			func(_ *testing.T, m *Model) { m.failures.add(errors.New(why)); m.setFlash("nothing to kill") },
			func(m Model) bool { return m.failures.escFirst() },
		},
		"a pick that couldn't open": {
			func(_ *testing.T, m *Model) { m.multiSelectMode = true; WithInitialGoneFlagged([]string{"queue"})(m) },
			func(m Model) bool { return m.abortBannerText != "" },
		},
		"an open under way": {
			func(_ *testing.T, m *Model) { WithInitialOpening("queue")(m) },
			func(m Model) bool { return m.opening.name != "" },
		},
		"a filter being typed": {
			func(_ *testing.T, m *Model) { *m, _ = pressKeys(*m, keySlash, keyRune('i')) },
			Model.finding,
		},
		"help": {func(_ *testing.T, m *Model) { *m, _ = pressKeys(*m, keyRune('?')) }, func(m Model) bool { return m.modal == modalHelp }},
		"a prompt": {func(_ *testing.T, m *Model) {
			m.sessionSnoozer = nil // With nothing to tell of its work, k asks.
			*m, _ = pressKeys(*m, press('k'))
			*m = stood(*m)
		}, func(m Model) bool { return m.modal == modalKillConfirm }},
		"a card":     {func(_ *testing.T, m *Model) { *m, _ = pressKeys(*m, keyG) }, func(m Model) bool { return m.modal == modalGroups }},
		"the themes": {openThemes, func(m Model) bool { return m.modal == modalThemes }},
	} {
		t.Run(name, func(t *testing.T) {
			m := besideStage(t)
			m.sessionKiller = &killerStub{}
			tt.put(t, &m)
			if !tt.still(m) {
				t.Fatal("fixture: it isn't there to answer")
			}
			if m.flashText != "" { // Its own Esc, which uncovers the failure.
				if m, _ = pressKeys(m, keyEsc); m.flashText != "" || !tt.still(m) || !m.preview.shown {
					t.Fatalf("esc on the flash left %q, the failure to be read %v, the preview open %v", m.flashText, tt.still(m), m.preview.shown)
				}
			}
			m, cmd := pressKeys(m, keyEsc)
			if tt.still(m) || !m.preview.shown || quits(cmd) {
				t.Fatalf("the first esc: it stands %v, the preview open %v, quits %v; want it answered alone", tt.still(m), m.preview.shown, quits(cmd))
			}
			if m, cmd = pressKeys(m, keyEsc); m.preview.shown || quits(cmd) {
				t.Errorf("the second: the preview open %v, quits %v; want it closed", m.preview.shown, quits(cmd))
			}
		})
	}
}

func openThemes(t *testing.T, m *Model) {
	m.themeState.source = themesIn(t, t.TempDir())
	*m, _ = pressKeys(*m, press('t'))
}

// Any key takes a flash down on its way to its own work, and Esc is no other.
func TestPreview_EscClosesItWithAFlashUp(t *testing.T) {
	m := besideStage(t)
	m.setFlash("nothing to kill")
	if m, cmd := pressKeys(m, keyEsc); m.flashText != "" || previewing(m) || quits(cmd) {
		t.Errorf("esc left the flash %q, previewing %v, quits %v; want both gone", m.flashText, previewing(m), quits(cmd))
	}
}

// Beside a heading there is no session to preview, and Esc closes it still.
func TestPreview_EscClosesItOnAHeading(t *testing.T) {
	m, _, _ := byGroupModel(t)
	m = openedBeside(t, m)
	m.sessionList.moveTo(lineID{lineGroup, "acme"})
	if m, cmd := pressKeys(m, keyEsc); previewing(m) || quits(cmd) {
		t.Errorf("previewing %v, quits %v; want it closed", previewing(m), quits(cmd))
	}
}

func helpOverPreview(t *testing.T, w, h int) Model {
	t.Helper()
	m, _, _ := previewedList(t, w, h, false)
	m, _ = pressKeys(openPreviewOn(t, m), keyRune('?'))
	return m
}

// Help lies over the preview, which stays in view around it: its title, its session's
// screen and its footer.
func TestWholePreview_HelpOverlaysItWithoutBlanking(t *testing.T) {
	m := helpOverPreview(t, 73, 36)
	rows := screen(m)
	text := strings.Join(rows, "\n")
	for _, want := range []string{"╭─ ◉ preview alpha ", "│line 200", "↑↓ session  ⏎ attach  ␣ back", "? Keybindings", "esc close"} {
		if !strings.Contains(text, want) {
			t.Errorf("under help there is no %q:\n%s", want, text)
		}
	}
	entries, _ := m.helpModalEntries()
	panel := screenRows(renderHelpPanel(entries, nil, 0, m.contentHeight(), m.themeState.active, false))
	if len(rows) != 36 || !slices.ContainsFunc(rows, func(row string) bool {
		return strings.Contains(row, "│line") && strings.Contains(row, "Page up / down")
	}) {
		t.Errorf("of %d rows none has the session's screen beside help:\n%s", len(rows), text)
	}
	for _, row := range panel {
		if !strings.Contains(text, row) {
			t.Errorf("help's row %q isn't drawn whole:\n%s", row, text)
		}
	}
	if m, _ = pressKeys(m, keyEsc); m.modal != modalNone || m.previewForm() != previewWhole {
		t.Errorf("esc left modal %v, the preview in form %d; want help closed alone", m.modal, m.previewForm())
	}
	if text = strings.Join(screen(m), "\n"); strings.Contains(text, "Keybindings") {
		t.Errorf("help is drawn still:\n%s", text)
	}
}

func screenRows(drawn string) []string { return strings.Split(stripANSI(drawn), "\n") }

func TestWholePreview_HelpTakesItsKeys(t *testing.T) {
	m := helpOverPreview(t, 73, 36)
	from, on := previewTop(m), m.preview.session
	for _, key := range []tea.KeyPressMsg{keyEnter, keySpaceMsg(), keyDown, keyUp, keyHome, pgUp, keyRune('u'), keyRune('b'), keyRune('z')} {
		if after, cmd := pressKeys(m, key); after.modal != modalHelp || cmd != nil || previewTop(after) != from || after.preview.session != on || after.Selected() != "" {
			t.Errorf("%s did something with help up: modal %v, line %d of %s", key, after.modal, previewTop(after), after.preview.session)
		}
	}
}

// It is live under its help, as it is without.
func TestWholePreview_GoesOnReadingUnderItsHelp(t *testing.T) {
	live(t, 73, stepSessions("alpha"), func(p *livePicker) {
		p.press(keySpaceMsg(), keyRune('?'))
		p.wait(previewSettle)
		p.history.SetHistory("alpha", []byte("built"))
		p.wait(PreviewRefreshEvery + previewSettle)
		p.shows("built")
		if !strings.Contains(drawn(p.Model), "│built") {
			t.Errorf("it isn't drawn beside help:\n%s", drawn(p.Model))
		}
	})
}

func TestWholePreview_HelpFitsWhateverRoomThereIs(t *testing.T) {
	for _, size := range [][2]int{{73, 12}, {99, 60}, {40, 20}, {20, 8}, {6, 5}} {
		rows := screen(helpOverPreview(t, size[0], size[1]))
		if len(rows) != size[1] {
			t.Errorf("at %v it is %d rows", size, len(rows))
		}
		for i, row := range rows {
			if w := ansi.StringWidth(row); w != size[0] {
				t.Errorf("at %v row %d is %d cells: %q", size, i, w, row)
			}
		}
	}
}

func TestWholePreview_ColourlessHelpCarriesNoColour(t *testing.T) {
	m, _, _ := previewedList(t, 73, 36, false)
	m.colourless = true
	m, _ = pressKeys(openPreviewOn(t, m), keyRune('?'))
	view := m.View().Content
	if text := stripANSI(view); !strings.Contains(text, "◉ preview alpha") || !strings.Contains(text, "Keybindings") {
		t.Errorf("help isn't over the preview:\n%s", text)
	}
	if strings.Contains(view, "\x1b[38;") || strings.Contains(view, "\x1b[48;") {
		t.Error("it carries a colour")
	}
}

// A failure said over the preview as help covers it is told once that has closed.
func TestWholePreview_AFailureIsNotTakenForReadUnderItsHelp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := previewedList(t, 73, 36, false)
		p := ticked(t, openPreviewOn(t, m))
		p.press(keyRune('?'))
		p.failures.add(errDisk)
		p.after(3 * time.Second)
		if p.press(keyEsc); p.owed() != 1 || !p.says(errDisk.Error()) || !previewing(p.Model) {
			t.Errorf("with help closed %d are owed, previewing %v:\n%s", p.owed(), previewing(p.Model), drawn(p.Model))
		}
	})
}

// The footer says what Esc does, which with the preview beside the list isn't always to
// close it.
func TestTheFooterSaysWhatEscDoesNext(t *testing.T) {
	picking := func(t *testing.T) Model {
		t.Helper()
		return first(pressKeys(besideStage(t), keyRune('m')))
	}
	for name, tt := range map[string]struct {
		stage func(t *testing.T) Model
		word  string
		// done is whether that, and no more, is done.
		done func(m Model) bool
	}{
		"the preview": {picking, "close preview", func(m Model) bool { return !previewing(m) && m.multiSelectMode }},
		"windows opening": {
			func(t *testing.T) Model {
				t.Helper()
				m := picking(t)
				m.burstPending, m.burstTotal = true, 2
				return m
			},
			"cancel", func(m Model) bool { return previewing(m) && m.burstCancelled },
		},
		"an open waiting": {
			func(t *testing.T) Model {
				t.Helper()
				m := picking(t)
				m.opening = waitingOpen{name: "queue", said: true}
				return m
			},
			"cancel", func(m Model) bool { return previewing(m) && m.opening.name == "" },
		},
		"a refused pick": {
			func(t *testing.T) Model { t.Helper(); m := picking(t); m.abortBannerText = "nothing opened"; return m },
			"dismiss", func(m Model) bool { return previewing(m) && m.abortBannerText == "" && m.multiSelectMode },
		},
		"a failure to be read": {
			func(t *testing.T) Model { t.Helper(); m := picking(t); m.failures.add(errDisk); return m },
			"dismiss", func(m Model) bool { return previewing(m) && !m.failures.escFirst() },
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := tt.stage(t)
			if m.previewForm() != previewBeside {
				t.Fatalf("fixture: the preview is in form %d", m.previewForm())
			}
			if got := ansi.Strip(m.sessionsFooter()); !strings.Contains(got, "esc "+tt.word) {
				t.Errorf("the footer is %q, want esc %s", got, tt.word)
			}
			if m, _ = pressKeys(m, keyEsc); !tt.done(m) {
				t.Errorf("esc didn't %s alone: previewing %v, picking %v", tt.word, previewing(m), m.multiSelectMode)
			}
		})
	}
}
