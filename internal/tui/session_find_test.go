package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

var keyBackspace = tea.KeyPressMsg{Code: tea.KeyBackspace}

// finding finds text in m's list, the box left open.
func finding(m Model, text string) Model {
	m, _ = pressKeys(m, keySlash)
	for _, r := range text {
		m, _ = pressKeys(m, press(r))
	}
	return m
}

func matchesOf(m Model) string { return itemsOf(m.sessionList.VisibleItems()) }

// Every text a session shows itself by finds it, held whole and whatever its
// case, and nothing else does.
func TestFinding_ByWhatASessionShowsItselfBy(t *testing.T) {
	sessions := []Session{
		{Name: "api-x7Kd9a", Label: "Ledger sync", Project: acmeAPI, Dir: "/home/user/work/tree"},
		{Name: "blog-c3d4", Project: notes, Dir: "/srv/blog"},
		{Name: "chart-e5f6", Project: lumenApp, Dir: "/srv/chart"},
	}
	catalog := orderedCatalog("Lumen")
	catalog.Projects = append(catalog.Projects, project.Project{Path: "/srv", Name: "srv"})
	m := listModel(t, prefs.ModeByState, 120, 30, sessions, catalog)
	m.home = "/home/user"
	m.rebuildSessionList()
	for text, want := range map[string]string{
		"ledger": "api-x7Kd9a", "R SYN": "api-x7Kd9a", // its label
		"x7kd":   "api-x7Kd9a",                          // its name
		"~/work": "api-x7Kd9a", "/srv/ch": "chart-e5f6", // its folder
		"notes": "blog-c3d4",                                                    // its project
		"acme":  "api-x7Kd9a", "lumen": "chart-e5f6", "Lumen/app": "chart-e5f6", // its group, a hidden one's too
		" blog ":   "blog-c3d4", // the spaces about it are no part of it
		"lgr":      "",          // its letters, scattered
		"lumenapp": "",
	} {
		if got := matchesOf(finding(m, text)); got != want {
			t.Errorf("%q finds %q, want %q", text, got, want)
		}
	}
	if got := matchesOf(finding(m, "  ")); len(strings.Fields(got)) != 2 {
		t.Errorf("spaces alone find %q, want the list as it was", got)
	}
}

// Matches are one list in state order whatever order the list is in, hidden
// groups' and asleep ones in their places, each saying where it lives.
func TestFinding_ShowsOneListInStateOrder(t *testing.T) {
	for _, order := range []prefs.SessionListMode{prefs.ModeByState, prefs.ModeByGroup, prefs.ModeMostRecent} {
		m := finding(listModel(t, order, 120, 40, orderedSessions(), orderedCatalog("Lumen")), "/")
		if got, want := matchesOf(m), "banner schema chart ledger hero mast dock"; got != want {
			t.Errorf("%s: the matches are %q, want %q", order, got, want)
		}
		for name, says := range map[string]string{"chart": "Lumen/app", "mast": "Lumen/app"} {
			if row := rowWith(t, m, name); !strings.Contains(row, says) {
				t.Errorf("%s: a hidden group's match reads %q, want it to say %s", order, row, says)
			}
		}
		if row := rowWith(t, m, "mast"); !strings.Contains(row, "z mast") || !strings.Contains(row, "asleep") {
			t.Errorf("%s: a match asleep reads %q, want it to say so", order, row)
		}
	}
}

func TestFinding_TheHeaderCountsTheMatches(t *testing.T) {
	m := listModel(t, prefs.ModeByState, 120, 40, orderedSessions(), orderedCatalog("Lumen"))
	usual := "8 running · 2 asleep"
	if got := headerText(finding(m, "")); !strings.Contains(got, usual) || !strings.Contains(got, "/ "+findCursor) {
		t.Errorf("with nothing typed the header is %q, want the box, and %q still", got, usual)
	}
	for text, want := range map[string]string{"lumen": "2 of 10", "zzz": "0 of 10"} {
		if got := headerText(finding(m, text)); !strings.Contains(got, "/ "+text+findCursor) || !strings.HasSuffix(strings.TrimRight(got, " "), want) || strings.Contains(got, "running") {
			t.Errorf("the header is %q, want / %s and %s at its right", got, text, want)
		}
	}
	for _, width := range []int{50, 73} {
		m := finding(resizedTo(t, m, width, 40), "lumen")
		if got := headerText(m); !strings.Contains(got, "2 of 10") {
			t.Errorf("at %d cells the header is %q, want how many match", width, got)
		}
	}
}

func TestTheHeader_WithEverySessionAsleepSaysOnlyThat(t *testing.T) {
	m := listModel(t, prefs.ModeByState, 120, 40, []Session{asleepFor("mast", time.Hour), asleepFor("dock", time.Hour)}, orderedCatalog())
	if got := headerText(m); !strings.Contains(got, "2 asleep") || strings.Contains(got, "running") {
		t.Errorf("the header is %q, want 2 asleep and no word of none running", got)
	}
}

func TestFinding_TheKeys(t *testing.T) {
	list1 := func(t *testing.T) Model {
		t.Helper()
		m := listModel(t, prefs.ModeByState, 120, 40, orderedSessions(), orderedCatalog())
		m.moveSessionCursor("hero")
		return m
	}

	t.Run("the arrows move over the matches, the letters still typing", func(t *testing.T) {
		m, _ := pressKeys(finding(list1(t), "a"), keyDown, keyDown, keyUp)
		if got := selectedSessionName(t, m); got != "draft" || !m.sessionList.SettingFilter() {
			t.Fatalf("the cursor is on %s, the box open %v; want draft, the second match, and it open", got, m.sessionList.SettingFilter())
		}
		requireCursorRow(t, m, "draft")
		m, _ = pressKeys(m, press('s'), press('t'))
		if got := matchesOf(m); m.sessionList.FilterValue() != "ast" || got != "mast" {
			t.Errorf("then s and t find %q by %q, want mast by ast", got, m.sessionList.FilterValue())
		}
	})

	t.Run("Enter opens the match under the cursor, the box open", func(t *testing.T) {
		m, cmd := pressKeys(finding(list1(t), "led"), keyEnter)
		if m.selected != "ledger" || !quits(cmd) {
			t.Errorf("it opened %q, want ledger", m.selected)
		}
	})

	t.Run("Enter with nothing found does nothing", func(t *testing.T) {
		m, cmd := pressKeys(finding(list1(t), "zzz"), keyEnter)
		if m.selected != "" || quits(cmd) || !m.sessionList.SettingFilter() {
			t.Errorf("it opened %q, want the box open still", m.selected)
		}
	})

	t.Run("one Esc clears it, back on the row it opened from", func(t *testing.T) {
		m, cmd := pressKeys(finding(list1(t), "led"), keyEsc)
		if m.sessionList.FilterState() != list.Unfiltered || quits(cmd) || strings.Contains(headerText(m), "/ ") {
			t.Fatalf("the header is %q, want the orders back and the list open", headerText(m))
		}
		requireCursorRow(t, m, "hero")
	})

	t.Run("on the match the arrows chose, where they chose one", func(t *testing.T) {
		m, _ := pressKeys(finding(list1(t), "a"), keyDown, keyEsc)
		requireCursorRow(t, m, "draft")
	})

	t.Run("⌫ widens it, and to nothing typed goes back to the row it opened from", func(t *testing.T) {
		m, _ := pressKeys(finding(list1(t), "led"), keyBackspace, keyBackspace, keyBackspace)
		if len(m.sessionList.VisibleItems()) != 10 {
			t.Errorf("the list shows %q, want all of it", matchesOf(m))
		}
		requireCursorRow(t, m, "hero")
	})

	t.Run("? shows the keys, and goes back to the box", func(t *testing.T) {
		m, _ := pressKeys(finding(list1(t), "led"), press('?'))
		if m.modal != modalHelp {
			t.Fatal("no help, though the footer offers it")
		}
		m, _ = pressKeys(m, keyEsc, press('g'))
		if got := m.sessionList.FilterValue(); got != "ledg" {
			t.Errorf("then g makes the text %q, want ledg", got)
		}
	})

	t.Run("Tab hands the keys to the list", func(t *testing.T) {
		m, _ := pressKeys(finding(list1(t), "a"), keyTab)
		if m.sessionList.FilterState() != list.FilterApplied || strings.Contains(headerText(m), findCursor) {
			t.Errorf("the header is %q, want the text kept with no cursor on it", headerText(m))
		}
	})

	for name, m := range map[string]Model{
		"typed, then Tab": func() Model { m, _ := pressKeys(finding(list1(t), "  "), keyTab); return m }(),
		"opened on":       func() Model { m := list1(t); m.sessionList.filterTo("  ", list.FilterApplied); return m }(),
	} {
		t.Run("spaces alone, "+name+", are nothing to find", func(t *testing.T) {
			next, _ := m.Update(SessionsMsg{Sessions: orderedSessions()})
			got := next.(Model)
			if got.sessionList.FilterState() != list.Unfiltered || got.sessionList.FilterValue() != "" || strings.Contains(headerText(got), "/ ") {
				t.Errorf("after the list changed it is %v by %q, the header %q, want the list its own and nothing found by", got.sessionList.FilterState(), got.sessionList.FilterValue(), headerText(got))
			}
			if len(got.sessionList.VisibleItems()) != 10 {
				t.Errorf("the list shows %q, want all of it", matchesOf(got))
			}
		})
	}

	t.Run("in a pick, Enter hands them back for the matches to be marked", func(t *testing.T) {
		m, _ := pressKeys(list1(t), press('m'))
		m, _ = pressKeys(finding(m, "led"), keyEnter)
		if m.selected != "" || m.sessionList.FilterState() != list.FilterApplied {
			t.Fatalf("it opened %q, want the keys back in the list", m.selected)
		}
		if m, _ = pressKeys(m, press('m')); len(m.selectedSessions) == 0 {
			t.Error("m marked nothing")
		}
	})
}

// A match that changes state while the box is open moves, and the cursor with
// it, though it is no longer the first.
func TestFinding_TheCursorStaysOnAMatchThatMoves(t *testing.T) {
	sessions := []Session{doing("app-one", agents.Asking, time.Minute), doing("app-two", agents.Working, time.Minute), doing("web", agents.Idle, 0)}
	running(t, prefs.ModeByState, sessions, nil, func(t *testing.T, p *runningPicker) {
		p.press(keySlash, press('a'), press('p'))
		if got := p.cursorOn(); got != "app-one" {
			t.Fatalf("the cursor is on %q, want app-one, the first match", got)
		}
		p.relisted([]Session{doing("app-one", agents.Idle, 0), sessions[1], sessions[2]})
		if got := visibleSessionNames(p.Model); !slices.Equal(got, []string{"app-two", "app-one"}) {
			t.Fatalf("the matches are %q, want app-one moved under app-two", got)
		}
		requireCursorRow(t, p.Model, "app-one")
		p.press(keyEnter)
		if p.selected != "app-one" {
			t.Errorf("Enter opened %q, want app-one", p.selected)
		}
	})
}

// The wheel moves over the matches as the arrows do, and the box keeps the
// keys.
func TestFinding_TheWheelMovesOverTheMatches(t *testing.T) {
	m := finding(listModel(t, prefs.ModeByState, 120, 40, orderedSessions(), orderedCatalog()), "a")
	clock := time.Now()
	m.wheel.now = func() time.Time { return clock }
	for range 3 {
		m = asModel(t, dropCmd(m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 10, Y: 6})))
		clock = clock.Add(time.Second)
	}
	if got := selectedSessionName(t, m); got == "banner" || !m.sessionList.SettingFilter() {
		t.Errorf("the cursor is on %s, the box open %v; want it moved on, and the box open", got, m.sessionList.SettingFilter())
	}
}
