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
	"github.com/leeovery/portal/internal/theme"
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

// Every text a session is known by finds it, joined as one, by its letters in order
// whatever comes between and whatever their case, and nothing else does.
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
		"notes":    "blog-c3d4",                                                    // its project
		"acme/api": "api-x7Kd9a", "lumen": "chart-e5f6", "Lumen/app": "chart-e5f6", // its group, a hidden one's too
		" blog ": "blog-c3d4",                                                // the spaces about it are no part of it
		"lgy":    "api-x7Kd9a", "lumenapp": "chart-e5f6", "a7": "api-x7Kd9a", // scattered
		"zyx": "", "ledgerrrrrr": "", // out of order, or not all there
		"sync x7": "api-x7Kd9a", "blog notes": "blog-c3d4", // from two of its texts, and out of order from none
		"notes blog": "",
	} {
		if got := matchesOf(finding(m, text)); got != want {
			t.Errorf("%q finds %q, want %q", text, got, want)
		}
	}
	if got := matchesOf(finding(m, "  ")); len(strings.Fields(got)) != 2 {
		t.Errorf("spaces alone find %q, want the list as it was", got)
	}
}

// A search from the shell keeps to its own rule, the term held whole, as long as the text
// is that term, spaces about it no part. Any other text is found as anything typed is.
func TestFinding_ByTheTermOfASearch(t *testing.T) {
	sessions := []Session{{Name: "pale-oar-rust"}, {Name: "app-port"}, {Name: "portal"}, {Name: "Sport"}}
	m := listModel(t, prefs.ModeAll, 120, 30, sessions, project.Catalog{})
	m.searchForm, m.searchTerm = true, " port"
	m.applySearchLanding()
	if got := matchesOf(m); got != "portal app-port Sport" {
		t.Errorf("the term finds %q, want those that hold it whole", got)
	}
	m, _ = pressKeys(m, keySlash, press(' '))
	if got := matchesOf(m); got != "portal app-port Sport" {
		t.Errorf("with a space after it finds %q, want the same", got)
	}
	m, _ = pressKeys(m, keyBackspace, keyBackspace)
	if got := matchesOf(m); !strings.Contains(got, "pale-oar-rust") {
		t.Errorf("por finds %q, want its letters scattered too", got)
	}
	m, _ = pressKeys(m, press('t'))
	if got := matchesOf(m); got != "portal app-port Sport" {
		t.Errorf("the term again finds %q", got)
	}

	if got := matchesOf(finding(listModel(t, prefs.ModeAll, 120, 30, sessions, project.Catalog{}), "port")); got != "portal app-port Sport pale-oar-rust" {
		t.Errorf("typed it finds %q, want the scattered last", got)
	}
}

// What is typed is looked for first in the names: those that start with it, those that have
// it, then the sessions that have it elsewhere, each by name whatever order the list is in,
// and last those with its letters scattered. A search from the shell goes by the same.
func TestFinding_StandsByName(t *testing.T) {
	const code = "/code/"
	at := func(dir string, s Session) Session { s.Project, s.Dir = code+dir, code+dir; return s }
	sessions := []Session{
		at("port", doing("zebra", agents.Asking, time.Minute)), at("port", doing("Apple", agents.Working, 0)),
		at("web", doing("the-port", agents.Idle, time.Hour)), at("web", Session{Name: "a-port", Asleep: true}),
		at("web", Session{Name: "x1", Label: "Portal two"}), at("web", doing("portal one", agents.Finished, 0)),
		at("port", Session{Name: "port-hidden", Label: "mast"}), at("web", doing("pale-oar-rust", agents.Asking, 0)),
	}
	const whole = "portal one|x1|a-port|the-port|Apple|port-hidden|zebra"
	names := func(m Model) string { return strings.Join(visibleSessionNames(m), "|") }
	for _, o := range orderNames {
		m := listModel(t, o.order, 120, 30, sessions, project.Catalog{})
		if got := names(finding(m, "port")); got != whole+"|pale-oar-rust" {
			t.Errorf("%s: typed, port finds %q", o.name, got)
		}
		m.searchForm, m.searchTerm = true, "port"
		m.applySearchLanding()
		if got := names(m); got != whole {
			t.Errorf("%s: x /port finds %q", o.name, got)
		}
	}
}

// The matches have those of hidden groups and those asleep among them, each saying where
// it lives.
func TestFinding_LooksThroughHiddenGroupsAndFolds(t *testing.T) {
	for _, o := range orderNames {
		m := listModel(t, o.order, 120, 40, orderedSessions(), orderedCatalog("Lumen"))
		m.setFolded(groupLine("acme"), true)
		m.setFolded(stateLine(stateAsleep), true)
		m = finding(m, "/")
		found := strings.Fields(matchesOf(m))
		slices.Sort(found)
		if want := []string{"banner", "chart", "dock", "hero", "ledger", "mast", "schema"}; !slices.Equal(found, want) {
			t.Errorf("%s: the matches are %q, want %q", o.name, found, want)
		}
		for _, name := range []string{"chart", "mast"} {
			if row := rowWith(t, m, name); !strings.Contains(row, "Lumen/app") {
				t.Errorf("%s: a hidden group's match reads %q, want it to say Lumen/app", o.name, row)
			}
		}
		if row := rowWith(t, m, "mast"); !strings.Contains(row, "z mast") || !strings.Contains(row, "asleep") {
			t.Errorf("%s: a match asleep reads %q, want it to say so", o.name, row)
		}
	}
}

func TestFinding_TheHeaderCountsTheMatches(t *testing.T) {
	m := listModel(t, prefs.ModeByState, 120, 40, orderedSessions(), orderedCatalog("Lumen"))
	usual := "7 running · 1 asleep · 2 hidden"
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

	t.Run("every key that types goes in it, nothing highlighted", func(t *testing.T) {
		m := finding(list1(t), "?qkzrsgmnteh1 /x")
		if got := m.sessionList.FilterValue(); got != "?qkzrsgmnteh1 /x" || m.modal != modalNone || m.multiSelectMode {
			t.Errorf("the box holds %q, modal %v", got, m.modal)
		}
		for _, text := range []string{"", "a"} {
			m := finding(list1(t), text)
			if m.highlighted() != nil || strings.Contains(listText(m), selectorBar) {
				t.Errorf("with %q typed %v is highlighted:\n%s", text, idOf(m.highlighted()), drawn(m))
			}
		}
	})

	for _, key := range []tea.KeyPressMsg{keyEnter, keyTab, keyDown, pageDownKey, keyUp} {
		t.Run(key.String()+" goes to the matches", func(t *testing.T) {
			m := finding(list1(t), "a")
			items := m.sessionList.VisibleItems()
			want := items[0]
			m, cmd := pressKeys(m, key)
			if m.sessionList.FilterState() != list.FilterApplied || idOf(m.highlighted()) != idOf(want) || m.selected != "" || quits(cmd) {
				t.Errorf("the highlight is on %v, the box open %v, opened %q; want %v and nothing opened", idOf(m.highlighted()), m.sessionList.SettingFilter(), m.selected, idOf(want))
			}
			if strings.Contains(headerText(m), findCursor) || !strings.Contains(headerText(m), "/ a") {
				t.Errorf("the header is %q, want the text kept with no cursor on it", headerText(m))
			}
			if m, _ = pressKeys(m, keyEnter); m.selected != idOf(want).key {
				t.Errorf("then Enter opened %q, want %v", m.selected, idOf(want))
			}
		})
	}

	t.Run("with nothing typed they do nothing, and Esc goes back", func(t *testing.T) {
		for _, text := range []string{"", "  "} {
			for _, key := range []tea.KeyPressMsg{keyEnter, keyTab, keyDown, keyUp, pageDownKey} {
				m, cmd := pressKeys(finding(list1(t), text), key)
				if !m.sessionList.SettingFilter() || m.highlighted() != nil || m.selected != "" || quits(cmd) {
					t.Errorf("%q, %s opened %q, the box open %v", text, key, m.selected, m.sessionList.SettingFilter())
				}
				m, _ = pressKeys(m, keyEsc)
				requireCursorRow(t, m, "hero")
			}
		}
	})

	t.Run("it takes the list to its top", func(t *testing.T) {
		m := listModel(t, prefs.ModeAll, 100, 16, workingSessions(40), project.Catalog{})
		m.moveSessionCursor("s39")
		if m.sessionList.offset == 0 {
			t.Fatal("setup: the list isn't scrolled")
		}
		m, _ = pressKeys(m, keySlash)
		if row := rowWith(t, m, "s00"); row == "" || m.sessionList.offset != 0 {
			t.Errorf("the list is scrolled %d lines down", m.sessionList.offset)
		}
		if m, _ = pressKeys(m, keyEsc); selectedSessionName(t, m) != "s39" {
			t.Errorf("esc goes back to %s, want s39", selectedSessionName(t, m))
		}
	})

	t.Run("with nothing found they do nothing", func(t *testing.T) {
		for _, key := range []tea.KeyPressMsg{keyEnter, keyTab, keyDown, keyUp} {
			m, cmd := pressKeys(finding(list1(t), "zzz"), key)
			if m.selected != "" || quits(cmd) || !m.sessionList.SettingFilter() || m.highlighted() != nil {
				t.Errorf("%s opened %q, want the box open still", key, m.selected)
			}
		}
	})

	t.Run("one Esc clears it, back on the row it opened from", func(t *testing.T) {
		m, cmd := pressKeys(finding(list1(t), "led"), keyEsc)
		if m.sessionList.FilterState() != list.Unfiltered || quits(cmd) || strings.Contains(headerText(m), "/ ") {
			t.Fatalf("the header is %q, want the orders back and the list open", headerText(m))
		}
		requireCursorRow(t, m, "hero")
	})

	t.Run("on the match the user left it on", func(t *testing.T) {
		m, _ := pressKeys(finding(list1(t), "a"), keyDown, keyDown)
		on := selectedSessionName(t, m)
		m, _ = pressKeys(m, keyEsc)
		requireCursorRow(t, m, on)
	})

	t.Run("⌫ widens it, and to nothing typed shows the whole list", func(t *testing.T) {
		m, _ := pressKeys(finding(list1(t), "led"), keyBackspace, keyBackspace, keyBackspace)
		if len(sessionsAmong(m.sessionList.VisibleItems())) != 10 || !m.sessionList.SettingFilter() {
			t.Errorf("the list shows %q, want all of it and the box open", matchesOf(m))
		}
		m, _ = pressKeys(m, keyEsc)
		requireCursorRow(t, m, "hero")
	})

	t.Run("spaces alone, opened on, are nothing to find", func(t *testing.T) {
		m := list1(t)
		m.sessionList.filterTo("  ", list.FilterApplied)
		next, _ := m.Update(SessionsMsg{Sessions: orderedSessions()})
		got := next.(Model)
		if got.sessionList.FilterState() != list.Unfiltered || got.sessionList.FilterValue() != "" || strings.Contains(headerText(got), "/ ") {
			t.Errorf("after the list changed it is %v by %q, the header %q, want the list its own and nothing found by", got.sessionList.FilterState(), got.sessionList.FilterValue(), headerText(got))
		}
		if len(sessionsAmong(got.sessionList.VisibleItems())) != 10 {
			t.Errorf("the list shows %q, want all of it", matchesOf(got))
		}
	})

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

// A match keeps its place whatever its session does, and moves as that is given another
// label. Nothing is highlighted still while the box is open.
func TestFinding_AMatchThatMovesHighlightsNothing(t *testing.T) {
	sessions := []Session{doing("app-one", agents.Asking, time.Minute), doing("app-two", agents.Working, time.Minute), doing("web", agents.Idle, 0)}
	renamed := doing("app-one", agents.Idle, 0)
	renamed.Label = "app-z"
	running(t, prefs.ModeByState, sessions, nil, func(t *testing.T, p *runningPicker) {
		p.press(keySlash, press('a'), press('p'))
		for _, tt := range []struct {
			now  Session
			want []string
		}{{doing("app-one", agents.Idle, 0), []string{"app-one", "app-two"}}, {renamed, []string{"app-two", "app-one"}}} {
			p.relisted([]Session{tt.now, sessions[1], sessions[2]})
			if got := visibleSessionNames(p.Model); !slices.Equal(got, tt.want) || p.highlighted() != nil {
				t.Fatalf("the matches are %q, %v highlighted, want %q and neither", got, idOf(p.highlighted()), tt.want)
			}
		}
	})
}

// A session search's rows say the folder each session was made in, cut from its left, in
// every order and at every width, for as long as that picker is open: with the term edited,
// and with it cleared. Any other picker's never do.
func TestASearchsRowsSayTheirFolders(t *testing.T) {
	const deep = "/home/user/work/a/folder/a/long/way/down/below/the/others/portal"
	sessions := []Session{
		{Name: "api-x7Kd9a", Label: "Ledger portal", Project: acmeAPI, Dir: "/home/user/work/portal"},
		{Name: "chart-e5f6", Project: lumenApp, Dir: deep},
		{Name: "portal-c3d4", Project: acmeAPI},
	}
	open := func(width int, order prefs.SessionListMode, search *SearchForm) Model {
		m := Build(Deps{Lister: fakeLister{}, Theme: theme.ConstantNomination(testDarkTheme(t)), InitialMode: order, Home: "/home/user", Search: search})
		m = resizedTo(t, m, width, 30)
		m = asModel(t, dropCmd(m.Update(SessionsMsg{Sessions: sessions})))
		c := orderedCatalog()
		return stood(asModel(t, dropCmd(m.Update(ProjectsLoadedMsg{Projects: c.Projects, Groups: c.Groups}))))
	}
	for _, o := range orderNames {
		for width := 40; width <= 173; width++ {
			m := open(width, o.order, &SearchForm{Term: "portal"})
			for _, name := range []string{"Ledger portal", "chart-e5f6"} {
				row := rowWith(t, m, name)
				if !strings.Contains(row, "/portal") || strings.Contains(row, "acme") || strings.Contains(row, "Lumen/") {
					t.Fatalf("%s at %d cells: the row reads %q, want its folder's end and not its group", o.name, width, row)
				}
			}
			if row := rowWith(t, m, "chart"); !strings.Contains(row, "…") {
				t.Fatalf("%s at %d cells: the row reads %q, want its folder cut", o.name, width, row)
			}
		}
		m := open(173, o.order, &SearchForm{Term: "portal"})
		if row := rowWith(t, m, "Ledger"); !strings.Contains(row, "  ~/work/portal ") {
			t.Errorf("%s: the row reads %q, want its folder under ~", o.name, row)
		}
		edited, _ := pressKeys(m, keySlash, keyBackspace)
		cleared, _ := pressKeys(m, keyEsc)
		if cleared.finding() {
			t.Fatalf("%s: esc left %q", o.name, cleared.sessionList.query())
		}
		for how, m := range map[string]Model{"the term edited": edited, "the term cleared": cleared} {
			if row := rowWith(t, m, "Ledger"); strings.Contains(row, "acme") || !strings.Contains(row+" ", "  ~/work/portal ") {
				t.Errorf("%s: with %s the row reads %q", o.name, how, row)
			}
		}
		plain := open(173, o.order, nil)
		for _, text := range []string{"ap", "ptl", "o"} {
			if got, want := matchesOf(finding(cleared, text)), matchesOf(finding(plain, text)); got != want {
				t.Errorf("%s: %q finds %q in that order, want %q as in any other picker", o.name, text, got, want)
			}
		}
		if row := rowWith(t, open(173, o.order, nil), "Ledger"); strings.Contains(row, "~/work") {
			t.Errorf("%s: opened by no search the row reads %q", o.name, row)
		}
		if row := rowWith(t, open(173, o.order, &SearchForm{}), "Ledger"); !strings.Contains(row, "~/work/portal") {
			t.Errorf("%s: opened by x / with nothing typed the row reads %q", o.name, row)
		}
	}
}
