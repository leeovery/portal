package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// workingSessions is n sessions at work, s00 the newest.
func workingSessions(n int) []Session {
	sessions := make([]Session, n)
	for i := range sessions {
		sessions[i] = doing(fmt.Sprintf("s%02d", i), agents.Working, time.Duration(i+1)*time.Minute)
	}
	return sessions
}

// at is sessions, the one named at mark for age.
func at(sessions []Session, name string, mark agents.Mark, age time.Duration) []Session {
	next := slices.Clone(sessions)
	for i := range next {
		if next[i].Name == name {
			next[i].Doing = doing(name, mark, age).Doing
		}
	}
	return next
}

// without is sessions less the one named.
func without(sessions []Session, name string) []Session {
	return slices.DeleteFunc(slices.Clone(sessions), func(s Session) bool { return s.Name == name })
}

// listed is m with sessions as a new listing found them.
func listed(t *testing.T, m Model, sessions []Session) Model {
	t.Helper()
	return asModel(t, dropCmd(m.Update(SessionsMsg{Sessions: sessions})))
}

// screenRow is the row of the screen that text is on.
func screenRow(t *testing.T, m Model, text string) int {
	t.Helper()
	for i, line := range strings.Split(listText(m), "\n") {
		if strings.Contains(line, text) {
			return i
		}
	}
	return -1
}

func requireCursorRow(t *testing.T, m Model, want string) {
	t.Helper()
	for line := range strings.SplitSeq(listText(m), "\n") {
		if strings.HasPrefix(line, selectorBar) {
			if !strings.Contains(line, want) {
				t.Errorf("the cursor's bar is on %q, want it on %s", line, want)
			}
			return
		}
	}
	t.Errorf("no row has the cursor's bar, want it on %s:\n%s", want, listText(m))
}

// The list is alive: the session under the cursor stays under it, and drawn on
// screen, wherever a change of state puts its row.
func TestTheCursorStaysOnItsSession(t *testing.T) {
	const h = 16
	for _, order := range []prefs.SessionListMode{prefs.ModeAll, prefs.ModeByState, prefs.ModeByGroup, prefs.ModeMostRecent} {
		sessions := workingSessions(40)
		for i := range sessions {
			sessions[i].Project = []string{acmeAPI, lumenApp, notes}[i%3]
		}
		for _, chosen := range []string{"s00", "s17", "s39"} {
			for name, next := range map[string][]Session{
				"itself asking":        at(sessions, chosen, agents.Asking, 0),
				"itself idle for days": at(sessions, chosen, agents.Idle, 90*time.Hour),
				"another asking":       at(sessions, "s25", agents.Asking, 0),
				"one gone":             without(sessions, "s05"),
				"one more":             append(slices.Clone(sessions), doing("new", agents.Asking, 0)),
			} {
				t.Run(fmt.Sprintf("%s/%s/%s", order, chosen, name), func(t *testing.T) {
					m := listModel(t, order, 120, h, sessions, orderedCatalog())
					m.moveSessionCursor(chosen)
					m = listed(t, m, next)
					if got := selectedSessionName(t, m); got != chosen {
						t.Fatalf("the cursor went to %s, want it kept on %s", got, chosen)
					}
					requireCursorRow(t, m, chosen)
				})
			}
		}
	}
}

// A session that goes takes the cursor to the one after it, and the last to the
// one before.
func TestTheCursorOfASessionThatGoes(t *testing.T) {
	sessions := workingSessions(5)
	for gone, want := range map[string]string{"s00": "s01", "s02": "s03", "s04": "s03"} {
		m := listModel(t, prefs.ModeByState, 120, 30, sessions, project.Catalog{})
		m.moveSessionCursor(gone)
		m = listed(t, m, without(sessions, gone))
		if got := selectedSessionName(t, m); got != want {
			t.Errorf("with %s gone the cursor is on %s, want %s", gone, got, want)
		}
	}
	m := listed(t, listModel(t, prefs.ModeByState, 120, 30, sessions, project.Catalog{}), nil)
	if _, ok := m.selectedSessionItem(); ok {
		t.Error("an empty list has a session under its cursor")
	}
	if m = listed(t, m, sessions); selectedSessionName(t, m) != "s00" {
		t.Errorf("a list that fills again has its cursor on %s, want the first", selectedSessionName(t, m))
	}
}

// What changes out of view leaves the rows in view where they were on screen.
func TestTheViewHoldsStillAsTheListMoves(t *testing.T) {
	sessions := workingSessions(40)
	m := listModel(t, prefs.ModeByState, 120, 16, sessions, project.Catalog{})
	m.moveSessionCursor("s30")
	m, _ = pressKeys(m, keyUp, keyUp, keyUp)
	was := screenRow(t, m, "s27")

	for name, next := range map[string][]Session{
		"two more above":   append(slices.Clone(sessions), doing("new", agents.Working, 0), doing("newer", agents.Asking, 0)),
		"one above gone":   without(sessions, "s03"),
		"one above asks":   at(sessions, "s03", agents.Asking, 0),
		"one in view asks": at(sessions, "s26", agents.Asking, 0),
		"one below gone":   without(sessions, "s38"),
	} {
		if got := screenRow(t, listed(t, m, next), "s27"); got != was {
			t.Errorf("%s: the cursor's session went from row %d of the list to %d", name, was, got)
		}
	}
}

// At its top the list stays there, so one that starts asking is seen to.
func TestAListAtItsTopShowsWhatComesToIt(t *testing.T) {
	sessions := workingSessions(40)
	m := listModel(t, prefs.ModeByState, 120, 16, sessions, project.Catalog{})
	m = listed(t, m, at(sessions, "s33", agents.Asking, 0))
	if got := screenRow(t, m, "s33"); got != 1 {
		t.Errorf("one that starts asking is on row %d of the list, want 1, under its heading:\n%s", got, listText(m))
	}
	requireCursorRow(t, m, "s00")
}

func TestALongListSaysWhatIsBelow(t *testing.T) {
	sessions := append(workingSessions(12), asleepFor("z0", time.Hour), asleepFor("z1", 2*time.Hour))

	t.Run("beside the last heading in view", func(t *testing.T) {
		m := listModel(t, prefs.ModeByState, 100, 16, sessions, project.Catalog{})
		lines := strings.Split(listText(m), "\n")
		shown := strings.Count(listText(m), "s0") + strings.Count(listText(m), "s1")
		if want := fmt.Sprintf("▼ %d more", len(sessions)-shown); !strings.HasPrefix(lines[0], "  ▼ WORKING  12") || !strings.HasSuffix(lines[0], want) {
			t.Errorf("the heading is %q, want it to say %q of those out of view", lines[0], want)
		}
	})
	t.Run("on a line of its own with no heading in view", func(t *testing.T) {
		m := listModel(t, prefs.ModeMostRecent, 100, 16, sessions, project.Catalog{})
		lines := strings.Split(listText(m), "\n")
		if len(lines) != m.sessionList.Height() {
			t.Fatalf("%d rows drawn of %d", len(lines), m.sessionList.Height())
		}
		if want := fmt.Sprintf("▼ %d more", len(sessions)-(len(lines)-1)); strings.TrimSpace(lines[len(lines)-1]) != want {
			t.Errorf("the last line is %q, want %q", lines[len(lines)-1], want)
		}
	})
	t.Run("on the one heading by group", func(t *testing.T) {
		m := listModel(t, prefs.ModeByGroup, 100, 12, sessions, project.Catalog{})
		if below := m.sessionList.view(m.sessionList.lines()).below; below != len(sessions)-(m.sessionList.Height()-1) {
			t.Errorf("%d are said to be below, want every session not drawn", below)
		}
	})
	t.Run("a heading's folded sessions with it", func(t *testing.T) {
		m := listModel(t, prefs.ModeByState, 100, 16, sessions, project.Catalog{})
		asleep := section{state: stateAsleep}.line()
		m.setFolded(asleep, true)
		lines := m.sessionList.lines()
		v := m.sessionList.view(lines)
		if at := slices.IndexFunc(lines, func(l listLine) bool { return l.id == asleep }); at < v.to {
			t.Fatalf("setup: the folded heading is in view, on line %d of %d", at, v.to)
		}
		if want := len(sessions) - sessionsIn(lines[:v.to]); v.below != want || want < 3 {
			t.Errorf("%d are said to be below, want %d, those folded away among them", v.below, want)
		}
	})
	t.Run("nothing at the end of the list", func(t *testing.T) {
		m := listModel(t, prefs.ModeByState, 100, 16, sessions, project.Catalog{})
		m, _ = pressKeys(m, keyUp, keyUp)
		if got := listText(m); selectedSessionName(t, m) != "z1" || strings.Contains(got, " more") {
			t.Errorf("at the last session the list reads\n%s\nwant nothing below it", got)
		}
	})
}

// Every session can be reached, and is on screen when it is, at any height.
func TestEverySessionScrollsIntoView(t *testing.T) {
	sessions := append(orderedSessions(), workingSessions(20)...)
	for _, order := range []prefs.SessionListMode{prefs.ModeAll, prefs.ModeByState, prefs.ModeByGroup, prefs.ModeMostRecent} {
		for _, h := range []int{9, 10, 12, 17, 24, 40} {
			m := listModel(t, order, 100, h, sessions, orderedCatalog("Lumen"))
			for _, arrow := range []tea.KeyPressMsg{keyDown, keyUp} {
				for range len(m.sessionList.Items()) + 1 {
					m, _ = pressKeys(m, arrow)
					if si, ok := m.selectedSessionItem(); ok {
						requireCursorRow(t, m, si.Session.Name)
					} else if !strings.Contains(listText(m), selectorBar) {
						t.Fatalf("%s at %d rows: the cursor is off screen:\n%s", order, h, listText(m))
					}
				}
			}
		}
	}
}

// Scrolled back to, the first session of a state has its heading over it.
func TestTheFirstOfAStateScrollsInWithItsHeading(t *testing.T) {
	sessions := workingSessions(20)
	for _, s := range sessions[5:] {
		sessions = at(sessions, s.Name, agents.Idle, testNow.Sub(s.Doing.Since))
	}
	m := listModel(t, prefs.ModeByState, 100, 12, sessions, project.Catalog{})
	m.moveSessionCursor("s19")
	for selectedSessionName(t, m) != "s05" {
		m, _ = pressKeys(m, keyUp)
	}
	if !strings.Contains(listText(m), "  ▼ IDLE  15") {
		t.Errorf("on the first idle one the list reads\n%s\nwant the heading over it", listText(m))
	}
}

func TestCtrlArrowsMoveAScreenful(t *testing.T) {
	m := listModel(t, prefs.ModeMostRecent, 100, 20, workingSessions(40), project.Catalog{})
	first := listText(m)
	m, _ = pressKeys(m, arrowPageDown)
	at := m.sessionList.Index()
	if at < m.sessionList.Height()/2 || at > m.sessionList.Height() {
		t.Errorf("ctrl+↓ moved the cursor %d down a list of %d rows", at, m.sessionList.Height())
	}
	requireCursorRow(t, m, selectedSessionName(t, m))
	for range 5 {
		m, _ = pressKeys(m, arrowPageDown)
	}
	if got := selectedSessionName(t, m); got != "s39" {
		t.Errorf("ctrl+↓ ends on %s, want the last session, going no further", got)
	}
	for range 6 {
		m, _ = pressKeys(m, arrowPageUp)
	}
	if got := selectedSessionName(t, m); got != "s00" || listText(m) != first {
		t.Errorf("ctrl+↑ ends on %s, want the first session, the list as it opened", got)
	}
}

// A filter looks through every session, folded away or of a hidden group, and
// shows them in one list, each saying its state and its group.
func TestAFilterFindsWhatIsFoldedOrHidden(t *testing.T) {
	m := listModel(t, prefs.ModeByGroup, 120, 30, orderedSessions(), orderedCatalog("Lumen"))
	m = folding(t, m, groupLine("acme"))
	m.SetSessionListFilter("a")
	found := strings.Fields(itemsOf(m.sessionList.VisibleItems()))
	slices.Sort(found)
	if want := strings.Fields("banner chart dock draft hero ledger mast schema scratch"); !slices.Equal(found, want) {
		t.Errorf("the filter finds %q, want %q", found, want)
	}
	if row := rowWith(t, m, "chart"); !strings.Contains(row, "Lumen/app") || !strings.Contains(row, "working") {
		t.Errorf("a match reads %q, want its group and its state on its own row", row)
	}
	m.moveSessionCursor("schema")
	m, _ = pressKeys(m, keyEsc)
	requireCursorRow(t, m, "ACME")
}

// With no session the middle of the list says so, under its bars, and names no key: that is
// for the bottom line.
func TestAnEmptyListSaysSoInItsMiddle(t *testing.T) {
	for current, message := range map[string]string{"": "No sessions yet", "here": "No other sessions"} {
		for _, width := range []int{40, 80, 121} {
			m := listModel(t, prefs.ModeByGroup, width, 24, nil, project.Catalog{})
			if m.currentSession = current; current != "" {
				m.applySessions([]Session{{Name: current}})
			}
			rows := m.sessionListBody()
			var said []string
			for i, row := range rows {
				text := strings.TrimSpace(ansi.Strip(row))
				if text == "" {
					continue
				}
				said = append(said, text)
				plain := []rune(ansi.Strip(row))
				before := len(plain) - len([]rune(strings.TrimLeft(string(plain), " ")))
				after := len(plain) - len([]rune(strings.TrimRight(string(plain), " ")))
				if off := before - after; off < -1 || off > 1 {
					t.Errorf("%d cells: %q has %d cells before it and %d after", width, text, before, after)
				}
				if middle := len(rows) / 2; i < middle-2 || i > middle+2 {
					t.Errorf("%d cells: %q is on row %d of %d", width, text, i, len(rows))
				}
			}
			if want := []string{"▌ ▌ ▌", message}; !slices.Equal(said, want) {
				t.Errorf("%d cells: the list says %q, want %q", width, said, want)
			}
			th := m.themeState.active
			body := strings.Join(rows, "\n")
			if got := inkedAs(t, body, th.TextPrimary); got != message {
				t.Errorf("%q is in the brightest text, want the message", got)
			}
			if got := inkedAs(t, body, th.TextFaint); got != "▌ ▌ ▌" {
				t.Errorf("%q is in the faintest, want the bars", got)
			}
		}
	}
}

// A box left open draws nothing on its own: its cursor doesn't blink.
// What is typed and a highlighted row never show at once.
func TestNothingIsHighlightedWhileTheBoxIsOpen(t *testing.T) {
	m := listModel(t, prefs.ModeAll, 100, 20, workingSessions(4), project.Catalog{})
	m, _ = pressKeys(m, keySlash, press('s'))
	m.sessionList.Select(1)
	if on := m.sessionList.SelectedItem(); on != nil {
		t.Errorf("with the box open %q is highlighted", idOf(on).key)
	}
}

func TestAFilterLeftOpenCostsNothing(t *testing.T) {
	m := listModel(t, prefs.ModeByState, 120, 30, orderedSessions(), orderedCatalog())
	for _, key := range []tea.KeyPressMsg{keySlash, press('l'), press('e')} {
		var cmd tea.Cmd
		if m, cmd = pressKeys(m, key); cmd != nil {
			t.Errorf("%s in the filter left a command running", key)
		}
	}
}
