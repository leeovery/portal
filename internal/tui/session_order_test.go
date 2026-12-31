package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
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
		in(acmeSite, unheard("hero", "npm", 5*time.Hour)),
		in(notes, doing("scratch", agents.Shell, 26*time.Hour)),
		in(acmeAPI, doing("schema", agents.Waiting, 0)),
	}
}

// itemsOf names each of items: a session by its name, a heading by its group, and one
// folded by how many it has folded away too, but for a state's, named only where folded.
// A hidden group's says so.
func itemsOf(items []list.Item) string {
	var names []string
	for _, item := range items {
		switch item := item.(type) {
		case SessionItem:
			names = append(names, item.Session.Name)
		case HeadingItem:
			name := item.Group
			if item.id.kind == lineState {
				name = item.id.key
			}
			hidden := ""
			if item.hidden {
				hidden = " " + hiddenLabel
			}
			if item.folded {
				names = append(names, fmt.Sprintf("[%s %d%s]", name, item.away(), hidden))
			} else if item.id.kind == lineGroup {
				names = append(names, "["+name+hidden+"]")
			}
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
		"all, by name whatever the state": {
			prefs.ModeAll, nil, "banner chart dock draft hero ledger mast schema scratch wedge",
		},
		"all without a hidden group": {
			prefs.ModeAll, []string{"Lumen"}, "banner dock draft hero ledger schema scratch wedge",
		},
		"by state, by name in each": {
			prefs.ModeByState, nil, "banner draft schema chart ledger hero scratch dock mast wedge",
		},
		"by state without a hidden group": {
			prefs.ModeByState, []string{"Lumen"}, "banner draft schema ledger hero scratch dock wedge",
		},
		"by group, the groups by name and those in none last": {
			prefs.ModeByGroup, nil, wholeByGroup,
		},
		"by group with a hidden one folded, in its own place": {
			prefs.ModeByGroup, []string{"acme"}, "[acme 5 hidden] [Lumen] chart mast [] draft scratch wedge",
		},
		"by group with every one hidden": {
			prefs.ModeByGroup, []string{"acme", "Lumen"}, "[acme 5 hidden] [Lumen 2 hidden] [] draft scratch wedge",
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
	want := "▼ ASKING  2|▼ WAITING  1|▼ WORKING  2|▼ RUNNING  1|▼ SHELL  1|▼ ASLEEP  2|▼ NOT ANSWERING  1"
	if got := strings.Join(headings, "|"); got != want {
		t.Errorf("headings %q, want %q", got, want)
	}

	m = listModel(t, prefs.ModeByState, 73, 40, []Session{doing("only", agents.Waiting, time.Hour)}, project.Catalog{})
	if got := listText(m); strings.Contains(got, "ASKING") || !strings.HasPrefix(got, "  ▼ WAITING  1\n") {
		t.Errorf("want the one state there is, and no other's heading:\n%s", got)
	}
}

// A program nobody hears is between an agent at work and a shell, however new, under
// a heading of its own, and among its group's count.
func TestAProgramRunningIsAStateOfItsOwn(t *testing.T) {
	sessions := []Session{
		in(notes, doing("scratch", agents.Shell, 0)), in(notes, unheard("site", "npm", time.Hour)),
		in(notes, unheard("draft", "vim", time.Minute)), in(notes, doing("hero", agents.Working, 2*time.Hour)),
	}
	m := listModel(t, prefs.ModeByState, 73, 40, sessions, orderedCatalog())
	if got, want := headingsOf(m), "WORKING: hero RUNNING: draft site SHELL: scratch"; got != want {
		t.Errorf("the list is %q, want %q", got, want)
	}
	if row := rowWith(t, m, "site"); !strings.HasPrefix(row, "  › site") {
		t.Errorf("the row is %q, want it marked ›", row)
	}
	m = listModel(t, prefs.ModeByGroup, 73, 40, sessions, orderedCatalog())
	if row := rowWith(t, m, "NO GROUP"); !strings.HasSuffix(row, "  4") {
		t.Errorf("the group's heading is %q, want them among its count", row)
	}
}

// A project is said by its group's heading, so its row says the project alone.
func TestARowSaysWhereItsSessionLives(t *testing.T) {
	for order, want := range map[prefs.SessionListMode]string{
		prefs.ModeAll: "Lumen/app", prefs.ModeByState: "Lumen/app", prefs.ModeByGroup: "app", prefs.ModeMostRecent: "Lumen/app",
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

// The session the picker runs in is named at the top at every width a terminal is likely
// to have. What gives way to it goes in turn: how many sessions there are, the wide
// PORTAL, the end of its name, and the orders not in use, and then it does itself, before
// how many are hidden.
func TestTheHeaderNamesTheSessionPortalWasRunIn(t *testing.T) {
	inside := func(width int, label string, hidden ...string) Model {
		m := listModel(t, prefs.ModeByState, width, 40, nil, orderedCatalog(hidden...))
		m.currentSession = "here"
		m.applySessions(append(orderedSessions(), Session{Name: "here", Label: label}))
		return m
	}
	at := func(width int, label string, hidden ...string) string {
		return strings.TrimRight(headerText(inside(width, label, hidden...)), " ")
	}
	const long = "a label that goes on for a good while longer than most"
	const orders = "all  by state  by group  most recent"
	for name, tt := range map[string]struct{ got, want string }{
		"beside the rest":          {at(120, "tidy up", "Lumen"), "  current: tidy up  7 running · 1 asleep · 2 hidden"},
		"with no name, by its own": {at(120, ""), "  current: here  8 running · 2 asleep"},
		"with four orders at 73":   {at(73, "tidy up the list"), "PORTAL ▌   " + orders + "  current: tidy up th…"},
	} {
		if !strings.HasSuffix(tt.got, tt.want) {
			t.Errorf("%s: the header is %q, want it to end %q", name, tt.got, tt.want)
		}
	}
	for _, hidden := range [][]string{nil, {"Lumen"}} {
		for _, label := range []string{"tidy", "tidy up the list", long} {
			// Each is whether the header has what gives way, first to go first.
			var was [5]bool
			for width := 173; width >= 24; width-- {
				got := at(width, label, hidden...)
				has := [5]bool{
					strings.Contains(got, "running"), strings.Contains(got, "P O R T A L"), strings.Contains(got, "current: "+label),
					strings.Contains(got, "most recent"), strings.Contains(got, "current: "),
				}
				if !has[4] { // Gone, it takes no room from the rest.
					if width >= 53 {
						t.Fatalf("at %d cells the header is %q, want %q named", width, got, label)
					}
					break
				}
				if len(hidden) > 0 && !strings.HasSuffix(got, " 2 hidden") {
					t.Fatalf("at %d cells the header is %q, want how many are hidden", width, got)
				}
				for i := range has[:2] {
					if has[i] && !has[i+1] {
						t.Fatalf("at %d cells the header is %q, one out of its turn", width, got)
					}
				}
				if !has[3] && (has[0] || has[1]) || has[0] && !was[0] && width < 173 {
					t.Fatalf("at %d cells the header is %q, one out of its turn", width, got)
				}
				if _, named, _ := strings.Cut(got, "current: "); !has[2] && ansi.StringWidth(strings.TrimSuffix(named, "  2 hidden")) < leastCurrentCells {
					t.Fatalf("at %d cells the header is %q, its name cut to under %d", width, got, leastCurrentCells)
				}
				if ansi.StringWidth(headerText(inside(width, label, hidden...))) != width-2*Hinset {
					t.Fatalf("at %d cells the header is %q", width, got)
				}
				was = has
			}
		}
	}
	// What can be tapped is what is drawn.
	for width := 40; width <= 120; width++ {
		m := inside(width, long)
		row := []rune(strings.Repeat(" ", Hinset) + headerText(m))
		for _, o := range m.placedOrders() {
			if got := string(row[o.from:o.to]); got != " "+o.name+" " {
				t.Fatalf("at %d cells a tap on %q has %q", width, got, o.name)
			}
		}
	}
	if got := headerText(listModel(t, prefs.ModeByState, 120, 40, orderedSessions(), orderedCatalog())); strings.Contains(got, "current") {
		t.Errorf("outside a session the header is %q", got)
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

func TestTheOrderKeysStepThroughTheFour(t *testing.T) {
	forward := []prefs.SessionListMode{prefs.ModeByGroup, prefs.ModeMostRecent, prefs.ModeAll, prefs.ModeByState}
	back := []prefs.SessionListMode{prefs.ModeAll, prefs.ModeMostRecent, prefs.ModeByGroup, prefs.ModeByState}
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
	every := steps{prefs.ModeByGroup, prefs.ModeByGroup, prefs.ModeAll}
	still := steps{prefs.ModeByState, prefs.ModeByState, prefs.ModeByState}
	for name, tt := range map[string]struct {
		width int
		opens []tea.KeyPressMsg
		want  steps
	}{
		"the list":                          {120, nil, every},
		"a pick":                            {120, []tea.KeyPressMsg{press('m')}, every},
		"the preview beside the list":       {120, []tea.KeyPressMsg{keySpace}, every},
		"the find box":                      {120, []tea.KeyPressMsg{keySlash, press('e')}, still},
		"the help":                          {120, []tea.KeyPressMsg{press('?')}, still},
		"the new-session card":              {120, []tea.KeyPressMsg{press('n')}, still},
		"the preview over the whole screen": {73, []tea.KeyPressMsg{keySpace}, still},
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

// Every session by name reads as an index does: a capital changes nothing, but between two
// that are otherwise the same.
func TestAllIsByNameWhateverTheCase(t *testing.T) {
	m := listModel(t, prefs.ModeAll, 80, 30, []Session{
		{Name: "a", Label: "Zebra"}, {Name: "b", Label: "apple"}, {Name: "c", Label: "Émile"}, {Name: "d", Label: "Banana"},
		{Name: "e", Label: "émigré"}, {Name: "f", Label: "banana"}, {Name: "g", Label: "cherry"},
	}, project.Catalog{})
	if got := itemsOf(m.sessionList.Items()); got != "b d f g a e c" {
		t.Errorf("all lists %q, want apple Banana banana cherry Zebra émigré Émile", got)
	}
}

// Under a heading a row is where its name puts it, whatever its state, its age or its
// case, those asleep and not answering among the rest, so only a rename moves it.
func TestUnderAHeadingSessionsStandByName(t *testing.T) {
	named := func(s Session, label string) Session {
		s.Label = label
		return s
	}
	catalog := orderedCatalog()
	want := "[acme] s4 s1 s3 s2 [] s5 s6 s7"
	for name, sessions := range map[string][]Session{
		"as they are": {
			in(acmeAPI, named(asleepFor("s4", time.Hour), "Anchor")), in(acmeAPI, named(doing("s1", agents.Waiting, time.Hour), "beacon")),
			in(acmeSite, named(doing("s3", agents.Asking, 0), "Beacon two")), in(acmeSite, named(doing("s2", agents.Working, 0), "crane")),
			{Name: "s7", NotAnswering: true}, in(notes, doing("s5", agents.Shell, time.Hour)), in(notes, doing("s6", agents.Asking, 0)),
		},
		"each in another state": {
			in(notes, asleepFor("s6", time.Hour)), in(notes, doing("s7", agents.Asking, 0)), {Name: "s5", NotAnswering: true},
			in(acmeSite, named(asleepFor("s2", 0), "crane")), in(acmeSite, named(doing("s3", agents.Shell, 90*time.Hour), "Beacon two")),
			in(acmeAPI, named(doing("s1", agents.Asking, 0), "beacon")), in(acmeAPI, named(doing("s4", agents.Waiting, 0), "Anchor")),
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := itemsOf(listModel(t, prefs.ModeByGroup, 120, 40, sessions, catalog).sessionList.Items()); got != want {
				t.Errorf("the list holds %q, want %q", got, want)
			}
		})
	}
	t.Run("two of one name, whichever was listed first", func(t *testing.T) {
		twins := []Session{named(doing("b", agents.Working, 0), "same"), named(doing("a", agents.Working, time.Hour), "same")}
		for _, order := range []prefs.SessionListMode{prefs.ModeAll, prefs.ModeByState, prefs.ModeByGroup} {
			for range 2 {
				slices.Reverse(twins)
				if got := itemsOf(listModel(t, order, 120, 40, twins, project.Catalog{}).sessionList.Items()); !strings.HasSuffix(got, "a b") {
					t.Errorf("%s: the list holds %q, want a then b", order, got)
				}
			}
		}
	})
}
