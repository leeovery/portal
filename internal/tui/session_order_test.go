package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// The projects and groups of these tests: acme and lumen, with a project in no
// group and folders no project is of.
const (
	acmeAPI  = "/code/acme-api"
	acmeSite = "/code/acme-site"
	lumenApp = "/code/lumen-app"
	notes    = "/code/notes"
)

func orderedCatalog(hidden ...string) project.Catalog {
	c := project.Catalog{
		Projects: []project.Project{
			{Path: acmeAPI, Name: "api", Group: "acme"}, {Path: acmeSite, Name: "site", Group: "acme"},
			{Path: lumenApp, Name: "app", Group: "Lumen"}, {Path: notes, Name: "notes"},
		},
		Groups: []project.Group{{Name: "acme"}, {Name: "Lumen"}},
	}
	for i := range c.Groups {
		for _, name := range hidden {
			c.Groups[i].Hidden = c.Groups[i].Hidden || c.Groups[i].Name == name
		}
	}
	return c
}

func in(dir string, s Session) Session {
	s.Project = dir
	return s
}

// orderedSessions is a session or two of every state, given in no order.
func orderedSessions() []Session {
	return []Session{
		in(acmeAPI, asleepFor("dock", 50*time.Hour)),
		in(lumenApp, doing("chart", agents.Working, 2*time.Minute)),
		in(notes, doing("draft", agents.Asking, 40*time.Minute)),
		in(acmeAPI, doing("ledger", agents.Working, 9*time.Minute)),
		in(acmeSite, doing("banner", agents.Asking, 3*time.Minute)),
		in(lumenApp, asleepFor("mast", 3*time.Hour)),
		{Name: "wedge", NotAnswering: true},
		in(acmeSite, doing("hero", agents.Idle, 5*time.Hour)),
		in(notes, doing("scratch", agents.Shell, 26*time.Hour)),
		in(acmeAPI, doing("schema", agents.Finished, 0)),
	}
}

// itemsOf names each of items: a session by its name, a group's heading and its
// asleep line by the group.
func itemsOf(items []list.Item) string {
	var names []string
	for _, item := range items {
		switch item := item.(type) {
		case SessionItem:
			names = append(names, item.Session.Name)
		case GroupItem:
			names = append(names, "["+item.Group+"]")
		case AsleepItem:
			names = append(names, fmt.Sprintf("z%d", item.Count))
		}
	}
	return strings.Join(names, " ")
}

func TestOrders(t *testing.T) {
	for name, tt := range map[string]struct {
		order  prefs.SessionListMode
		hidden []string
		want   string
	}{
		"by state, the newest first in each": {
			prefs.ModeByState, nil, "banner draft schema chart ledger hero scratch mast dock wedge",
		},
		"by state without a hidden group": {
			prefs.ModeByState, []string{"Lumen"}, "banner draft schema ledger hero scratch dock wedge",
		},
		"by group, the groups by name and those in none last": {
			prefs.ModeByGroup, nil, "[acme] banner schema ledger hero z1 [Lumen] chart z1 [] draft scratch wedge",
		},
		"by group without a hidden one": {
			prefs.ModeByGroup, []string{"acme"}, "[Lumen] chart z1 [] draft scratch wedge",
		},
		"most recent, whatever the state, one that can't be told last": {
			prefs.ModeMostRecent, nil, "schema chart banner ledger draft mast hero scratch dock wedge",
		},
		"most recent without a hidden group": {
			prefs.ModeMostRecent, []string{"acme", "Lumen"}, "draft scratch wedge",
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := listModel(t, tt.order, 120, 40, orderedSessions(), orderedCatalog(tt.hidden...))
			if got := itemsOf(m.sessionList.Items()); got != tt.want {
				t.Errorf("the list holds %q, want %q", got, tt.want)
			}
		})
	}
}

func TestByState_AHeadingForEachStateThereIs(t *testing.T) {
	m := listModel(t, prefs.ModeByState, 73, 40, orderedSessions(), orderedCatalog())
	var headings []string
	for line := range strings.SplitSeq(listText(m), "\n") {
		if text := strings.TrimSpace(line); text == strings.ToUpper(text) && text != "" {
			headings = append(headings, text)
		}
	}
	want := "ASKING  2|FINISHED  1|WORKING  2|IDLE  1|SHELL  1|ASLEEP  2|NOT ANSWERING  1"
	if got := strings.Join(headings, "|"); got != want {
		t.Errorf("headings %q, want %q", got, want)
	}

	m = listModel(t, prefs.ModeByState, 73, 40, []Session{doing("only", agents.Idle, time.Hour)}, project.Catalog{})
	if got := listText(m); strings.Contains(got, "ASKING") || !strings.HasPrefix(got, "  IDLE  1\n") {
		t.Errorf("want the one state there is, and no other's heading:\n%s", got)
	}
}

// A program nobody hears is between an idle agent and a shell, however new, under
// a heading of its own, and among its group's counts.
func TestAProgramRunningIsAStateOfItsOwn(t *testing.T) {
	sessions := []Session{
		in(notes, doing("scratch", agents.Shell, 0)), in(notes, unheard("site", "npm", time.Hour)),
		in(notes, unheard("draft", "vim", time.Minute)), in(notes, doing("hero", agents.Idle, 2*time.Hour)),
	}
	m := listModel(t, prefs.ModeByState, 73, 40, sessions, orderedCatalog())
	if got, want := headingsOf(m), "IDLE: hero RUNNING: draft site SHELL: scratch"; got != want {
		t.Errorf("the list is %q, want %q", got, want)
	}
	if row := rowWith(t, m, "site"); !strings.HasPrefix(row, "  › site") {
		t.Errorf("the row is %q, want it marked ›", row)
	}
	m = listModel(t, prefs.ModeByGroup, 73, 40, sessions, orderedCatalog())
	if row := rowWith(t, m, "no group"); !strings.HasSuffix(row, "· 1  › 2  $ 1") {
		t.Errorf("the group's heading is %q, want its counts", row)
	}
}

func TestByGroup_AHeadingSaysWhatItsSessionsDo(t *testing.T) {
	m := listModel(t, prefs.ModeByGroup, 73, 40, orderedSessions(), orderedCatalog())
	lines := strings.Split(listText(m), "\n")
	if want := "  ▾ acme"; !strings.HasPrefix(lines[0], want) {
		t.Errorf("the first heading is %q, want %q", lines[0], want)
	}
	if want := "? 1  ✓ 1  … 1  · 1  z 1"; !strings.HasSuffix(lines[0], want) {
		t.Errorf("the first heading is %q, want its counts, %q", lines[0], want)
	}
	if !strings.Contains(listText(m), "  ▾ no group") {
		t.Errorf("want those in no group under a heading of their own:\n%s", listText(m))
	}
}

// A project is said by its group's heading, so its row says the project alone.
func TestARowSaysWhereItsSessionLives(t *testing.T) {
	for order, want := range map[prefs.SessionListMode]string{
		prefs.ModeByState: "Lumen/app", prefs.ModeByGroup: "app", prefs.ModeMostRecent: "Lumen/app",
	} {
		m := listModel(t, order, 73, 40, orderedSessions(), orderedCatalog())
		row := rowWith(t, m, "chart")
		if got := strings.Fields(row); got[2] != want {
			t.Errorf("%s: the row is %q, want its session in %q", order, row, want)
		}
		if row := rowWith(t, m, "draft"); strings.Fields(row)[2] != "notes" {
			t.Errorf("%s: the row of one in no group is %q, want its project alone", order, row)
		}
	}
}

// rowWith is the line of m's list that has text on it, but for the bar of the
// cursor.
func rowWith(t *testing.T, m Model, text string) string {
	t.Helper()
	for line := range strings.SplitSeq(listText(m), "\n") {
		if strings.Contains(line, text) {
			return strings.Replace(line, selectorBar, " ", 1)
		}
	}
	t.Fatalf("no row has %q:\n%s", text, listText(m))
	return ""
}

func TestTheSessionPortalWasRunInIsLeftOut(t *testing.T) {
	m := listModel(t, prefs.ModeByState, 120, 40, nil, orderedCatalog())
	m.currentSession = "banner"
	m.applySessions(orderedSessions())
	if got := itemsOf(m.sessionList.Items()); strings.Contains(got, "banner") {
		t.Errorf("the list holds %q, want it without the session portal was run in", got)
	}
	if got := headerText(m); !strings.Contains(got, "7 running · 2 asleep") {
		t.Errorf("the header is %q, want it to count the sessions listed", got)
	}
}

// A mark with no state of its own would show as asking, the first of them.
func TestEveryMarkShowsAsAStateOfItsOwn(t *testing.T) {
	seen := map[sessionState]agents.Mark{}
	for mark := agents.Mark(0); !strings.HasPrefix(mark.String(), "Mark("); mark++ {
		state, ok := markStates[mark]
		if other, taken := seen[state]; !ok || taken {
			t.Errorf("%s shows as %s, given %v, as %s does", mark, state.look().word, ok, other)
		}
		seen[state] = mark
	}
	if len(seen) != len(markStates) {
		t.Errorf("%d marks seen, want the %d there are states for", len(seen), len(markStates))
	}
}

func TestTheOrderKeysStepThroughTheThree(t *testing.T) {
	forward := []prefs.SessionListMode{prefs.ModeByGroup, prefs.ModeMostRecent, prefs.ModeByState}
	back := []prefs.SessionListMode{prefs.ModeMostRecent, prefs.ModeByGroup, prefs.ModeByState}
	for name, tt := range map[string]struct {
		key   tea.KeyPressMsg
		steps []prefs.SessionListMode
	}{"s": {keyS, forward}, "tab": {keyTab, forward}, "shift+tab": {keyShiftTab, back}} {
		t.Run(name, func(t *testing.T) { requireSteps(t, tt.key, tt.steps) })
	}
}

func requireSteps(t *testing.T, key tea.KeyPressMsg, steps []prefs.SessionListMode) {
	t.Helper()
	saver := &fakeModePersister{}
	m := listModel(t, prefs.ModeByState, 120, 40, orderedSessions(), orderedCatalog())
	m.modePersister = saver
	m.moveSessionCursor("hero")
	for i, want := range steps {
		if i == 1 {
			saver.saveErr = fmt.Errorf("disk full")
		}
		m, _ = pressKeys(m, key)
		if m.sessionListMode != want || saver.last != want || saver.calls != i+1 {
			t.Errorf("press %d: the order is %q and %q kept over %d writes, want %q", i+1, m.sessionListMode, saver.last, saver.calls, want)
		}
		if got := selectedSessionName(t, m); got != "hero" {
			t.Errorf("press %d: the cursor is on %q, want it kept on hero", i+1, got)
		}
	}
	m.modePersister = nil
	if m, _ = pressKeys(m, key); m.sessionListMode != steps[0] {
		t.Error("with nowhere to keep the order, the key still steps it")
	}
}

// Behind a filter no order shows, so the key would change what nobody sees.
func TestTheOrderKeysDoNothingBehindAFilter(t *testing.T) {
	m := listModel(t, prefs.ModeByState, 100, 40, orderedSessions(), orderedCatalog())
	kept := &fakeModePersister{}
	m.modePersister = kept
	m, _ = pressKeys(m, keySlash, press('d'), keyTab)
	if m.sessionList.FilterState() != list.FilterApplied {
		t.Fatal("no filter is applied, so this proves nothing")
	}
	for _, key := range []tea.KeyPressMsg{keyS, keyTab, keyShiftTab} {
		after, _ := pressKeys(m, key)
		if after.sessionListMode != prefs.ModeByState || kept.calls != 0 || after.sessionList.FilterState() != list.FilterApplied {
			t.Errorf("%s: the order became %s, kept %d times, the filter %v; want none of it", key, after.sessionListMode, kept.calls, after.sessionList.FilterState())
		}
	}
}

// Tab and Shift+Tab step the order where s does, a pick among them, and nowhere else.
func TestTabStepsTheOrderWhereTheOrderKeyDoes(t *testing.T) {
	type steps struct{ s, tab, shiftTab prefs.SessionListMode }
	every := steps{prefs.ModeByGroup, prefs.ModeByGroup, prefs.ModeMostRecent}
	for name, tt := range map[string]struct {
		width int
		opens []tea.KeyPressMsg
		want  steps
	}{
		"the list":                          {120, nil, every},
		"a pick":                            {120, []tea.KeyPressMsg{press('m')}, every},
		"the preview beside the list":       {120, []tea.KeyPressMsg{keySpace}, every},
		"the find box":                      {120, []tea.KeyPressMsg{keySlash, press('e')}, steps{}},
		"the help":                          {120, []tea.KeyPressMsg{press('?')}, steps{}},
		"the new-session card":              {120, []tea.KeyPressMsg{press('n')}, steps{}},
		"the preview over the whole screen": {73, []tea.KeyPressMsg{keySpace}, steps{}},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := inOrder(t, prefs.ModeByState, tt.width)
			m.sessionCreator, m.projectStore = quietCreator{}, stubProjectStore{}
			m.moveSessionCursor("hero")
			m, _ = pressKeys(m, tt.opens...)
			after := func(key tea.KeyPressMsg) prefs.SessionListMode {
				pressed, _ := pressKeys(m, key)
				return pressed.sessionListMode
			}
			if got := (steps{after(keyS), after(keyTab), after(keyShiftTab)}); got != tt.want {
				t.Errorf("s, tab and shift+tab go to %+v, want %+v", got, tt.want)
			}
		})
	}
}
