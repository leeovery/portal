package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/theme"
)

// inkedRow is the row of m's list, as it is drawn, that has text on it.
func inkedRow(t *testing.T, m Model, text string) string {
	t.Helper()
	for line := range strings.SplitSeq(listView(m), "\n") {
		if strings.Contains(ansi.Strip(line), text) {
			return line
		}
	}
	t.Fatalf("no row has %q:\n%s", text, listText(m))
	return ""
}

// What 1.1.5's box found is found, wherever a session lives: its own ranking, over the
// label, the name and the folder, is what these are held to. Its order is kept among
// those that have the text whole, and among those that only have its letters, but the
// first now come before the others. That is the one place the two differ.
func TestFinding_FindsAsTheBoxOf115Did(t *testing.T) {
	const code = "/home/user/Code/"
	sessions := []Session{
		{Name: "portal-x7Kd9a", Label: "fix the build", Dir: code + "portal"},
		{Name: "portal-b2", Dir: code + "portal/.claude/worktrees/picker"},
		{Name: "site-c3", Label: "login page", Dir: code + "portal"},
		{Name: "ledger-d4", Label: "ledger sync", Dir: code + "accounts"},
		{Name: "accounts-e5", Label: "invoices", Dir: code + "ledger"},
		{Name: "accounts-f6", Dir: code + "ledger"},
		{Name: "pale-oar", Label: "Terminal", Dir: "/srv/tools/al"},
		{Name: "bare"},
	}
	catalog := project.Catalog{Groups: []project.Group{{Name: "harbour", Folders: []string{code}}}}
	for i := range sessions {
		sessions[i].Project = sessions[i].Dir
	}
	m := listModel(t, prefs.ModeAll, 120, 40, sessions, catalog)
	m.home = "/home/user"
	m.rebuildSessionList()
	var values, names []string
	for _, row := range m.sessionList.all {
		s := row.Session
		values = append(values, strings.Join(resolver.SearchFields(m.home, resolver.SearchSubject{Label: s.Label, Name: s.Name, Dir: s.Dir}), " "))
		names = append(names, s.Name)
	}
	for _, text := range []string{"fix portal", "login code/portal", "portal/", "ledger", "ptl", "portal", "code", "al", "sync d4", "inv ledg", "e", "~/c", "acc", "xyz"} {
		var want []string
		var scattered []string
		for _, rank := range list.DefaultFilter(text, values) {
			if strings.Contains(strings.ToLower(values[rank.Index]), text) {
				want = append(want, names[rank.Index])
			} else {
				scattered = append(scattered, names[rank.Index])
			}
		}
		want = append(want, scattered...)
		got := strings.Fields(matchesOf(finding(m, text)))
		among := slices.DeleteFunc(slices.Clone(got), func(name string) bool { return !slices.Contains(want, name) })
		if !slices.Equal(among, want) {
			t.Errorf("%q finds %q, want %q in that order", text, got, want)
		}
	}
}

// A word that stands whole is what is marked, not the letters of it that come first, and
// it is found before any of its letters scattered.
func TestFinding_AWordThatStandsWholeComesFirst(t *testing.T) {
	sessions := []Session{{Name: "a", Label: "deploy portal docs"}, {Name: "b", Label: "dark mode options, css"}, {Name: "c", Label: "fix the build", Dir: "/srv/portal"}}
	m := listModel(t, prefs.ModeAll, 120, 30, sessions, project.Catalog{})
	if got := matchesOf(finding(m, "docs")); got != "a b" {
		t.Errorf("docs finds %q, want the one that says so first", got)
	}
	if got := inkedAs(t, inkedRow(t, finding(m, "docs"), "deploy"), m.themeState.active.AccentAttention); got != "docs" {
		t.Errorf("it marks %q, want docs", got)
	}
	// Whole across two texts, it is marked in each.
	if got := inkedAs(t, inkedRow(t, finding(m, "docs a"), "deploy"), m.themeState.active.AccentAttention); got != "docs|a" {
		t.Errorf("docs a marks %q, want docs, and a in the name that stands in for the place", got)
	}
}

func foldersHeld() ([]Session, project.Catalog) {
	const code = "/home/user/code/"
	in := func(dir string, s Session) Session { s.Project, s.Dir = code+dir, code+dir; return s }
	return []Session{
		in("harbour/api", doing("ledger sync", agents.Working, 0)),
		in("harbour/web", Session{Name: "api-x7Kd9a", Label: "Sign in", Asleep: true}),
		in("notes", doing("draft", agents.Idle, 0)),
	}, project.Catalog{Groups: []project.Group{{Name: "harbour", Folders: []string{code + "harbour"}}}}
}

// foundRow is the row of the one session text finds, the keys the list's where chosen,
// so that it is highlighted.
func foundRow(t *testing.T, order prefs.SessionListMode, width int, text string, chosen bool) (Model, string) {
	t.Helper()
	sessions, catalog := foldersHeld()
	m := listModel(t, order, width, 30, sessions, catalog)
	m.home = "/home/user"
	m.rebuildSessionList()
	m = finding(m, text)
	if n := len(m.sessionList.matches); n == 0 {
		t.Fatalf("%q finds nothing", text)
	}
	if chosen {
		m, _ = pressKeys(m, keyEnter)
	}
	return m, inkedRow(t, m, m.sessionList.matches[0].(SessionItem).Session.DisplayName())
}

// Each letter a session was found by is marked where its row shows it, and nothing else
// of the row is.
func TestFinding_MarksWhatMatched(t *testing.T) {
	forEachBuiltinTheme(t, func(t *testing.T, th theme.Theme) {
		for name, tt := range map[string]struct{ text, on, marked string }{
			"a name's letters, one by one": {"lgsy", "ledger sync", "l|g|sy"},
			"some together":                {"sync", "ledger sync", "sync"},
			"an asleep one's":              {"sgn", "Sign in", "S|gn"},
			"its group":                    {"harb", "ledger sync", "harb"},
			"its project":                  {"notes", "draft", "notes"},
			"both":                         {"harbour/web", "Sign in", "harbour/web"},
		} {
			for _, chosen := range []bool{false, true} {
				sessions, catalog := foldersHeld()
				m := finding(listModel(t, prefs.ModeAll, 120, 30, sessions, catalog), tt.text)
				m.themeState.active = th
				if chosen {
					m, _ = pressKeys(m, keyEnter)
					m.highlight(lineID{lineSession, map[string]string{"ledger sync": "ledger sync", "draft": "draft", "Sign in": "api-x7Kd9a"}[tt.on]})
				}
				if got := inkedAs(t, inkedRow(t, m, tt.on), th.AccentAttention); got != tt.marked {
					t.Errorf("%s: %q marks %q, highlighted %v; want %q", name, tt.text, got, chosen, tt.marked)
				}
			}
		}
	})
}

// A term that stands whole in the name and in where it lives is marked in both, and
// letters that fall in two texts are marked in each, where the row shows both.
func TestFinding_MarksEachTextThatHasIt(t *testing.T) {
	const code = "/home/user/code/"
	in := func(dir, label string) Session {
		return Session{Name: "x" + label[:1], Label: label, Project: code + dir, Dir: code + dir}
	}
	m := listModel(t, prefs.ModeAll, 120, 30, []Session{in("ledger", "ledger sync"), in("quay", "login")}, project.Catalog{})
	m.home = "/home/user"
	m.rebuildSessionList()
	for text, want := range map[string]struct{ row, marked, shows string }{
		"ledger":     {"ledger sync", "ledger|ledger", " ledger "},
		"login quay": {"login", "login|quay", "  quay "},
	} {
		row := inkedRow(t, finding(m, text), want.row)
		if got := inkedAs(t, row, m.themeState.active.AccentAttention); got != want.marked || !strings.Contains(ansi.Strip(row), want.shows) {
			t.Errorf("%q marks %q of %q, want %q and %q shown", text, got, ansi.Strip(row), want.marked, want.shows)
		}
	}
}

// A text the row shows nowhere takes the place's cell only with more of what matched than
// all the row does show.
func TestFinding_TheProjectStandsAgainstAStrayLetter(t *testing.T) {
	const code = "/home/user/code/"
	sessions := []Session{
		{Name: "hub-x7Kd9a", Label: "Sign in", Project: code + "harbour", Dir: "/srv/one"},
		{Name: "quayside-wk1", Label: "One w", Project: code + "loom", Dir: "/srv/two"},
	}
	m := listModel(t, prefs.ModeAll, 120, 30, sessions, project.Catalog{})
	for text, want := range map[string]struct{ row, marked, shows string }{
		"hrbour":     {"Sign in", "h|rbour", " harbour "},
		"wqysde":     {"One w", "w|q|ys|de", " quayside-wk1 "},
		"w quayside": {"One w", "w|quayside", " quayside-wk1 "},
		"one qua":    {"One w", "One ", " loom "},
	} {
		row := inkedRow(t, finding(m, text), want.row)
		if got := inkedAs(t, row, m.themeState.active.AccentAttention); got != want.marked || !strings.Contains(ansi.Strip(row), want.shows) {
			t.Errorf("%q marks %q of %q, want %q and %q shown", text, got, ansi.Strip(row), want.marked, want.shows)
		}
	}
}

// A search from the shell marks every place its term stands whole.
func TestFinding_MarksATermWherever(t *testing.T) {
	sessions, catalog := foldersHeld()
	sessions[0].Name, sessions[0].Label = "api-1", "API and api"
	m := listModel(t, prefs.ModeAll, 120, 30, sessions, catalog)
	m.searchForm, m.searchTerm = true, "api"
	m.applySearchLanding()
	if got := inkedAs(t, inkedRow(t, m, "API and api"), testDarkTheme(t).AccentAttention); got != "API|api|api" {
		t.Errorf("it marks %q, want each in the name, and the project", got)
	}
}

// One found by what its row doesn't show, its folder or the name under its label, says
// that where it lives stands, with what matched in view however little room there is.
func TestFinding_SaysWhatTheRowDoesNot(t *testing.T) {
	for text, says := range map[string]string{"~/code/harbour/w": "~/code/harbour/web", "x7Kd9": "api-x7Kd9a", "code/notes": "~/code/notes"} {
		for _, order := range []prefs.SessionListMode{prefs.ModeAll, prefs.ModeByGroup} {
			m, row := foundRow(t, order, 120, text, false)
			if !strings.Contains(ansi.Strip(row), says) || strings.Contains(ansi.Strip(row), "harbour/web  ") != strings.HasSuffix(says, "harbour/web") {
				t.Errorf("%s: found by %q the row reads %q, want %s in its place", order, text, ansi.Strip(row), says)
			}
			if got := strings.ReplaceAll(inkedAs(t, row, m.themeState.active.AccentAttention), "|", ""); got != text {
				t.Errorf("found by %q, %q is marked", text, got)
			}
		}
	}

	deep := Session{Name: "one", Dir: "/srv/" + strings.Repeat("a-long-road/", 6) + "wharf/" + strings.Repeat("down-here/", 6) + "end"}
	for width := 36; width <= 120; width++ {
		m := finding(listModel(t, prefs.ModeAll, width, 30, []Session{deep}, project.Catalog{}), "wharf")
		row := inkedRow(t, m, "one")
		if got := inkedAs(t, row, m.themeState.active.AccentAttention); got != "wharf" || ansi.StringWidth(row) > m.contentWidth() {
			t.Fatalf("at %d cells it marks %q, want wharf in view:\n%s", width, got, ansi.Strip(row))
		}
	}
}

// A name cut short marks what is still drawn of it, and no letter of its own is lost to
// a mark: one joined of several is marked whole.
func TestFinding_MarksNoMoreThanIsDrawn(t *testing.T) {
	long := Session{Name: strings.Repeat("quay ", 30) + "zz"}
	m := finding(listModel(t, prefs.ModeAll, 80, 30, []Session{long}, project.Catalog{}), "qzz")
	if got := inkedAs(t, inkedRow(t, m, "quay"), m.themeState.active.AccentAttention); got != "q" {
		t.Errorf("it marks %q, want the one letter of the three there is room for", got)
	}

	joined := Session{Name: "one", Label: "cafe\u0301 1\ufe0f\u20e3 設計"}
	for text, want := range map[string]string{"e": "e\u0301", "1": "1\ufe0f\u20e3", "計": "計"} {
		m := finding(listModel(t, prefs.ModeAll, 100, 30, []Session{joined}, project.Catalog{}), text)
		if got := inkedAs(t, inkedRow(t, m, "caf"), m.themeState.active.AccentAttention); got != want {
			t.Errorf("%q marks %q, want the whole of the character, %q", text, got, want)
		}
	}
}

// Without colour what matched is bold, or, in a name bold already, underlined.
func TestFinding_MarksWithoutColour(t *testing.T) {
	for _, chosen := range []bool{false, true} {
		sessions, catalog := foldersHeld()
		m := finding(listModel(t, prefs.ModeAll, 120, 30, sessions, catalog), "draft")
		m.colourless = true
		if chosen {
			m, _ = pressKeys(m, keyEnter)
		}
		row := inkedRow(t, m, "draft")
		if want := map[bool]string{false: "\x1b[1md", true: "\x1b[1;4md"}[chosen]; !strings.Contains(row, want) {
			t.Errorf("highlighted %v it is drawn %q, want %q in it", chosen, escSeq(row), escSeq(want))
		}
	}
}

// The columns are named over the rows where no heading stands over them, on a line no
// key or tap reaches, and what each says is what stands under it.
func TestTheColumnsAreNamedWhereNoHeadingIs(t *testing.T) {
	names := func(m Model) string {
		rows := strings.Split(ansi.Strip(m.View().Content), "\n")
		return strings.Join(strings.Fields(rows[m.firstListRow()-1]), " ")
	}
	const wide = "session group/project state for"
	for name, tt := range map[string]struct {
		order prefs.SessionListMode
		width int
		keys  []string
		want  string
	}{
		"all":                        {prefs.ModeAll, 120, nil, wide},
		"most recent":                {prefs.ModeMostRecent, 120, nil, wide},
		"by state":                   {prefs.ModeByState, 120, nil, ""},
		"by group":                   {prefs.ModeByGroup, 120, nil, ""},
		"by state, finding":          {prefs.ModeByState, 120, []string{"/", "a"}, wide},
		"by group, finding":          {prefs.ModeByGroup, 120, []string{"/", "a"}, wide},
		"by state, nothing typed":    {prefs.ModeByState, 120, []string{"/"}, ""},
		"nothing found":              {prefs.ModeAll, 120, []string{"/", "zzz"}, ""},
		"with no room for a word":    {prefs.ModeAll, 90, nil, "session group/project for"},
		"with none for where either": {prefs.ModeAll, 50, nil, "session for"},
	} {
		t.Run(name, func(t *testing.T) {
			m := listModel(t, tt.order, tt.width, 30, orderedSessions(), orderedCatalog())
			for _, keys := range tt.keys {
				m = typeKeys(t, m, keys)
			}
			if got := names(m); got != tt.want {
				t.Errorf("over the rows it says %q, want %q", got, tt.want)
			}
			if up, cmd := tapAt(t, m, m.firstListRow()-1); cmd != nil || up.Selected() != "" {
				t.Error("a tap on the names did something")
			}
		})
	}
	if got := names(listModel(t, prefs.ModeAll, 120, 30, nil, project.Catalog{})); got != "" {
		t.Errorf("over no sessions it says %q", got)
	}
	if got := names(groupsStageAll(t)); got != "session project state for" {
		t.Errorf("over one group it says %q, want the project alone", got)
	}

	for width := 24; width <= 160; width++ {
		m := listModel(t, prefs.ModeAll, width, 30, orderedSessions(), orderedCatalog())
		header, row := []rune(ansi.Strip(m.columnNamesRow())), []rune(ansi.Strip(inkedRow(t, m, "chart")))
		for column, at := range map[string]string{"group/project": "Lumen/app", "state": "working"} {
			named, said := strings.Index(string(header), column), strings.Index(strings.Replace(string(row), "…", "~", 1), at)
			if named >= 0 && said >= 0 && named != said {
				t.Errorf("at %d cells %s is named from %d, and stands from %d", width, column, named, said)
			}
		}
	}
}

// groupsStageAll is every session by name with harbour alone.
func groupsStageAll(t *testing.T) Model {
	t.Helper()
	m, _ := pressKeys(groupsStage().alone(t, "queue", "harbour"), keyShiftTab)
	if m.sessionListMode != prefs.ModeAll {
		t.Fatalf("setup: it is %s", m.sessionListMode)
	}
	return m
}

// Hidden groups' sessions are counted at the top, in neither of the other two counts, in
// every order, and are the last thing there to give way.
func TestTheHeaderSaysHowManyAreHidden(t *testing.T) {
	th := testDarkTheme(t)
	for _, o := range orderNames {
		m := listModel(t, o.order, 120, 40, orderedSessions(), orderedCatalog("Lumen"))
		if got := headerText(m); !strings.HasSuffix(strings.TrimRight(got, " "), "  7 running · 1 asleep · 2 hidden") {
			t.Errorf("%s: the header is %q", o.name, got)
		}
		if got := inkedAs(t, m.sessionsHeader(), th.AccentAttention); got != "2 hidden" {
			t.Errorf("%s: %q is in the colour of what wants attention, want 2 hidden alone", o.name, got)
		}
		for width := 24; width < wordWidth; width++ {
			got := headerText(listModel(t, o.order, width, 40, orderedSessions(), orderedCatalog("Lumen")))
			if !strings.HasSuffix(strings.TrimRight(got, " "), " 2 hidden") || strings.Contains(got, "running") {
				t.Errorf("%s: at %d cells the header is %q, want how many are hidden alone", o.name, width, got)
			}
			if width >= 73 && !strings.Contains(got, "all  by state  by group  most recent") {
				t.Errorf("%s: at %d cells the header is %q, want the four orders too", o.name, width, got)
			}
		}
	}

	for width := 24; width <= 120; width++ {
		m := listModel(t, prefs.ModeMostRecent, width, 40, orderedSessions(), orderedCatalog("Lumen"))
		if got := headerText(m); width < 41 == strings.Contains(got, "most recent") {
			t.Errorf("at %d cells the header is %q, want the order named wherever it fits beside", width, got)
		}
		m, _ = pressKeys(m, press('m'))
		if got := headerText(m); !strings.Contains(got, "2 hidden") {
			t.Errorf("picking, at %d cells the header is %q", width, got)
		}
		m, _ = pressKeys(m, keySlash)
		if got := headerText(m); !strings.HasSuffix(strings.TrimRight(got, " "), " 2 hidden") || ansi.StringWidth(got) != m.contentWidth() {
			t.Errorf("its box open, at %d cells the header is %q", width, got)
		}
	}

	for name, m := range map[string]Model{
		"no group hidden":           listModel(t, prefs.ModeAll, 120, 40, orderedSessions(), orderedCatalog()),
		"a hidden one with nothing": listModel(t, prefs.ModeAll, 120, 40, without(without(orderedSessions(), "chart"), "mast"), orderedCatalog("Lumen")),
		"among matches":             finding(listModel(t, prefs.ModeAll, 120, 40, orderedSessions(), orderedCatalog("Lumen")), "a"),
		"one group alone":           groupsStage().alone(t, "queue", "harbour"),
	} {
		if got := headerText(m); strings.Contains(got, "hidden") {
			t.Errorf("%s: the header is %q, want nothing hidden told", name, got)
		}
	}
	every := listModel(t, prefs.ModeAll, 120, 40, orderedSessions()[:0], project.Catalog{})
	every = listed(t, every, []Session{in(lumenApp, doing("chart", agents.Working, 0))})
	hidden := orderedCatalog("Lumen")
	every = asModel(t, dropCmd(every.Update(ProjectsLoadedMsg{Projects: hidden.Projects, Groups: hidden.Groups})))
	if got := strings.Fields(headerText(every)); !slices.Equal(got[len(got)-2:], []string{"1", "hidden"}) || strings.Contains(fmt.Sprint(got), "running") {
		t.Errorf("with every session hidden the header is %q, want 1 hidden and no more", got)
	}
}
